package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/limits"
	"omnigate/internal/pricing"
	"omnigate/internal/protocol"
	"omnigate/internal/subscription"
)

const receiptPath = "/internal/edge/v1/settle"

// Only the master determines the payer, beneficiary, quota and price time.
// The worker retains an opaque authorization and usage, never a prompt or key.
type edgeTicket struct {
	Settlement Settlement
	At         time.Time
	Model      string
	Multiplier pricing.Multiplier
	Member     pricing.Multiplier
}
type receipt struct {
	Ticket string
	Usage  protocol.Usage
}

func (out edgeResult) billable() bool {
	return out.Error == nil && out.TTFT != nil && ((out.Status >= 200 && out.Status < 300 && out.ErrorClass == nil) || (out.Status == 499 && !out.Usage.IsZero() && (out.ErrorClass == nil || *out.ErrorClass == protocol.ErrClientClosed)))
}

func (g *Gateway) makeTicket(st *reqState) (string, error) {
	if g.opts.EdgeBox == nil || st.auth == nil {
		return "", errors.New("missing settlement authorization")
	}
	t := edgeTicket{At: st.start, Model: st.info.Model, Multiplier: st.groupMultiplier(), Member: st.walletRate()}
	s := &t.Settlement
	s.RequestID = st.entry.RequestID
	s.UserID = st.auth.UserID
	s.Wallet = st.reserved || st.subscription == nil
	if st.subscription != nil {
		s.Quota = &subscription.RecordInput{SubscriptionID: *st.subscription, RequestID: s.RequestID, Model: t.Model, At: t.At, Billing: st.billingCtx(t.Model)}
	}
	if h := st.hosting; h != nil && h.ShareBPS > 0 {
		s.Hosting = &hostingCredit{ChannelID: *st.entry.ChannelID, UserID: h.UserID, ShareBPS: h.ShareBPS, Quota: s.Quota != nil}
	}
	if g.opts.Usage != nil && st.group != nil {
		s.Increments = limits.Increments(limits.Usage{UserID: s.UserID, Key: st.auth.Key, Group: st.group, At: t.At, Counted: st.counted, Charge: 1})
	}
	b, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	return g.opts.EdgeBox.Seal(b, st.edge.node.ID)
}

func (g *Gateway) receiveReceipt(w http.ResponseWriter, r *http.Request, n EdgeNode) {
	if r.Method == "HEAD" {
		w.WriteHeader(204)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var rec receipt
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&rec) != nil || g.opts.EdgeBox == nil {
		w.WriteHeader(400)
		return
	}
	b, err := g.opts.EdgeBox.Open(rec.Ticket, n.ID)
	var t edgeTicket
	if err != nil || json.Unmarshal(b, &t) != nil || t.Settlement.UserID == uuid.Nil || t.Settlement.RequestID == "" {
		w.WriteHeader(403)
		return
	}
	u := rec.Usage
	for _, v := range []int64{u.Input, u.Output, u.CacheRead, u.CacheWrite, u.Reasoning, u.ImageInput, u.Images, u.AudioInput, u.AudioOutput, u.AudioSeconds, u.Characters} {
		if v < 0 || v > 1<<40 {
			w.WriteHeader(400)
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if err := g.recoverReceipt(ctx, &t, u); err != nil {
		g.log.Error("edge settlement retry failed", "request_id", t.Settlement.RequestID, "node", n.ID, "err", err)
		w.WriteHeader(503)
		return
	}
	g.log.Info("edge settlement reconciled", "request_id", t.Settlement.RequestID, "node", n.ID)
	w.WriteHeader(204)
}
func (g *Gateway) recoverReceipt(ctx context.Context, t *edgeTicket, u protocol.Usage) error {
	s := &t.Settlement
	p, err := g.prices.Lookup(ctx, pricing.KindSell, t.Model, nil, t.At)
	if err != nil {
		return err
	}
	if p != nil {
		member := t.Member
		if s.Quota != nil || s.Hosting != nil {
			member = 0
		}
		p, mult := memberPrice(p, t.At, t.Multiplier, member)
		charge, err := p.Compute(u, t.At, mult)
		if err != nil {
			return err
		}
		if s.Quota != nil {
			s.Quota.Charge = charge
		} else {
			s.Charge = charge
		}
		if s.Hosting != nil {
			base, err := p.ListAmount(u)
			s.Hosting.Base = &base
			if err != nil {
				return err
			}
		}
	}
	if s.Hosting != nil && (s.Hosting.Base == nil || *s.Hosting.Base == 0) {
		s.Hosting = nil
	}
	if s.Quota != nil {
		s.Quota.Usage = u
	}
	incs := s.Increments
	s.Increments = nil
	for _, inc := range incs {
		inc.Charge = s.Charge
		if inc.Requests > 0 || inc.Charge > 0 {
			s.Increments = append(s.Increments, inc)
		}
	}
	return g.applySettlement(ctx, s, nil)
}
