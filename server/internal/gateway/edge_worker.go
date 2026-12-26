package gateway

import (
	"bytes"
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/coder/websocket"

	"omnigate/internal/affinity"
	"omnigate/internal/channel"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/platform/netguard"
	"omnigate/internal/plugin/engine"
	"omnigate/internal/protocol"
	"omnigate/internal/requestlog"
)

func edgeDialect(path string) string {
	switch path {
	case "/v1/messages":
		return protocol.Anthropic
	case "/v1/responses":
		return protocol.OpenAIResponses
	case "/v1/chat/completions":
		return protocol.OpenAIChat
	}
	return ""
}

type worker struct {
	cert                                string
	preferH2                            bool
	profiles                            profileCache
	hooks                               *engine.Engine
	second                              edgePool
	pool                                edgePool
	meter                               *edgeMeter
	node, secret, endpoint, master, dir string
	gateway                             *Gateway
	client                              *http.Client
	proxy                               http.Handler
	slots                               chan struct{}
}

// NewEdgeHandler serves an independent data-plane ingress. Production uses
// guarded transports. Tests may substitute isolated TLS endpoints.
func NewEdgeHandler(master, id, secret string, transport http.RoundTripper, upstream http.RoundTripper) (*worker, error) {
	u, err := url.Parse(master)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" || !nodeName.MatchString(id) || id == "master" || len(secret) < 32 {
		return nil, errors.New("edge requires HTTPS OMNIGATE_MASTER_URL, OMNIGATE_NODE_ID and OMNIGATE_EDGE_SECRET (32+ characters)")
	}
	u.Path = ""
	reg := channel.NewRegistry(nil, slog.Default(), channel.RegistryOptions{Transport: upstream})
	g := New(nil, reg, nil, nil, nil, nil, slog.Default(), Options{})
	proxy := &httputil.ReverseProxy{Transport: transport, Rewrite: func(p *httputil.ProxyRequest) { p.SetURL(u); p.SetXForwarded() }, FlushInterval: -1}
	return &worker{hooks: engine.New(engine.Config{}, slog.Default()), meter: &edgeMeter{started: time.Now().UTC()}, master: u.String(), node: id, secret: secret, endpoint: "wss://" + u.Host + edgePath, gateway: g, client: &http.Client{Transport: transport, CheckRedirect: netguard.NoRedirect}, proxy: proxy, slots: make(chan struct{}, 16)}, nil
}

func RunEdge(ctx context.Context) error {
	dir := os.Getenv("OMNIGATE_EDGE_OUTBOX")
	if dir == "" {
		dir = "/data/edge-outbox"
	}
	sites, err := newEdgeSites(edgeSite{Host: os.Getenv("OMNIGATE_EDGE_HOST"), Master: os.Getenv("OMNIGATE_MASTER_URL"), ID: os.Getenv("OMNIGATE_NODE_ID"), Secret: os.Getenv("OMNIGATE_EDGE_SECRET")}, os.Getenv("OMNIGATE_EDGE_EXTRA_MASTERS"), dir)
	if err != nil {
		return err
	}
	if udp := os.Getenv("OMNIGATE_EDGE_QUIC_ADDR"); udp != "" {
		l, err := sites.listenQUIC(ctx, udp)
		if err != nil {
			return err
		}
		defer l.Close()
	}
	defer sites.close()
	if err = sites.start(ctx); err != nil {
		return err
	}

	addr := os.Getenv("OMNIGATE_HTTP_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	var trusted []netip.Prefix
	for _, raw := range strings.Split(os.Getenv("OMNIGATE_TRUSTED_PROXIES"), ",") {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		p, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			return errors.New("edge OMNIGATE_TRUSTED_PROXIES must contain CIDR prefixes")
		}
		trusted = append(trusted, p)
	}
	srv := http.Server{Addr: addr, Handler: httpx.Base(slog.Default(), trusted)(sites), ReadTimeout: 2 * time.Minute, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 64 << 10}
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		for _, w := range sites {
			w.gateway.StopDraining()
		}
		drain, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = srv.Shutdown(drain)
	}()
	slog.Info("edge listening", "node", os.Getenv("OMNIGATE_NODE_ID"), "addr", addr)
	if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	<-done
	return nil
}

func (w *worker) ServeHTTP(dst http.ResponseWriter, r *http.Request) {
	started := time.Now()
	if ip := httpx.ClientIP(r.Context()); ip.IsValid() {
		r.RemoteAddr = netip.AddrPortFrom(ip, 0).String()
	}
	if r.URL.Path == "/healthz" {
		if nonce := r.URL.Query().Get("nonce"); len(nonce) == 36 {
			if !hmac.Equal([]byte(r.Header.Get("X-Edge-Challenge")), []byte(proof(w.secret, "probe:"+nonce))) {
				http.NotFound(dst, r)
				return
			}
			check, stop := context.WithTimeout(r.Context(), 3*time.Second)
			defer stop()
			if w.post(check, "HEAD", nil) != nil {
				dst.WriteHeader(503)
				return
			}
			dst.Header().Set("X-Edge-Proof", proof(w.secret, nonce))
			w.meter.report(dst.Header(), w.secret, nonce)
			if w.dir != "" {
				if files, err := os.ReadDir(w.dir); err == nil {
					pending := 0
					for _, f := range files {
						if strings.HasPrefix(f.Name(), "pending-") && strings.HasSuffix(f.Name(), ".json") && f.Type().IsRegular() {
							pending++
						}
					}
					raw := strconv.Itoa(pending)
					dst.Header().Set("X-Edge-Pending", raw)
					dst.Header().Set("X-Edge-Queue-Proof", proof(w.secret, "queue:"+nonce+":"+raw))
				}
			}
			dst.Header().Set("Cache-Control", "no-store")
		}
		dst.WriteHeader(200)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/v1/") || strings.Contains(r.URL.Path, "..") || strings.Contains(r.URL.Path, "\\") {
		http.NotFound(dst, r)
		return
	}
	dialect := edgeDialect(r.URL.Path)
	if presentedKey(r) == "" || r.Method != http.MethodPost || dialect == "" || r.Header.Get("Origin") != "" {
		w.proxy.ServeHTTP(dst, r)
		return
	}
	select {
	case w.slots <- struct{}{}:
		defer func() { <-w.slots }()
	default:
		http.Error(dst, "edge busy", http.StatusServiceUnavailable)
		return
	}
	var lease bodyLease
	defer lease.release()
	body, compressed, err := readEdgeUpload(dst, r, &w.meter.compressionStats, &lease)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.Is(err, errLargeBusy) {
			dst.Header().Set("Retry-After", "5")
			http.Error(dst, errLargeBusy.Error(), http.StatusTooManyRequests)
		} else if errors.As(err, &tooBig) {
			http.Error(dst, tooLarge(edgeMax).Message, http.StatusRequestEntityTooLarge)
		} else {
			http.Error(dst, "invalid request body or unsupported encoding", http.StatusBadRequest)
		}
		return
	}
	uploaded := time.Now()
	info, summary, err := protocol.ParseEdgeInfo(dialect, body)
	if err != nil {
		r.Body = io.NopCloser(bytes.NewReader(body))
		w.proxy.ServeHTTP(dst, r)
		return
	}
	meta := summarize(r, dialect, info, body, summary)
	known := w.profiles.snapshot(&meta)
	meta.Upload = uploaded.Sub(started)
	meta.Parse = time.Since(uploaded)
	summaryInfo, parseErr := protocol.ParseInfo(dialect, meta.Summary)
	summaryInfo.BodyBytes = info.BodyBytes
	if parseErr != nil || summaryInfo != info || len(meta.Summary) > 96<<10 {
		r.Body = io.NopCloser(bytes.NewReader(body))
		w.proxy.ServeHTTP(dst, r)
		return
	}
	stream := &compressedStream{ResponseWriter: dst, enabled: acceptsGzip(r.Header), stats: &w.meter.compressionStats}
	dst = stream
	defer stream.finish()
	ctx, cancel := context.WithTimeout(r.Context(), time.Hour)
	defer cancel()
	dial, stop := context.WithTimeout(ctx, 12*time.Second)
	conn, err := w.openTurn(dial)
	stop()
	if err != nil {
		http.Error(dst, "edge master unavailable", http.StatusBadGateway)
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(65 << 20)
	hints, key := uploadHint(conn, r, info.Model)
	meta.BodyFollows = len(body) <= 4<<20 && hints.wants(key)
	meta.AcceptPrepared = true
	meta.ToolsV1 = true
	sentAt := time.Now()
	meta.Elapsed = sentAt.Sub(started)
	if sendEdge(ctx, conn, meta) != nil || (meta.BodyFollows && sendUpload(ctx, conn, body, compressed) != nil) {
		http.Error(dst, "edge handshake failed", http.StatusBadGateway)
		return
	}
	// Keep the reporting socket alive through the final write, even if the
	// caller disconnects after receiving the terminal event.
	wire, closeWire := context.WithTimeout(context.WithoutCancel(ctx), time.Hour)
	defer closeWire()
	frames := readEdgeFrames(wire, conn, cancel)
	localDone := false
	committed := false
	pending := ""
	for {
		var frame edgeFrame
		select {
		case <-ctx.Done():
			if localDone || r.Context().Err() != nil {
				return
			}
			if committed {
				panic(http.ErrAbortHandler)
			}
			http.Error(dst, "edge control channel interrupted", http.StatusBadGateway)
			return
		case frame = <-frames:
		}
		if frame.kind == 0 {
			break
		}
		b := frame.body
		if frame.kind == websocket.MessageBinary {
			if !committed {
				break
			}
			if _, err = dst.Write(b); err != nil {
				return
			}
			if f, ok := dst.(http.Flusher); ok {
				f.Flush()
			}
			continue
		}
		var cmd edgeCommand
		if json.Unmarshal(b, &cmd) != nil {
			break
		}
		switch cmd.Op {
		case "body":
			if committed || meta.BodyFollows || sendUpload(ctx, conn, body, compressed) != nil {
				break
			}
			continue
		case "headers":
			if committed {
				break
			}
			for k, v := range cmd.Header {
				dst.Header()[k] = v
			}
			dst.WriteHeader(cmd.Status)
			committed = true
			continue
		case "execute":
			if committed || cmd.Job == nil || w.profiles.apply(cmd.Job, known, w.hooks) != nil {
				break
			}
			for k, v := range cmd.Header {
				dst.Header()[k] = v
			}
			if cmd.Job.Prepared {
				cmd.Job.Body = body
				if cmd.Job.BodyFollows {
					next := <-frames
					if next.kind != websocket.MessageBinary || len(next.body) == 0 {
						break
					}
					cmd.Job.Body = next.body
				}
			}
			// Keep the upstream alive while the caller is connected, even if the control socket drops.
			run, finish := context.WithTimeout(r.Context(), time.Hour)
			before := time.Since(sentAt)
			result := w.execute(dst, r.WithContext(run), cmd.Job, dialect, info, body)
			result.BeforeExecute = before
			stream.finish()
			finish()
			if result.billable() && w.dir != "" && cmd.Job.Ticket != "" {
				pending, err = w.saveReceipt(receipt{Ticket: cmd.Job.Ticket, Usage: result.Usage})
				if err != nil {
					slog.Error("edge receipt persistence failed", "err", err)
					data, _ := json.Marshal(receipt{Ticket: cmd.Job.Ticket, Usage: result.Usage})
					fallback, end := context.WithTimeout(context.Background(), 12*time.Second)
					if postErr := w.post(fallback, "POST", data); postErr != nil {
						slog.Error("edge emergency settlement failed", "err", postErr)
					}
					end()
				}
			}
			committed = result.Error == nil
			localDone = committed
			// A client can disconnect immediately after the terminal SSE event.
			report, end := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
			err = sendEdge(report, conn, result)
			end()
			if err != nil {
				break
			}
			continue
		case "done":
			hints.record(key, cmd.WantBody)
			if cmd.Ack && pending != "" {
				w.remove(pending)
			}
			return
		}
		break
	}
	if !committed {
		http.Error(dst, "edge control channel interrupted", http.StatusBadGateway)
	} else if !localDone && ctx.Err() == nil {
		panic(http.ErrAbortHandler)
	}
}

// Retain only routing fields. The original body is available on demand for
// master execution and policies requiring inspection.
func summarize(r *http.Request, dialect string, info protocol.RequestInfo, body, summary []byte) edgeMeta {
	text, media := protocol.ReservationInput(body, dialect)
	headers := r.Header.Clone()
	for _, k := range []string{"Cookie", "Forwarded", "X-Forwarded-For", "X-Forwarded-Proto", "X-Real-IP", "Content-Length", "Connection", "Upgrade", "Proxy-Authorization"} {
		headers.Del(k)
	}
	return edgeMeta{Path: r.URL.Path, Remote: r.RemoteAddr, Query: r.URL.RawQuery, Header: headers, Summary: summary, Effort: protocol.LogEffort(dialect, body), Anchor: affinity.Anchor(dialect, body), Text: text, Media: media, Size: info.BodyBytes}
}

func (w *worker) execute(dst http.ResponseWriter, r *http.Request, job *edgeJob, dialect string, info protocol.RequestInfo, body []byte) edgeResult {
	st := &reqState{compression: &w.meter.compressionStats, job: job, dialect: dialect, start: time.Now(), entry: &requestlog.Entry{}, info: info, body: body, compat: job.Compat, retryEffort: job.Retry, stripReasoning: job.Strip}
	rt := &channel.Runtime{Plugin: job.hook, Channel: channel.Channel{ID: job.Channel, Config: channel.Config{GzipRequests: job.GzipRequests, TimeoutSeconds: job.Timeout, MaxTokensField: job.MaxTokensField}}}
	err, class := w.gateway.attempt(dst, r, st, rt, channel.TierPlatform)
	e := st.entry
	return edgeResult{
		MeasuredPlugin:  st.timing.calls[stagePlugin] > 0,
		MeasuredConvert: st.timing.calls[stageConvert] > 0,
		MeasuredConnect: st.timing.calls[stageConnect] > 0,
		MeasuredStream:  st.timing.calls[stageStream] > 0,
		Plugin:          st.timing.stages[stagePlugin], Convert: st.timing.stages[stageConvert], Connect: st.timing.stages[stageConnect], Error: err, Class: class, Next: st.nextEffort, Attempt: e.Attempts[0], Status: e.StatusCode, Warnings: e.CompatWarnings, ErrorClass: e.ErrorClass, ErrorMessage: e.ErrorMessage, Usage: e.Usage, TTFT: e.TTFTMs, Headers: st.timing.stages[stageHeaders], Stream: st.timing.stages[stageStream], FirstByte: st.upstreamTTFB, RetryAfter: st.retryAfter}
}
