package gateway

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/money"
	"omnigate/internal/pricing"
	"omnigate/internal/protocol"
)

func TestHoldHistory(t *testing.T) {
	var h holdHistory
	now := time.Now()
	k := holdKey{uuid.New(), uuid.New(), "m"}
	raw := protocol.Usage{Input: 104096, Output: 100000}
	check := func(key holdKey, at time.Time, want protocol.Usage) {
		t.Helper()
		if got := h.estimate(key, at, 100000, 4096, raw.Output); got != want {
			t.Fatalf("got %+v want %+v", got, want)
		}
	}
	h.observe(k, now, protocol.Usage{CacheRead: 99100, Output: 500, Estimated: true})
	for i := range 3 {
		h.observe(k, now, protocol.Usage{CacheRead: 69110, Output: int64(2000 + i*500)})
	}
	check(k, now, raw)
	h.observe(k, now, protocol.Usage{CacheRead: 69110, Output: 400})
	check(k, now, protocol.Usage{Input: 54096, CacheRead: 50000, Output: 6000})
	check(holdKey{k.user, k.key, "other"}, now, raw)
	check(holdKey{k.user, uuid.New(), k.model}, now, raw)
	check(holdKey{uuid.New(), k.key, k.model}, now, raw)
	check(k, now.Add(31*time.Minute), raw)
	h.observe(k, now, protocol.Usage{Output: 10, CacheRead: 321})
	check(k, now, protocol.Usage{Input: 103775, CacheRead: 321, Output: 6000})
	h.observe(k, now, protocol.Usage{Output: 10})
	check(k, now, protocol.Usage{Input: 104096, Output: 6000})
	if got := h.estimate(k, now, 123, 0, 0); got.Input != 123 || got.Output != 0 {
		t.Fatal(got)
	}
}

func TestHoldCap(t *testing.T) {
	p := &pricing.Price{PerRequest: money.MustParse("0.1"), InputPerM: money.MustParse("2")}
	u := protocol.Usage{Input: 1000000}
	for _, tc := range []struct{ cap, want string }{{"0", "2.1"}, {"0.01", "0.1"}, {"1", "1"}, {"4", "2.1"}} {
		if got := adjustedHold(p, time.Now(), pricing.One, u, money.MustParse("2.1"), money.MustParse(tc.cap)); got != money.MustParse(tc.want) {
			t.Errorf("cap %s: %v", tc.cap, got)
		}
	}
}
