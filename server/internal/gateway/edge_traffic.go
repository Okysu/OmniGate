package gateway

import (
	"bufio"
	"context"
	"crypto/hmac"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/hashicorp/yamux"
)

type edgeRates struct {
	Upload   int64 `json:"upBps"`
	Download int64 `json:"downBps"`
}
type edgeTraffic struct {
	QUIC       *quicMetrics `json:"quic,omitempty"`
	Transport  string       `json:"transport,omitempty"`
	HTTP2Links int          `json:"http2Links"`
	Links      int          `json:"links"`
	LinkRTTs   []int64      `json:"linkRtts,omitempty"`
	LinkUp     int64        `json:"linkUpSaved"`
	LinkDown   int64        `json:"linkDownSaved"`
	RTT        int64        `json:"linkRttMs"`
	Connected  bool         `json:"multiplexed"`
	Streams    int          `json:"activeStreams"`
	Rates      *edgeRates   `json:"rates"`
	Client     int64        `json:"clientSaved"`
	Upstream   int64        `json:"upstreamSaved"`
	Stream     int64        `json:"streamSaved"`
	Started    time.Time    `json:"startedAt"`
}
type edgeMeter struct {
	mode             atomic.Pointer[string]
	quic             atomic.Pointer[quicLink]
	h2               [2]atomic.Bool
	links            [2]atomic.Pointer[yamux.Session]
	rtts             [2]atomic.Int64
	linkUp, linkDown atomic.Int64
	compressionStats
	started time.Time
	rates   atomic.Pointer[edgeRates]
}

type netSample struct {
	at     time.Time
	rx, tx int64
}

// Linux exposes counters for this network namespace. In bridge mode this
// includes control traffic, reverse proxy traffic and upstream connections.
func interfaceBytes(r io.Reader, at time.Time) (netSample, bool) {
	sc := bufio.NewScanner(r)
	s := netSample{at: at}
	found := false
	for sc.Scan() {
		name, line, ok := strings.Cut(sc.Text(), ":")
		if !ok || strings.TrimSpace(name) == "lo" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 9 {
			continue
		}
		rx, e1 := strconv.ParseInt(fields[0], 10, 64)
		tx, e2 := strconv.ParseInt(fields[8], 10, 64)
		if e1 != nil || e2 != nil || rx < 0 || tx < 0 {
			return netSample{}, false
		}
		found = true
		s.rx += rx
		s.tx += tx
	}
	return s, found && sc.Err() == nil
}
func rateSince(prev, now netSample) *edgeRates {
	elapsed := now.at.Sub(prev.at).Seconds()
	if prev.at.IsZero() || elapsed <= 0 || now.rx < prev.rx || now.tx < prev.tx {
		return nil
	}
	return &edgeRates{Upload: int64(float64(now.tx-prev.tx) / elapsed), Download: int64(float64(now.rx-prev.rx) / elapsed)}
}
func (m *edgeMeter) sample(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var prev netSample
	for {
		f, err := os.Open("/proc/net/dev")
		if err != nil {
			m.rates.Store(nil)
			return
		}
		now, ok := interfaceBytes(f, time.Now())
		f.Close()
		if ok {
			m.rates.Store(rateSince(prev, now))
			prev = now
		} else {
			m.rates.Store(nil)
			prev = netSample{}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}
func (m *edgeMeter) report(h http.Header, secret, nonce string) {
	v := edgeTraffic{Rates: m.rates.Load(), Started: m.started, Client: m.client.Load(), Upstream: m.upstream.Load(), Stream: m.stream.Load()}
	v.LinkUp, v.LinkDown = m.linkUp.Load(), m.linkDown.Load()
	for i := range m.links {
		if s := m.links[i].Load(); s != nil && !s.IsClosed() {
			v.Connected = true
			v.Links++
			if m.h2[i].Load() {
				v.HTTP2Links++
			}
			v.Streams += s.NumStreams()
			if d := m.rtts[i].Load(); d > 0 {
				v.RTT += d
				v.LinkRTTs = append(v.LinkRTTs, d)
			}
		}
	}
	if len(v.LinkRTTs) > 0 {
		v.RTT /= int64(len(v.LinkRTTs))
	}
	v.Transport = m.transport()
	if l := m.quic.Load(); l != nil && l.conn.Context().Err() == nil {
		v.QUIC = l.stats()
		v.Connected = true
	}
	b, _ := json.Marshal(v)
	data := base64.RawURLEncoding.EncodeToString(b)
	h.Set("X-Edge-Traffic", data)
	h.Set("X-Edge-Traffic-Proof", proof(secret, "traffic:"+nonce+":"+data))
}
func readTraffic(h http.Header, secret, nonce string) *edgeTraffic {
	data := h.Get("X-Edge-Traffic")
	if len(data) == 0 || len(data) > 2048 || !hmac.Equal([]byte(h.Get("X-Edge-Traffic-Proof")), []byte(proof(secret, "traffic:"+nonce+":"+data))) {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(data)
	var v edgeTraffic
	if err != nil || json.Unmarshal(b, &v) != nil || v.Started.IsZero() {
		return nil
	}
	return &v
}
