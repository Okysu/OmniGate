package routing

import (
	"math"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Performance tracks recent upstream outcomes per channel and serving model.
// A neutral prior gives cold channels traffic. Old evidence fades even when
// no requests are sent, so an idle channel can recover its configured weight.
type Performance struct {
	mu        sync.Mutex
	entries   map[latencyKey]performanceSample
	nextSweep time.Time
}

type performanceSample struct {
	at           time.Time
	score, count float64
}

const performanceTTL = 30 * time.Minute

func (p performanceSample) decay(now time.Time) float64 {
	age := max(now.Sub(p.at), 0)
	if age >= performanceTTL {
		return 0
	}
	return math.Exp2(-float64(age) / float64(5*time.Minute))
}

func (p *Performance) Observe(id uuid.UUID, model string, success bool, ttfb time.Duration, now time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.entries == nil {
		p.entries = make(map[latencyKey]performanceSample)
	}
	if !now.Before(p.nextSweep) {
		for k, s := range p.entries {
			if now.Sub(s.at) >= performanceTTL {
				delete(p.entries, k)
			}
		}
		p.nextSweep = now.Add(time.Minute)
	}
	key := latencyKey{id, model}
	s, known := p.entries[key]
	if !known && len(p.entries) >= 8192 {
		return
	}
	// Give each successive sample a little more influence than older ones,
	// even for a very busy channel.
	d := 0.95 * s.decay(now)
	quality := 0.0
	if success {
		quality = 2 / (1 + max(ttfb.Seconds(), 0))
	}
	p.entries[key] = performanceSample{at: now, score: s.score*d + quality, count: s.count*d + 1}
}

func (p *Performance) Factor(id uuid.UUID, model string, now time.Time) float64 {
	p.mu.Lock()
	s := p.entries[latencyKey{id, model}]
	p.mu.Unlock()
	d := s.decay(now)
	return (2 + s.score*d) / (2 + s.count*d)
}
