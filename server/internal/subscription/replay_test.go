package subscription

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/money"
	"omnigate/internal/protocol"
)

func replayOffer(rules ...Rule) *Plan {
	price := money.MustParse("49")
	return &Plan{ID: uuid.New(), Status: PlanActive, Duration: "30d", Stock: -1, ListPrice: &price, Rules: rules, Group: "g"}
}

func TestReplayWeightsAndGrouping(t *testing.T) {
	now := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	weekly := Rule{ID: "week", Meter: MeterCharge, Limit: "5", Window: Window{Kind: WindowSession, Duration: "7d"}, ModelWeights: map[string]string{"a": "0.5"}}
	small := replayOffer(weekly)
	small.Models = []string{"a"}
	wide := replayOffer(weekly)
	wide.Models = []string{"a", "b"}
	other := replayOffer(weekly)
	other.Group = "another"
	other.Models = []string{"c"}
	hidden, sold := replayOffer(weekly), replayOffer(weekly)
	hidden.Hidden = true
	sold.Stock = 0
	var history []ReplayRequest
	for i, m := range []string{"a", "a", "a", "a", "a", "a", "b", "c", "d"} {
		history = append(history, ReplayRequest{At: now.Add(time.Duration(i-10) * time.Hour), Model: m, Charge: money.MustParse("2"), WalletDebit: money.MustParse("1.9"), Usage: protocol.Usage{Input: 10, CacheRead: 80, CacheWrite: 10, Output: 20}})
	}
	got, err := ReplayPlans(context.Background(), []*Plan{small, wide, other, hidden, sold}, history, now)
	if err != nil || len(got) != 3 {
		t.Fatalf("offers %#v err %v", got, err)
	}
	r := got[0]
	if r.Requests != 6 || r.GroupRequests != 7 || got[1].GroupRequests != 7 || got[2].GroupRequests != 1 || r.Days[29] != 2 || r.ShortByRule["week"] != 1 || r.TokenEstimates["week"] != 600 || r.Recent != (RecentMix{6, 600, 120, 480}) || r.WalletOnlyTotal != "11.4" {
		t.Fatalf("unexpected replay %+v", r)
	}
	history[6].Unpriced = true
	history[0].WalletDebit = 0
	got, err = ReplayPlans(context.Background(), []*Plan{small, wide}, history, now)
	if err != nil || len(got) != 1 || got[0].GroupRequests != 7 || got[0].WalletOnlyTotal != "" {
		t.Fatalf("must not treat missing price as free %+v %v", got, err)
	}
}

func TestReplayIndependentPoolsAndConcurrentWindows(t *testing.T) {
	now := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	start := now.Add(-ReplayPeriod)
	p := replayOffer(
		Rule{ID: "short", Meter: MeterRequests, Limit: "1", Window: Window{Kind: WindowSession, Duration: "5h"}, Models: []string{"a"}},
		Rule{ID: "week", Meter: MeterRequests, Limit: "2", Window: Window{Kind: WindowSession, Duration: "7d"}, Models: []string{"a"}},
		Rule{ID: "second", Meter: MeterTokensTotal, Limit: "3", Window: Window{Kind: WindowLifetime}, Models: []string{"b"}},
	)
	var h []ReplayRequest
	for i, hour := range []int{-1, 0, 2, 5, 24, 48, 72, 168, 720} {
		m := "a"
		if i == 5 || i == 6 {
			m = "b"
		}
		h = append(h, ReplayRequest{At: start.Add(time.Duration(hour) * time.Hour), Model: m, Usage: protocol.Usage{Input: 1, CacheRead: 1, Output: 1}})
	}
	got, err := ReplayPlans(context.Background(), []*Plan{p}, h, now)
	if err != nil || len(got) != 1 {
		t.Fatal(err, got)
	}
	r := got[0]
	if r.Requests != 7 || !slices.Equal(r.Days[:8], []int{2, 2, 1, 2, 0, 0, 0, 1}) || r.ShortByRule["short"] != 1 || r.ShortByRule["week"] != 1 || r.ShortByRule["second"] != 1 || len(r.TokenEstimates) != 0 {
		t.Fatalf("dual windows %#v", r)
	}
}

func TestReplayFlowRollingAndSparseHistory(t *testing.T) {
	now := time.Date(2026, 11, 10, 0, 0, 0, 0, time.UTC)
	start := now.Add(-ReplayPeriod)
	flow := replayOffer(Rule{ID: "bucket", Meter: MeterCharge, Limit: "4", Window: Window{Kind: WindowFlow, Initial: "1", PerHour: "1", Every: "2d"}})
	rolling := replayOffer(Rule{ID: "rolling", Meter: MeterRequests, Limit: "2", Window: Window{Kind: WindowRolling, Duration: "1h"}})
	var h []ReplayRequest
	for i, minute := range []int{0, 1, 2, 60, 24 * 60, 48 * 60} {
		charge := money.MustParse("1")
		if i == 4 {
			charge = money.MustParse("5")
		}
		if i == 5 {
			charge = money.MustParse("4")
		}
		h = append(h, ReplayRequest{At: start.Add(time.Duration(minute) * time.Minute), Model: "a", Charge: charge})
	}
	got, err := ReplayPlans(context.Background(), []*Plan{flow, rolling}, h, now)
	if err != nil || len(got) != 2 {
		t.Fatal(err, got)
	}
	if !slices.Equal(got[0].Days[:3], []int{2, 2, 1}) || got[0].ShortByRule["bucket"] != 3 || got[1].ShortByRule["rolling"] != 1 || len(got[0].TokenEstimates) > 0 {
		t.Fatalf("flow and rolling %+v", got)
	}
}
