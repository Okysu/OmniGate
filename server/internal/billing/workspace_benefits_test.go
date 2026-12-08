package billing

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/identity"
	"omnigate/internal/platform/db"
	"omnigate/internal/subscription"
)

func TestLinkedWorkspaceBenefits(t *testing.T) {
	f := newFixture(t)
	first, second := f.user(identity.RoleUser), f.user(identity.RoleUser)
	group := uuid.New()
	now := time.Now().UTC()
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO user_groups(id,name,monthly_credit_nano) VALUES($1,'linked members',2000000000)`, group); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `UPDATE users SET group_id=$1 WHERE id IN ($2,$3)`, group, first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(f.ctx, `INSERT INTO workspace_links(workspace_id,person_id) VALUES($1,$1),($2,$1)`, first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	campaign := newCampaign(t, f, Campaign{RewardType: "balance", Amount: "1", Stock: 2, PerUserLimit: 1})
	if _, err := f.svc.ClaimCampaign(f.ctx, first, campaign.ID, uuid.New(), 0, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ClaimCampaign(f.ctx, second, campaign.ID, uuid.New(), 0, RequestMeta{}); err == nil || apperr.As(err).Code != "campaign_limit" {
		t.Fatalf("duplicate claim = %v", err)
	}
	if err := f.svc.RefreshGroupCredits(f.ctx, now); err != nil {
		t.Fatal(err)
	}
	var grants int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM group_monthly_grants WHERE group_id=$1`, group).Scan(&grants); err != nil || grants != 1 {
		t.Fatalf("monthly grants = %d, %v", grants, err)
	}
	plan := campaignPlan(t, f, 10, true)
	if err := db.InTx(f.ctx, f.pool, func(tx db.Tx) error {
		impact, err := subscription.ConfigureGroupPlan(f.ctx, tx, group, plan.ID, true, false, false, now)
		if err == nil && (impact.Members != 1 || impact.Created != 1) {
			t.Errorf("plan recipients = %+v", impact)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, actor := range []Actor{first, second} {
		if err := db.InTx(f.ctx, f.pool, func(tx db.Tx) error { return subscription.SyncMemberBenefits(f.ctx, tx, actor.ID, group, now) }); err != nil {
			t.Fatal(err)
		}
	}
	var plans int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM subscriptions WHERE benefit_group_id=$1 AND plan_id=$2`, group, plan.ID).Scan(&plans); err != nil || plans != 1 {
		t.Fatalf("group subscriptions = %d, %v", plans, err)
	}
}
