package gateway

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/channel"
	"omnigate/internal/keys"
	"omnigate/internal/money"
	"omnigate/internal/platform/secretbox"
	"omnigate/internal/pricing"
	"omnigate/internal/protocol"
	"omnigate/internal/requestlog"
)

func TestMemberWalletPrice(t *testing.T) {
	const one = pricing.One
	for _, tc := range []struct {
		slot  string
		group pricing.Multiplier
		want  string
	}{
		{"0.75", one, "0.75"},
		{"0.95", one, "0.9"},
		{"1.5", one, "1.35"},
		{"1.5", one / 2, "0.75"},
		{"0.95", 0, "0"},
		{"0.95", 2 * one, "1.8"},
	} {
		p, err := pricing.Prepare(pricing.CreateInput{Kind: pricing.KindSell, Model: "test", InputPerM: "0", OutputPerM: "0", CacheReadPerM: "0", CacheWritePerM: "0", PerRequest: "1", Schedule: []pricing.ScheduleSlot{{Start: "00:00", End: "24:00", Multiplier: tc.slot}}})
		if err != nil {
			t.Fatal(err)
		}
		at := time.Now()
		before := p.ScheduleMultiplier(at)
		priced, group := memberPrice(p, at, tc.group, 9*one/10)
		got, err := priced.Compute(protocol.Usage{}, at, group)
		if err != nil || got != money.MustParse(tc.want) || p.ScheduleMultiplier(at) != before {
			t.Errorf("slot %s group %v: got %v (%v), want %s; original slot %v", tc.slot, tc.group, got, err, tc.want, p.ScheduleMultiplier(at))
		}
	}
}

type memberBillingStub struct {
	Billing
	calls int
}

func (b *memberBillingStub) MemberWallet(context.Context, uuid.UUID, time.Time) (int, error) {
	b.calls++
	return 90, nil
}

func TestMemberWalletFallbackAndEdgeTicket(t *testing.T) {
	box, err := secretbox.New("test", []secretbox.Key{{ID: "test", Raw: make([]byte, 32)}})
	if err != nil {
		t.Fatal(err)
	}
	billing := &memberBillingStub{}
	g := &Gateway{billing: billing, opts: Options{EdgeBox: box}}
	id := uuid.New()
	st := &reqState{subscription: &id, hosting: &channel.Hosting{}, auth: &keys.Auth{UserID: id}, entry: &requestlog.Entry{RequestID: "test"}, edge: &edgeSession{node: EdgeNode{ID: "edge"}}}
	const rate = 9 * pricing.One / 10
	for _, tc := range []struct {
		hosted bool
		want   pricing.Multiplier
	}{{false, rate}, {true, 0}, {false, rate}} {
		got, err := g.admissionRate(context.Background(), st, tc.hosted)
		if err != nil || got != tc.want {
			t.Fatalf("rate %v (%v), want %v", got, err, tc.want)
		}
	}
	if billing.calls != 1 {
		t.Fatalf("member lookup count %d", billing.calls)
	}
	for _, tc := range []struct {
		sub    *uuid.UUID
		hosted *channel.Hosting
		want   pricing.Multiplier
	}{{&id, nil, 0}, {nil, &channel.Hosting{}, 0}, {nil, nil, rate}} {
		st.subscription, st.hosting = tc.sub, tc.hosted
		sealed, err := g.makeTicket(st)
		if err != nil {
			t.Fatal(err)
		}
		data, err := box.Open(sealed, "edge")
		if err != nil {
			t.Fatal(err)
		}
		var ticket edgeTicket
		if err := json.Unmarshal(data, &ticket); err != nil || ticket.Member != tc.want {
			t.Fatalf("ticket rate %v (%v), want %v", ticket.Member, err, tc.want)
		}
	}
}
