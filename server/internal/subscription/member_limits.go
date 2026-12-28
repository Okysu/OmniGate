package subscription

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"omnigate/internal/platform/db"
)

// Only read configured level names. This keeps checkout settings independent
// of member histories and the billing package's calculation of a user's tier.
type planMemberConfig struct {
	Enabled bool `json:"enabled"`
	Levels  []struct {
		Name string `json:"name"`
	} `json:"levels"`
}

func planMembership(ctx context.Context, q db.Querier) (planMemberConfig, error) {
	var c planMemberConfig
	var raw string
	if err := q.QueryRow(ctx, "SELECT settings FROM membership_config WHERE id=1").Scan(&raw); err != nil {
		return c, err
	}
	err := json.Unmarshal([]byte(raw), &c)
	return c, err
}

func validateLevelRules(in PlanInput, n int) error {
	req := in.PurchaseRequirement
	if in.Hidden {
		return invalid(map[string]any{"memberLevels": "活动套餐不参与钱包购买，请移除星轨购买设置"})
	}
	allowed := make(map[int]bool)
	for _, l := range req.MemberLevels {
		if l < 0 || l >= n || allowed[l] {
			return invalid(map[string]any{"memberLevels": "请选择已配置且不重复的星轨等级"})
		}
		allowed[l] = true
	}
	if len(req.LevelLimits) == 0 {
		return nil
	}
	if !in.Stackable {
		return invalid(map[string]any{"levelLimits": "分级额度仅支持可叠加套餐"})
	}
	rules := make(map[string]Rule, len(in.Rules))
	for _, rule := range in.Rules {
		rules[rule.ID] = rule
	}
	type key struct {
		level int
		rule  string
	}
	seen := map[key]bool{}
	for _, replacement := range req.LevelLimits {
		l, id := replacement.Level, replacement.RuleID
		k := key{l, id}
		r, ok := rules[id]
		if l < 0 || l >= n || len(allowed) > 0 && !allowed[l] || !ok || seen[k] {
			return invalid(map[string]any{"levelLimits": "每条规则只能为可购买的等级各设置一次额度，请检查等级和规则 ID"})
		}
		seen[k] = true
		r.Limit = replacement.Limit
		if _, err := compileRule(r, nil, ""); err != nil {
			return invalid(map[string]any{"levelLimits": fmt.Sprintf("Lv.%d 的「%s」额度与规则不符，请检查数值、单位和初始额度", l, r.DisplayName())})
		}
	}
	return nil
}

// AtLevel personalizes a fresh copy for a quote or a purchase. A missing
// override inherits the base limit. Grants outside the store use base rules.
func (p *Plan) AtLevel(level *int) (*Plan, bool) {
	if level == nil || !p.Stackable || len(p.PurchaseRequirement.LevelLimits) == 0 {
		return p, false
	}
	var copyPlan *Plan
	for _, v := range p.PurchaseRequirement.LevelLimits {
		if v.Level != *level {
			continue
		}
		if copyPlan == nil {
			next := *p
			next.Rules = slices.Clone(p.Rules)
			copyPlan = &next
		}
		for i := range copyPlan.Rules {
			if copyPlan.Rules[i].ID == v.RuleID {
				copyPlan.Rules[i].Limit = v.Limit
			}
		}
	}
	if copyPlan != nil {
		return copyPlan, true
	}
	return p, false
}
