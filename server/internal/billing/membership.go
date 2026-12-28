package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
)

type MemberRate struct {
	Group   string `json:"group"`
	New     int    `json:"new"`
	Renew   int    `json:"renew"`
	Upgrade int    `json:"upgrade"`
}
type MemberLevel struct {
	Name      string       `json:"name"`
	Threshold int64        `json:"threshold"`
	Keep      int64        `json:"keep"`
	Wallet    int          `json:"wallet"`
	Draws     int          `json:"draws"`
	Rates     []MemberRate `json:"rates"`
}
type Membership struct {
	Version int           `json:"version"`
	Enabled bool          `json:"enabled"`
	Started time.Time     `json:"started"`
	Levels  []MemberLevel `json:"levels"`
}
type growthEvent struct {
	ID       uuid.UUID `json:"id"`
	At       time.Time `json:"at"`
	Source   string    `json:"source"`
	Value    string    `json:"amount"`
	Reversed bool      `json:"reversed"`
	amount   money.Amount
}
type memberState struct {
	Level      int           `json:"level"`
	Peak       int           `json:"peak"`
	Growth     string        `json:"growth"`
	Balance    string        `json:"balance"`
	MonthPaid  string        `json:"monthPaid"`
	Assessment string        `json:"assessment"`
	History    []growthEvent `json:"history"`
	Chances    int           `json:"chances"`
}

func defaultMembership() Membership {
	var c Membership
	for i, n := range []string{"Origin 初始", "Dawn 晨曦", "Orbit 轨迹", "Nova 新星", "Pulsar 脉冲", "Quasar 类星", "Cosmos 寰宇"} {
		c.Levels = append(c.Levels, MemberLevel{Name: n, Threshold: []int64{0, 10, 50, 100, 200, 500, 1000}[i], Keep: []int64{0, 0, 10, 30, 50, 99, 150}[i], Wallet: []int{100, 99, 98, 96, 94, 92, 90}[i], Rates: []MemberRate{}})
	}
	return c
}
func (c Membership) validate() error {
	bad := apperr.Validation("请检查等级名称、递增门槛、保级金额和折扣（1–100%），每级的套餐分组不可重复", nil)
	if len(c.Levels) < 2 || len(c.Levels) > 20 {
		return bad
	}
	for i, l := range c.Levels {
		if strings.TrimSpace(l.Name) == "" || len(l.Name) > 100 || l.Threshold < 0 || l.Threshold > 10000000 || l.Keep < 0 || l.Keep > l.Threshold || l.Wallet < 1 || l.Wallet > 100 || l.Draws < 0 || l.Draws > 100 || l.Keep == 0 && l.Draws > 0 {
			return bad
		}
		if i == 0 && (l.Threshold != 0 || l.Wallet != 100 || len(l.Rates) > 0) || i > 0 && (l.Threshold <= c.Levels[i-1].Threshold || l.Keep < c.Levels[i-1].Keep) {
			return bad
		}
		seen := map[string]bool{}
		for _, r := range l.Rates {
			if strings.TrimSpace(r.Group) == "" || seen[r.Group] || min(r.New, r.Renew, r.Upgrade) < 1 || max(r.New, r.Renew, r.Upgrade) > 100 {
				return bad
			}
			seen[r.Group] = true
		}
	}
	return nil
}
func membershipConfig(ctx context.Context, q db.Querier) (Membership, error) {
	var raw string
	var version int
	if err := q.QueryRow(ctx, "SELECT settings,version FROM membership_config WHERE id=1").Scan(&raw, &version); err != nil {
		return Membership{}, err
	}
	if version == 0 {
		return defaultMembership(), nil
	}
	var c Membership
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		return c, err
	}
	c.Version = version
	return c, c.validate()
}

var membershipZone = time.FixedZone("CST", 8*3600)

func memberMonth(t time.Time) int { t = t.In(membershipZone); return t.Year()*12 + int(t.Month()) - 1 }
func yuan(n int64) money.Amount   { return money.Amount(n * 1_000_000_000) }

// Replay the immutable receipts in Beijing time. No cron or per-master month-end writes.
// Reversals remove their source from the entire projection, including its carry.
func (c Membership) project(events []growthEvent, now time.Time) memberState {
	m := memberState{History: events}
	var total, bank, paid, opening money.Amount
	add := func(a, b money.Amount) money.Amount {
		n, err := a.Add(b)
		if err != nil {
			return math.MaxInt64
		}
		return n
	}
	month := memberMonth(c.Started)
	protect := month + 1
	current := memberMonth(now)
	keep := func(i int) money.Amount { return yuan(c.Levels[i].Keep) }
	advance := func(to int) {
		for ; month < to; month++ {
			if month > protect && keep(m.Level) > 0 {
				if bank < keep(m.Level) {
					m.Level--
				}
				if bank >= keep(m.Level) {
					bank -= keep(m.Level)
				}
				bank = min(bank, 4*keep(m.Level))
			}
			opening, paid = bank, 0
		}
	}
	for _, e := range events {
		if e.At.After(now) || e.Reversed || e.amount <= 0 {
			continue
		}
		historical := e.At.Before(c.Started)
		if !historical {
			advance(memberMonth(e.At))
		}
		total = add(total, e.amount)
		for m.Peak+1 < len(c.Levels) && total >= yuan(c.Levels[m.Peak+1].Threshold) {
			m.Peak++
			m.Level = m.Peak
			protect = month + 1
		}
		if historical {
			continue
		}
		paid = add(paid, e.amount)
		for m.Level < m.Peak && paid >= keep(m.Level+1) {
			m.Level++
		}
		// Reapply this month's entire sum after an upgrade raises the cap.
		bank = min(add(opening, paid), 4*keep(m.Level))
	}
	advance(current)
	m.Growth = total.String()
	m.Balance = bank.String()
	m.MonthPaid = paid.String()
	if keep(m.Level) > 0 {
		at := max(protect+1, current)
		m.Assessment = fmt.Sprintf("%04d-%02d", at/12, at%12+1)
		if paid >= keep(m.Level) {
			m.Chances = c.Levels[m.Level].Draws
		}
	}
	return m
}

const growthSources = `SELECT e.id,e.user_id,e.source,e.amount_nano,e.created_at,e.reversal_of FROM membership_entries e
 UNION ALL SELECT r.id,r.user_id,'兑换码',b.amount_nano,r.created_at,NULL FROM redemptions r JOIN membership_batches b ON b.batch_id=r.batch_id`

func memberEvents(ctx context.Context, q db.Querier, user uuid.UUID) ([]growthEvent, error) {
	rows, err := q.Query(ctx, `SELECT $1::uuid,id,source,amount_nano,created_at,reversal_of FROM (`+growthSources+`) g WHERE user_id IN `+identity.WorkspaceIDs("$1")+` ORDER BY created_at,id`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byUser, err := scanGrowth(rows)
	if err != nil {
		return nil, err
	}
	if byUser[user] == nil {
		return []growthEvent{}, nil
	}
	return byUser[user], nil
}
func scanGrowth(rows db.Rows) (map[uuid.UUID][]growthEvent, error) {
	byUser := map[uuid.UUID][]growthEvent{}
	reversed := map[uuid.UUID]bool{}
	for rows.Next() {
		var e growthEvent
		var n int64
		var owner uuid.UUID
		var ref uuid.NullUUID
		if err := rows.Scan(&owner, &e.ID, &e.Source, &n, &e.At, &ref); err != nil {
			return nil, err
		}
		e.amount = money.Amount(n)
		e.Value = e.amount.String()
		if ref.Valid {
			reversed[ref.UUID] = true
		}
		byUser[owner] = append(byUser[owner], e)
	}
	for _, events := range byUser {
		for i, e := range events {
			events[i].Reversed = reversed[e.ID]
		}
	}
	return byUser, rows.Err()
}
func memberProfile(ctx context.Context, q db.Querier, user uuid.UUID, c Membership, at time.Time) (memberState, error) {
	events, err := memberEvents(ctx, q, user)
	if err != nil {
		return memberState{}, err
	}
	m := c.project(events, at)
	slices.Reverse(m.History)
	return m, nil
}

// A discounted user group opts out of price reductions, but membership
// eligibility and quota still follow the person's current (not peak) level.
type memberBenefits struct {
	level    *int
	discount MemberLevel
}

func memberTier(ctx context.Context, q db.Querier, user uuid.UUID, at time.Time, needLevel bool) (memberBenefits, error) {
	out := memberBenefits{discount: MemberLevel{Wallet: 100}}
	c, err := membershipConfig(ctx, q)
	if err != nil || !c.Enabled {
		return out, err
	}
	var discounted bool
	if err = q.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM users u JOIN user_groups g ON g.id=u.group_id WHERE u.id=$1 AND g.price_multiplier_nano<1000000000)", user).Scan(&discounted); err != nil || (discounted && !needLevel) {
		return out, err
	}
	m, err := memberProfile(ctx, q, user, c, at)
	if err != nil {
		return out, err
	}
	level := m.Level
	out.level = &level
	if !discounted {
		out.discount = c.Levels[level]
	}
	return out, nil
}
func (s *Service) MemberWallet(ctx context.Context, user uuid.UUID, at time.Time) (int, error) {
	l, err := memberTier(ctx, s.pool, user, at, false)
	return l.discount.Wallet, err
}
func (l MemberLevel) price(group, action string, base money.Amount) money.Amount {
	for _, r := range l.Rates {
		if r.Group == group {
			n := r.New
			switch action {
			case "renew":
				n = r.Renew
			case "upgrade":
				n = r.Upgrade
			}
			if n >= 100 || n <= 0 {
				return base
			}
			p, err := base.MulDiv(int64(n), 100)
			if err != nil {
				return base
			}
			const cent money.Amount = 10000000
			return min(base, max(cent, (p+cent/2)/cent*cent))
		}
	}
	return base
}
