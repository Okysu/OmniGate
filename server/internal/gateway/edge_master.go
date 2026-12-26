package gateway

import (
	"bytes"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/google/uuid"

	"omnigate/internal/authz"
	"omnigate/internal/channel"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/plugin"
	"omnigate/internal/protocol"
	"omnigate/internal/requestlog"
)

const edgePath = "/internal/edge/v1/turn"
const edgeMax = defaultBodyBytes

var nodeName = regexp.MustCompile("^[a-zA-Z0-9_-]{1,48}$")

// AllChannels is an explicit grant. A missing or empty legacy map alone never
// authorizes credentials. Private channels also require their owner to opt in.
type EdgeNode struct {
	Transport   string
	UDPPort     int
	AllChannels bool
	Disabled    bool
	BaseURL     string
	ID          string
	Secret      string
	Channels    map[uuid.UUID]string
}

func ParseEdgeNodes(raw string) ([]EdgeNode, error) {
	if raw == "" {
		return nil, nil
	}
	var nodes []EdgeNode
	invalid := errors.New("invalid OMNIGATE_EDGE_NODES: expected unique IDs, secrets (32+ characters) and channel UUID to host mappings")
	if json.Unmarshal([]byte(raw), &nodes) != nil {
		return nil, invalid
	}
	names, secrets := map[string]bool{}, map[string]bool{}
	for _, n := range nodes {
		if !validTransport(n.Transport, n.UDPPort) || (n.usesQUIC() && n.BaseURL == "") || (n.BaseURL != "" && !validEdgeBase(n.BaseURL)) || !nodeName.MatchString(n.ID) || n.ID == "master" || names[n.ID] || len(n.Secret) < 32 || secrets[n.Secret] || (n.AllChannels && len(n.Channels) != 0) || (!n.AllChannels && len(n.Channels) == 0) {
			return nil, invalid
		}
		names[n.ID], secrets[n.Secret] = true, true
		for id, h := range n.Channels {
			if id == uuid.Nil || h == "" || strings.ContainsAny(strings.TrimPrefix(h, "http://"), "/@?#* ") {
				return nil, invalid
			}
		}
	}
	return nodes, nil
}

// Read control frames even while the local handler is blocked on upstream
// I/O. Losing the peer cancels that work, including a long-running stream.
type edgeFrame struct {
	kind websocket.MessageType
	body []byte
}

func readEdgeFrames(ctx context.Context, conn edgeWire, cancel context.CancelFunc) <-chan edgeFrame {
	frames := make(chan edgeFrame)
	go func() {
		defer close(frames)
		defer cancel()
		for {
			kind, b, err := conn.Read(ctx)
			if err != nil {
				return
			}
			select {
			case frames <- edgeFrame{kind, b}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return frames
}

type edgeContextKey struct{}
type edgeMeta struct {
	BodyFollows                         bool `json:",omitempty"`
	ProfilesV1                          bool
	ToolsV1                             bool `json:",omitempty"` // converts and restores agent tools
	Known                               []string
	Upload, Parse                       time.Duration
	AcceptPrepared                      bool
	Elapsed                             time.Duration
	Path, Query, Remote, Effort, Anchor string
	Header                              http.Header
	Summary                             json.RawMessage
	Size                                int
	Text, Media                         int64
}
type edgeJob struct {
	ProfileID                                            string       `json:",omitempty"`
	Profile                                              *edgeProfile `json:",omitempty"`
	hook                                                 *plugin.Loaded
	Prepared                                             bool
	BodyFollows                                          bool
	Body                                                 []byte `json:"-"`
	GzipRequests                                         bool
	Ticket                                               string
	URL, Model, Dialect, CacheKey, Retry, MaxTokensField string
	Header                                               http.Header
	Compat                                               protocol.Compat
	Strip                                                bool
	Timeout                                              int
	Channel                                              uuid.UUID
	Tools                                                *protocol.ToolPolicy `json:",omitempty"` // only for ToolsV1 workers
	Drain                                                int                  `json:",omitempty"` // seconds (drain.go); older workers ignore it
}
type edgeCommand struct {
	WantBody bool `json:",omitempty"`
	Ack      bool
	Op       string
	Header   http.Header
	Status   int
	Job      *edgeJob
}
type edgeResult struct {
	MeasuredPlugin, MeasuredConvert, MeasuredConnect, MeasuredStream bool
	Plugin, Convert, Connect, BeforeExecute                          time.Duration
	Error                                                            *protocol.GatewayError
	Class, Next                                                      string
	Attempt                                                          requestlog.Attempt
	Status                                                           int
	ErrorClass, ErrorMessage, Warnings                               *string
	Usage                                                            protocol.Usage
	TTFT                                                             *int64
	Headers, Stream, FirstByte, RetryAfter                           time.Duration
}
type edgeSession struct {
	ambiguous, receipt, acked bool
	frames                    <-chan edgeFrame
	ctx                       context.Context
	conn                      edgeWire
	node                      EdgeNode
	meta                      edgeMeta
	full, wanted              bool
}

func (s *edgeSession) local(rt *channel.Runtime, tier channel.Tier) bool {
	if rt.Scope == authz.ScopePrivate {
		return tier == channel.TierOwn && s.authorizedHost(rt) != ""
	}
	return (tier == channel.TierPlatform || (tier == channel.TierOwn && rt.Scope == authz.ScopeGlobal)) &&
		s.authorizedHost(rt) != ""
}

func (s *edgeSession) authorizedHost(rt *channel.Runtime) string {
	h := edgeHost(rt)
	if h == "" || (!s.node.AllChannels && h != s.node.Channels[rt.ID]) {
		return ""
	}
	if rt.Scope == authz.ScopePrivate && !rt.Config.EdgeEnabled {
		return ""
	}
	return strings.TrimPrefix(h, "http://")
}
func edgeFailure() *protocol.GatewayError {
	return protocol.NewError(protocol.ErrUpstreamUnavailable, "edge connection failed")
}
func (st *reqState) fullBody() ([]byte, error) {
	if st.edge != nil {
		st.edge.wanted = true
	}
	return st.receiveBody()
}

func (st *reqState) receiveBody() ([]byte, error) {
	s := st.edge
	if s == nil || s.full {
		return st.body, nil
	}
	defer st.endStage(stageTransfer, time.Now())
	if !s.meta.BodyFollows {
		if err := sendEdge(s.ctx, s.conn, edgeCommand{Op: "body"}); err != nil {
			return nil, err
		}
	}
	frame := <-s.frames
	b := frame.body
	if frame.kind != websocket.MessageBinary || len(b) != s.meta.Size {
		return nil, errors.New("invalid edge body")
	}
	info, err := protocol.ParseInfo(st.dialect, b)
	if err != nil || info != st.info {
		return nil, errors.New("inconsistent edge metadata")
	}
	st.body = b
	s.full = true
	return b, nil
}

// Master responses (including admission errors and non-delegated fallbacks)
// share the control socket. Binary messages preserve SSE frame boundaries.
type edgeWriter struct {
	*edgeSession
	header http.Header
	sent   bool
}

func (w *edgeWriter) Header() http.Header { return w.header }
func (w *edgeWriter) Flush()              {}
func (w *edgeWriter) WriteHeader(code int) {
	if w.sent {
		return
	}
	w.sent = true
	_ = sendEdge(w.ctx, w.conn, edgeCommand{Op: "headers", Header: w.header, Status: code})
}
func (w *edgeWriter) Write(b []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(200)
	}
	if err := w.conn.Write(w.ctx, websocket.MessageBinary, b); err != nil {
		return 0, err
	}
	return len(b), nil
}

func (g *Gateway) WithEdges(next http.Handler, manager *EdgeManager) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != edgePath && r.URL.Path != receiptPath {
			next.ServeHTTP(w, r)
			return
		}
		v, err := manager.snapshot(r.Context())
		if err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		for _, node := range v.nodes {
			if r.Header.Get("X-Omnigate-Node") != node.ID || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+node.Secret)) != 1 {
				continue
			}
			if r.URL.Path == receiptPath {
				if r.Method == http.MethodHead && !node.Disabled {
					w.Header().Set("X-Edge-Transport", node.Transport)
					if node.usesQUIC() {
						w.Header().Set("X-Edge-QUIC", "enabled")
					}
					manager.offerQUIC(r, node, next)
				}
				g.receiveReceipt(w, r, node)
				return
			}
			if node.Disabled {
				http.NotFound(w, r)
				return
			}
			if r.Method == http.MethodPost && r.Header.Get("Content-Type") == duplexType {
				serveDuplex(w, r, manager, node, next)
				return
			}
			opts := &websocket.AcceptOptions{CompressionMode: websocket.CompressionNoContextTakeover}
			if r.Header.Get("Sec-WebSocket-Protocol") == muxProtocol {
				opts = &websocket.AcceptOptions{Subprotocols: []string{muxProtocol}}
			}
			conn, err := websocket.Accept(w, r, opts)
			if err != nil {
				return
			}
			defer conn.CloseNow()
			if conn.Subprotocol() == muxProtocol {
				serveMux(r.Context(), conn, manager, node, r.Host, next)
			} else {
				serveTurn(r.Context(), conn, node, r.Host, next)
			}
			return
		}
		http.NotFound(w, r)
	})
}

func serveTurn(parent context.Context, conn edgeWire, node EdgeNode, host string, next http.Handler) {
	conn.SetReadLimit(256 << 10)
	ctx, cancel := context.WithTimeout(parent, time.Hour)
	defer cancel()
	s := &edgeSession{ctx: ctx, conn: conn, node: node}
	initial, stop := context.WithTimeout(ctx, 15*time.Second)
	defer stop()
	kind, raw, err := conn.Read(initial)
	if err != nil || kind != websocket.MessageText || json.Unmarshal(raw, &s.meta) != nil {
		return
	}
	m := s.meta
	if m.Elapsed < 0 || m.Elapsed > time.Hour || edgeDialect(m.Path) == "" || m.Size < 1 || m.Size > edgeMax || m.Header == nil || m.Text < 0 || m.Media < 0 {
		return
	}
	conn.SetReadLimit(edgeMax)
	s.frames = readEdgeFrames(ctx, conn, cancel)
	if ws, ok := conn.(*websocket.Conn); ok {
		go keepEdgeAlive(ctx, ws, cancel)
	}
	turn, err := http.NewRequestWithContext(context.WithValue(ctx, edgeContextKey{}, s), http.MethodPost, m.Path, bytes.NewReader(m.Summary))
	if err != nil {
		return
	}
	turn.URL.RawQuery = m.Query
	turn.RemoteAddr = m.Remote
	turn.Header = m.Header
	turn.Host = host
	turn.RequestURI = turn.URL.RequestURI()
	next.ServeHTTP(&edgeWriter{edgeSession: s, header: make(http.Header)}, turn)
	_ = sendEdge(ctx, conn, edgeCommand{Op: "done", Ack: s.acked, WantBody: s.full && s.wanted})
}

func keepEdgeAlive(ctx context.Context, conn *websocket.Conn, cancel context.CancelFunc) {
	t := time.NewTicker(20 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			probe, stop := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(probe)
			stop()
			if err != nil {
				cancel()
				_ = conn.CloseNow()
				return
			}
		}
	}
}

func (s *edgeSession) report(out *edgeResult) error {
	f, ok := <-s.frames
	if !ok || f.kind != websocket.MessageText {
		return errors.New("edge result unavailable")
	}
	return json.Unmarshal(f.body, out)
}

func (g *Gateway) delegate(r *http.Request, st *reqState, rt *channel.Runtime, dialect, model string, ov *channel.RequestOverride, prepared []byte, att *requestlog.Attempt, fail failFunc) (*protocol.GatewayError, string) {
	s := st.edge
	payload := prepared
	if payload == nil {
		payload = []byte("{}") // set JSON headers for worker-side conversion
	}
	req, err := rt.NewRequest(r.Context(), dialect, payload, r.Header, g.opts.UserAgent, ov)
	base, parseErr := url.Parse(rt.BaseURL)
	if err != nil || parseErr != nil || req.URL.User != nil || req.URL.Scheme != base.Scheme || req.URL.Host == "" || req.URL.Host != s.authorizedHost(rt) {
		return fail(edgeFailure(), "", false)
	}
	job := &edgeJob{GzipRequests: rt.Config.GzipRequests, URL: req.URL.String(), Header: req.Header, Channel: rt.ID, Dialect: dialect, Model: model, MaxTokensField: rt.MaxTokensField(), Timeout: rt.Config.TimeoutSeconds, CacheKey: st.affinity.PromptCacheKey(), Compat: st.compat, Strip: st.stripReasoning, Retry: st.retryEffort}
	job.Prepared = prepared != nil
	if p := st.toolPolicy(rt); p != (protocol.ToolPolicy{}) {
		job.Tools = &p
	}
	job.Drain = int(g.drainFor(r.Context(), st) / time.Second)
	bundle := rt.Plugin.EdgeBundle()
	if job.Prepared {
		bundle = "" // the hooks already ran here
	}
	job.syncProfile(s.meta, bundle)
	job.BodyFollows = job.Prepared && !bytes.Equal(prepared, st.body)
	// A ticket authorizes paid recovery. Free turns still report usage.
	if st.entry.ChannelTier == string(channel.TierPlatform) {
		job.Ticket, err = g.makeTicket(st)
		if err != nil {
			return fail(edgeFailure(), "", false)
		}
	}
	head := make(http.Header)
	head.Set(httpx.RequestIDHeader, st.entry.RequestID)
	att.ExecutionNode = s.node.ID
	var out edgeResult
	started := time.Now()
	err = sendEdge(s.ctx, s.conn, edgeCommand{Op: "execute", Job: job, Header: head})
	if err == nil && job.BodyFollows {
		err = s.conn.Write(s.ctx, websocket.MessageBinary, prepared)
	}
	if err != nil || s.report(&out) != nil {
		s.ambiguous = true
		// The worker may already have streamed output. Never replay an ambiguous attempt.
		return fail(edgeFailure(), "", false)
	}
	att.StatusCode = out.Attempt.StatusCode
	att.UpstreamEffort = out.Attempt.UpstreamEffort
	att.ReasoningReported = out.Attempt.ReasoningReported
	if !job.Prepared {
		st.entry.CompatWarnings = out.Warnings
	}
	st.sentEffort, st.nextEffort, st.retryAfter = att.UpstreamEffort, out.Next, out.RetryAfter
	if out.MeasuredPlugin || out.Plugin > 0 {
		st.timing.add(stagePlugin, out.Plugin)
	}
	if out.MeasuredConvert || out.Convert > 0 {
		st.timing.add(stageConvert, out.Convert)
	}
	if out.MeasuredConnect || out.Connect > 0 {
		st.timing.add(stageConnect, out.Connect)
	}
	st.timing.add(stageHeaders, out.Headers)
	if out.MeasuredStream || out.Stream > 0 {
		st.timing.add(stageStream, out.Stream)
	}
	if out.Error != nil {
		if att.StatusCode == 401 || att.StatusCode == 403 {
			g.reg.ReportAuthFailure(rt.ID, att.StatusCode)
		}
		return fail(out.Error, out.Class, out.Class != "" && out.Class != retryEffort)
	}
	if out.Status == 0 || out.TTFT == nil {
		return fail(edgeFailure(), "", false)
	}
	s.receipt = job.Ticket != "" && out.billable()
	st.entry.StatusCode, st.entry.ErrorClass, st.entry.ErrorMessage = out.Status, out.ErrorClass, out.ErrorMessage
	st.entry.Usage = out.Usage
	st.entry.Usage.ReasoningReported = att.ReasoningReported != nil && *att.ReasoningReported
	st.written = true
	st.firstByte = st.timing.now()
	// Edge measures from metadata send through receiving the final job.
	// Subtract Master work only once, without comparing wall clocks.
	if s.meta.ProfilesV1 && out.BeforeExecute >= 0 && out.BeforeExecute <= time.Hour {
		dispatch := max(0, out.BeforeExecute-started.Sub(st.start))
		st.timing.add(stageDispatch, dispatch)
		started = started.Add(dispatch)
		st.firstByte = st.timing.now()
	}
	st.firstByte.at = started.Add(time.Duration(*out.TTFT) * time.Millisecond)
	ttft := st.firstByte.at.Sub(st.start).Milliseconds()
	st.entry.TTFTMs = &ttft
	st.upstreamTTFB = out.FirstByte
	target := channel.Target{Channel: rt.ID, Model: st.info.Model}
	if out.ErrorClass == nil {
		g.reg.Breaker.Success(target)
		g.latency.Observe(rt.ID, st.info.Model, out.FirstByte)
	} else if *out.ErrorClass != protocol.ErrClientClosed {
		g.reg.Breaker.Failure(target, channel.FailTransient, "edge stream interrupted", 0)
	} else {
		g.reg.Breaker.Release(target)
	}
	return nil, ""
}
