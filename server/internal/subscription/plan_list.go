package subscription

import (
	"context"
	"strconv"
	"strings"
)

// scope selects by the existing activity-only flag. Free public plans and
// temporarily sold-out plans stay in the regular catalog.
type planFilter struct {
	status, scope, search, group string
	ungrouped                    bool
}

func (f planFilter) where(args []any) (string, []any) {
	var conditions []string
	bind := func(value string) string {
		args = append(args, value)
		return "$" + strconv.Itoa(len(args))
	}
	switch f.scope {
	case "regular":
		conditions = append(conditions, "p.hidden = false")
	case "activity":
		conditions = append(conditions, "p.hidden = true")
	}
	if f.status != "" {
		conditions = append(conditions, "p.status = "+bind(f.status))
	}
	if f.group != "" || f.ungrouped {
		conditions = append(conditions, "p.plan_group = "+bind(f.group))
	}
	if f.search != "" {
		escaped := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(f.search))
		like := " LIKE " + bind("%"+escaped+"%") + " ESCAPE '!'"
		conditions = append(conditions, "(lower(p.name)"+like+" OR lower(p.plan_group)"+like+" OR lower(p.description)"+like+")")
	}
	if len(conditions) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(conditions, " AND "), args
}

type planGroupCount struct {
	Group  string `json:"group"`
	Hidden bool   `json:"hidden"`
	Count  int    `json:"count"`
}

type planSummary struct {
	Groups     []planGroupCount `json:"groups"`
	Membership planMemberConfig `json:"membership"`
}

// The admin table needs all group names and totals, independent of pagination.
func (s *Service) planSummary(ctx context.Context) (*planSummary, error) {
	c, err := planMembership(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	out := &planSummary{Groups: []planGroupCount{}, Membership: c}
	rows, err := s.pool.Query(ctx, "SELECT plan_group,hidden,count(*) FROM plans GROUP BY plan_group,hidden ORDER BY plan_group,hidden")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var group planGroupCount
		if err := rows.Scan(&group.Group, &group.Hidden, &group.Count); err != nil {
			return nil, err
		}
		out.Groups = append(out.Groups, group)
	}
	return out, rows.Err()
}
