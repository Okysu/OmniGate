package gateway

import (
	"context"
	"github.com/quic-go/quic-go"
	"github.com/quic-go/quic-go/qlog"
	"github.com/quic-go/quic-go/qlogwriter"
	"sync"
	"sync/atomic"
)

func (m *edgeMeter) transport() string {
	if v := m.mode.Load(); v != nil && *v != "" {
		return *v
	}
	return "auto"
}

type quicMetrics struct {
	RTT           int64  `json:"rttMs"`
	Active        int64  `json:"activeStreams"`
	Packets       uint64 `json:"packetsSent"`
	Lost          uint64 `json:"packetsLost"`
	Retransmitted int64  `json:"retransmittedBytes"`
}

func (l *quicLink) stats() *quicMetrics {
	s := l.conn.ConnectionStats()
	v := &quicMetrics{RTT: s.SmoothedRTT.Milliseconds(), Active: l.active.Load(), Packets: s.PacketsSent, Lost: s.PacketsLost}
	if t, ok := l.conn.QlogTrace().(*streamTrace); ok {
		v.Retransmitted = t.bytes.Load()
	}
	return v
}

// Count repeated STREAM payload ranges, not lost packets, headers or ACKs.
// Bound history for long-running connections. No packet content is stored.
type streamTrace struct {
	mu   sync.Mutex
	ends [256]struct {
		id  qlog.StreamID
		end int64
	}
	bytes atomic.Int64
}

func newStreamTrace(context.Context, bool, quic.ConnectionID) qlogwriter.Trace { return &streamTrace{} }
func (t *streamTrace) AddProducer() qlogwriter.Recorder                        { return t }
func (*streamTrace) Close() error                                              { return nil }
func (t *streamTrace) RecordEvent(e qlogwriter.Event) {
	p, ok := e.(qlog.PacketSent)
	if !ok {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, frame := range p.Frames {
		f, ok := frame.Frame.(*qlog.StreamFrame)
		if !ok || f.Length <= 0 {
			continue
		}
		slot := &t.ends[(uint64(f.StreamID)/4)%256]
		if slot.id != f.StreamID {
			slot.id = f.StreamID
			slot.end = 0
		}
		if f.Offset < slot.end {
			t.bytes.Add(min(slot.end-f.Offset, f.Length))
		}
		slot.end = max(slot.end, f.Offset+f.Length)
	}
}
