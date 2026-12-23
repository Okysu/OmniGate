package subscription

import (
	"testing"
	"time"

	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/protocol"
)

func flowRule() Rule {
	return Rule{ID: "flow", Meter: MeterCharge, Limit: "100", Window: Window{Kind: WindowFlow, Initial: "100", PerHour: "0.31", Every: "30d"}, ModelWeights: map[string]string{"sol": "0.85"}}
}

func TestFlowState(t *testing.T) {
	r := flowRule()
	r.Window.Initial = "15"
	c, err := compileRule(r, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(0, 0).UTC()
	for _, tc := range []struct {
		elapsed time.Duration
		want    string
	}{{0, "15"}, {30 * time.Minute, "15.155"}, {20 * day, "100"}, {30 * day, "100"}} {
		st := c.state(start, start.Add(tc.elapsed), nil)
		if got := c.limit.Sub(st.used).String(); got != tc.want {
			t.Errorf("%v remaining %s want %s", tc.elapsed, got, tc.want)
		}
	}
	if cardMatches("weekly", c) || cardMatches("both", c) {
		t.Fatal("flow accepts reset cards")
	}
	for _, bad := range []Window{{Kind: WindowFlow, Initial: "101", PerHour: "1", Every: "30d"}, {Kind: WindowFlow, Initial: "0", PerHour: "0", Every: "30d"}, {Kind: WindowFlow, Initial: "0", PerHour: "1", Every: "0d"}} {
		r.Window = bad
		if _, err := compileRule(r, nil, ""); err == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

func TestFlowSettlementAndRenewal(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	p := f.plan(PlanInput{Rules: []Rule{flowRule()}})
	v, _ := f.grant(u.ID, p.ID, 1)
	start := f.now
	check := func(want string) {
		t.Helper()
		if got := f.mine(u.ID)[0].Rules[0].Remaining; got != want {
			t.Fatalf("got %s want %s", got, want)
		}
	}
	check("100")
	for range 2 {
		if err := f.svc.Record(f.ctx, v.ID, "flow-req", "sol", protocol.Usage{}, money.MustParse("10"), start); err != nil {
			t.Fatal(err)
		}
	}
	check("91.5")
	f.now = start.Add(time.Hour)
	check("91.81")
	if _, renewed := f.grant(u.ID, p.ID, 1); !renewed {
		t.Fatal("expected renewal")
	}
	check("91.81")
	f.record(v.ID, "astra", protocol.Usage{}, "90", f.now)
	f.record(v.ID, "astra", protocol.Usage{}, "2.12", start.Add(time.Minute))
	check("0")
	if d := f.decide(u.ID, "astra", f.now); d.Blocked == nil || d.Blocked.RetryAfter != time.Hour+time.Second {
		t.Fatalf("debt retry %+v", d.Blocked)
	}
	f.now = f.now.Add(2 * time.Hour)
	check("0.31")
	f.now = start.Add(30*day - time.Minute)
	f.record(v.ID, "astra", protocol.Usage{}, "100", f.now)
	check("0")
	f.now = start.Add(30 * day)
	check("100")
	f.record(v.ID, "astra", protocol.Usage{}, "2", f.now)
	f.record(v.ID, "astra", protocol.Usage{}, "1", f.now.Add(-time.Second))
	check("98")
	f.now = start.Add(60*day - time.Hour)
	f.record(v.ID, "astra", protocol.Usage{}, "50", f.now)
	f.now = start.Add(61 * day)
	check("50.309999999")
	if f.mine(u.ID)[0].Rules[0].ResetsAt != nil {
		t.Fatal("expired flow advertises a refill")
	}
}
