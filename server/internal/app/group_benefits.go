package app

import (
	"context"
	"time"
)

func (a *App) runGroupBenefits(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		now := time.Now().UTC()
		if err := a.r7.groups.ExpireMemberships(ctx, now); err != nil && ctx.Err() == nil {
			a.log.Error("expire group memberships", "err", err)
		}
		if err := a.subs.RefreshGroupCycles(ctx, now); err != nil && ctx.Err() == nil {
			a.log.Error("renew group benefits", "err", err)
		}
		if err := a.billing.RefreshGroupCredits(ctx, now); err != nil && ctx.Err() == nil {
			a.log.Error("grant group monthly wallet credits", "err", err)
		}
		if err := a.billing.RefreshActivities(ctx); err != nil && ctx.Err() == nil {
			a.log.Error("refresh benefit activities", "err", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
