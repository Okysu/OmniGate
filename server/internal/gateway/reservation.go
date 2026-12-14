package gateway

import (
	"sync"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/money"
	"omnigate/internal/pricing"
	"omnigate/internal/protocol"
)

func chatHold(dialect string) bool {
	return dialect == protocol.OpenAIChat || dialect == protocol.OpenAIResponses || dialect == protocol.Anthropic
}

type holdKey struct {
	user, key uuid.UUID
	model     string
}

func (st *reqState) holdKey(model string) holdKey {
	return holdKey{st.auth.UserID, st.auth.Key.ID, model}
}

// Bounded, process-local observations. Never retain prompt data. A cold or
// restarted instance falls back to uncached input and the full output limit.
type holdHistory struct {
	mu      sync.Mutex
	samples map[holdKey][8]holdSample
}

type holdSample struct {
	at           time.Time
	read, output int64
}

func (h *holdHistory) observe(k holdKey, at time.Time, u protocol.Usage) {
	if u.Estimated || u.Output <= 0 || u.CacheRead < 0 || u.Output > 1<<30 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.samples == nil {
		h.samples = make(map[holdKey][8]holdSample)
	}
	samples, found := h.samples[k]
	if !found && len(h.samples) >= 4096 {
		for old := range h.samples {
			delete(h.samples, old)
			break
		}
	}
	copy(samples[1:], samples[:len(samples)-1])
	samples[0] = holdSample{at, u.CacheRead, u.Output}
	h.samples[k] = samples
}

func (h *holdHistory) estimate(k holdKey, at time.Time, text, media, output int64) protocol.Usage {
	h.mu.Lock()
	samples := h.samples[k]
	h.mu.Unlock()
	// Discount no more than half the text, and only as far as the least
	// cached recent request. A single miss disables the cache adjustment.
	read, peak, n := text/2, int64(0), 0
	for _, s := range samples {
		if s.at.IsZero() || s.at.Before(at.Add(-30*time.Minute)) || s.at.After(at) {
			continue
		}
		read = min(read, s.read)
		peak = max(peak, s.output)
		n++
	}
	if n < 4 {
		read = 0
	} else {
		output = min(output, max(4096, 2*peak))
	}
	return protocol.Usage{Input: text - read + media, CacheRead: read, Output: output}
}

// Retain the raw price overflow check at admission. The cap only changes
// the temporary hold and never discounts a fixed per-request fee.
func adjustedHold(sell *pricing.Price, at time.Time, group pricing.Multiplier, usage protocol.Usage, raw, capAmount money.Amount) money.Amount {
	estimate, err := sell.Compute(usage, at, group)
	if err != nil {
		return raw
	}
	estimate = min(raw, estimate)
	if capAmount > 0 && estimate > capAmount {
		fixed, err := sell.Compute(protocol.Usage{}, at, group)
		if err == nil {
			estimate = min(estimate, max(fixed, capAmount))
		}
	}
	return estimate
}
