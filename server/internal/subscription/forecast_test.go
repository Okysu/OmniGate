package subscription

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/identity"
	"omnigate/internal/protocol"
)

func TestUsageForecastShort(t *testing.T) {
	now := time.Date(2026, 10, 8, 18, 0, 0, 0, time.UTC)
	start := now.Add(-2 * time.Hour)
	h := usageHistory{view: &RuleUsage{WindowStart: &start, Used: "2", Remaining: "2"},
		end: now.Add(3 * time.Hour), rule: &compiledRule{Rule: Rule{Window: Window{Kind: WindowSession}}, dur: 5 * time.Hour, limit: DecInt(4)}}
	h.hours[0].count = 2
	h.hours[0].units = DecInt(1)
	if got := h.predict(start, now); got.Rate != "" {
		t.Fatal("sparse hour must not imply an exhaustion time")
	}
	h.hours[0].count = 5
	got := h.predict(start, now)
	if got.Rate != "1" || got.ExhaustsAt == nil || !got.ExhaustsAt.Equal(now.Add(2*time.Hour)) || got.Budget != "0.666666666" {
		t.Fatalf("unexpected short window %+v", got)
	}
	h.end = now.Add(2 * time.Hour)
	if got = h.predict(start, now); got.ExhaustsAt != nil || got.Left != "0" {
		t.Fatalf("hitting exactly at refresh is not an interruption: %+v", got)
	}
	start = now.Add(-5 * time.Minute)
	if h.predict(start, now).Rate != "" {
		t.Fatal("opening burst extrapolated")
	}
}

func TestUsageForecastProfileAndFlow(t *testing.T) {
	now := time.Date(2026, 10, 8, 18, 0, 0, 0, time.UTC)
	start := now.Add(-8 * 24 * time.Hour)
	h := usageHistory{view: &RuleUsage{Remaining: "4"}, end: now.Add(24 * time.Hour),
		rule: &compiledRule{Rule: Rule{Window: Window{Kind: WindowFlow}}, limit: DecInt(4), rate: MustDec("0.5")}}
	// All demand happens in one hour per day. The first 23 quiet hours
	// cannot bank extra Flow credit beyond the capacity of four.
	for d := 0; d < 7; d++ {
		h.hours[d*24].count = 20
		h.hours[d*24].units = DecInt(12)
	}
	if f := h.predict(now.Add(-40*time.Hour), now); f.Rate != "" {
		t.Fatal("one observed day is insufficient")
	}
	got := h.predict(start, now)
	if got.ExhaustsAt == nil || got.ExhaustsAt.Before(now.Add(23*time.Hour)) || !got.ExhaustsAt.Before(h.end) || got.Rate != "12" {
		t.Fatalf("burst should consume available storage: %+v", got)
	}
	h.end = now.Add(20 * time.Hour)
	if got = h.predict(start, now); got.ExhaustsAt != nil || got.Left != "4" {
		t.Fatalf("did not respect capacity: %+v", got)
	}
	h.rule.rate = Dec{}
	h.end = now.Add(24 * time.Hour)
	h.rule.limit = DecInt(20)
	h.view.Remaining = "20"
	if got = h.predict(start, now); got.Left != "8" || got.Rate != "12" {
		t.Fatalf("daily projection should preserve sample total: %+v", got)
	}
}

func TestHTTPSubscriptionForecast(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	user, other := f.user(identity.RoleUser), f.user(identity.RoleUser)
	p := f.plan(PlanInput{Duration: "4d", Models: []string{"sol", "glm"}, Rules: []Rule{
		{ID: "gpt", Meter: MeterCharge, Limit: "20", Window: Window{Kind: WindowPeriod, Every: "30d"}, Models: []string{"sol"}, ModelWeights: map[string]string{"sol": "0.85"}},
		{ID: "domestic", Meter: MeterCharge, Limit: "11", Window: Window{Kind: WindowLifetime}, Models: []string{"glm"}},
		{ID: "rolling", Meter: MeterRequests, Limit: "1000", Window: Window{Kind: WindowRolling, Duration: "1h"}},
		{ID: "all", Meter: MeterRequests, Limit: "2000", Window: Window{Kind: WindowLifetime}},
		{ID: "tokens", Meter: MeterTokensTotal, Limit: "100000", Models: []string{"sol"}, Window: Window{Kind: WindowLifetime}},
	}})
	sub, _ := f.grant(user.ID, p.ID, 1)
	foreign, _ := f.grant(other.ID, p.ID, 1)
	for i := 0; i < 72; i++ {
		at := f.now.Add(time.Duration(i)*time.Hour + time.Minute)
		f.record(sub.ID, "sol", protocol.Usage{Input: 100, CacheRead: 700, CacheWrite: 20, Output: 30}, "0.10", at)
		_, err := f.pool.Exec(f.ctx, `INSERT INTO request_logs (id,started_at,request_id,user_id,inbound,model,served_model,
			status_code,duration_ms,channel_tier,subscription_id,input_tokens,cache_read_tokens,cache_write_tokens,output_tokens,quota_charge_nano)
			VALUES ($1,$2,$3,$4,'openai.chat','alias','sol',200,10,'platform',$5,100,700,20,30,100000000)`,
			uuid.New(), at, uuid.NewString(), user.ID, sub.ID)
		if err != nil {
			t.Fatal(err)
		}
		if i%2 == 0 {
			f.record(sub.ID, "glm", protocol.Usage{}, "0.04", at)
		}
	}
	f.record(foreign.ID, "sol", protocol.Usage{}, "99", f.now)
	f.now = f.now.Add(72 * time.Hour)
	const path = "/api/billing/subscriptions"
	read := func(query string) []any {
		t.Helper()
		code, res := h.do(user, identity.RoleUser, "GET", path+query, nil)
		if code != http.StatusOK || res["total"] != float64(1) {
			t.Fatalf("status %d: %v", code, res)
		}
		row := res["items"].([]any)[0].(map[string]any)
		if row["id"] != sub.ID.String() {
			t.Fatal("wrong subscriber")
		}
		return row["rules"].([]any)
	}
	if read("")[0].(map[string]any)["forecast"] != nil {
		t.Fatal("forecast must be opt in")
	}
	rules := read("?forecast=1&userId=" + other.ID.String())
	for i, rate := range []string{"2.04", "0.48", "", "36", "20400"} {
		result, _ := rules[i].(map[string]any)["forecast"].(map[string]any)
		if rate == "" {
			if result != nil {
				t.Fatalf("rolling rules must not assume full reset: %v", result)
			}
			continue
		}
		if result["rate"] != rate || result["through"] != sub.EndsAt.Format(time.RFC3339Nano) || result["days"] != float64(3) {
			t.Fatalf("rule %d unexpected result %v", i, result)
		}
		if i == 0 && result["remainingTokens"] != float64(138800) || i == 1 && result["remainingTokens"] != nil {
			t.Fatalf("wrong remaining tokens for rule %d: %v", i, result)
		}
	}
	if f.mine(user.ID)[0].Rules[0].Used != "6.12" {
		t.Fatal("forecast changed quota")
	}
}
