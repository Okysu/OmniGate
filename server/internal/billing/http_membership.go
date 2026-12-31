package billing

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

type memberImport struct {
	Config  Membership           `json:"config"`
	Batches map[uuid.UUID]string `json:"batches"`
	Manual  []uuid.UUID          `json:"manual"`
}
type memberRow struct {
	ID    uuid.UUID   `json:"id"`
	Name  string      `json:"name"`
	State memberState `json:"state"`
}

func memberReply(w http.ResponseWriter, r *http.Request, v any, err error) {
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, v)
}
func (h *Handler) membership(w http.ResponseWriter, r *http.Request) {
	s := h.svc
	ctx := r.Context()
	c, err := membershipConfig(ctx, s.pool)
	if err != nil || !c.Enabled {
		memberReply(w, r, map[string]any{"enabled": false}, err)
		return
	}
	id := actor(r).ID
	now := s.now()
	state, err := memberProfile(ctx, s.pool, id, c, now)
	if err == nil && state.Chances > 0 {
		var count int
		err = s.pool.QueryRow(ctx, "SELECT count(*) FROM membership_draws WHERE month_key=$2 AND user_id IN "+identity.WorkspaceIDs("$1"), id, memberMonth(now)).Scan(&count)
		if count > 0 {
			state.Chances = 0
		}
	}
	memberReply(w, r, map[string]any{"enabled": true, "levels": c.Levels, "state": state}, err)
}
func (h *Handler) memberDraw(w http.ResponseWriter, r *http.Request) {
	s := h.svc
	ctx := r.Context()
	a := actor(r)
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var person uuid.UUID
		if e := tx.QueryRow(ctx, "SELECT person_id FROM workspace_directory WHERE id=$1", a.ID).Scan(&person); e != nil {
			return e
		}
		var locked uuid.UUID
		if e := tx.QueryRow(ctx, "SELECT id FROM users WHERE id=$1 FOR UPDATE", person).Scan(&locked); e != nil {
			return e
		}
		c, e := membershipConfig(ctx, tx)
		if e != nil {
			return e
		}
		if !c.Enabled {
			return apperr.Forbidden()
		}
		now := s.now()
		state, e := memberProfile(ctx, tx, a.ID, c, now)
		if e != nil {
			return e
		}
		if state.Chances <= 0 {
			return apperr.Validation("当月未达到赠抽条件", nil)
		}
		tag, e := tx.Exec(ctx, `INSERT INTO membership_draws(user_id,month_key,chances)
 SELECT $1::uuid,$2::integer,$3::integer WHERE NOT EXISTS(SELECT 1 FROM membership_draws WHERE month_key=$2 AND user_id IN `+identity.WorkspaceIDs("$1")+`) ON CONFLICT DO NOTHING`, a.ID, memberMonth(now), state.Chances)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return apperr.VersionConflict()
		}
		return s.audit(ctx, tx, a, meta(r), "membership.draw", "user", a.ID.String(), map[string]any{"count": state.Chances})
	})
	memberReply(w, r, map[string]bool{"ok": err == nil}, err)
}
func listMembers(ctx context.Context, q db.Querier, c Membership, now time.Time) ([]memberRow, error) {
	rows, err := q.Query(ctx, "SELECT id,name FROM workspace_directory WHERE id=person_id ORDER BY id")
	if err != nil {
		return nil, err
	}
	var members []memberRow
	for rows.Next() {
		var v memberRow
		if err = rows.Scan(&v.ID, &v.Name); err != nil {
			rows.Close()
			return nil, err
		}
		members = append(members, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if c.Started.IsZero() {
		c.Started = now
	}
	rows, err = q.Query(ctx, `SELECT w.person_id,g.id,g.source,g.amount_nano,g.created_at,g.reversal_of
 FROM (`+growthSources+`) g JOIN workspace_directory w ON w.id=g.user_id ORDER BY g.created_at,g.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events, err := scanGrowth(rows)
	if err != nil {
		return nil, err
	}
	for i := range members {
		items := events[members[i].ID]
		if items == nil {
			items = []growthEvent{}
		}
		members[i].State = c.project(items, now)
		slices.Reverse(items)
	}
	return members, nil
}

type origin struct {
	CreatedAt time.Time `json:"createdAt"`
	ID        uuid.UUID `json:"id"`
	Label     string    `json:"label"`
	Amount    string    `json:"amount"`
	Count     int       `json:"count"`
	Kind      string    `json:"kind"`
	Included  bool      `json:"included"`
}

func (h *Handler) adminMembers(w http.ResponseWriter, r *http.Request) {
	s := h.svc
	ctx := r.Context()
	c, err := membershipConfig(ctx, s.pool)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.pool.Query(ctx, `SELECT b.id,COALESCE((SELECT name FROM plans WHERE id=b.plan_id)||' · ','')||COALESCE(b.note,''),COALESCE(b.amount_nano,mb.amount_nano,0),(SELECT COUNT(*) FROM redemptions r WHERE r.batch_id=b.id),b.kind,mb.batch_id IS NOT NULL,b.created_at FROM redeem_batches b LEFT JOIN membership_batches mb ON mb.batch_id=b.id
 UNION ALL SELECT l.id,wd.name||' · '||COALESCE(l.note,''),l.amount_nano,1,'manual',m.id IS NOT NULL,l.created_at FROM ledger_entries l JOIN wallets w ON l.wallet_id=w.id JOIN workspace_directory wd ON wd.id=w.user_id LEFT JOIN membership_entries m ON m.id=l.id WHERE l.kind='adjust' AND l.ref_type='admin' AND l.amount_nano>0 ORDER BY 7 DESC,1 DESC`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sources := []origin{}
	for rows.Next() {
		var v origin
		var n int64
		if err = rows.Scan(&v.ID, &v.Label, &n, &v.Count, &v.Kind, &v.Included, &v.CreatedAt); err != nil {
			rows.Close()
			httpx.WriteError(w, r, err)
			return
		}
		v.Amount = money.Amount(n).String()
		sources = append(sources, v)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	members, err := listMembers(ctx, s.pool, c, s.now())
	memberReply(w, r, map[string]any{"config": c, "sources": sources, "members": members}, err)
}

// settled marks a recharge recorded after the fact: it counts towards activity
// progress, but does not send out rewards for tiers it already reached.
func addManual(ctx context.Context, q db.Querier, id uuid.UUID, settled *time.Time) error {
	tag, e := q.Exec(ctx, `INSERT INTO membership_entries(id,user_id,source,amount_nano,created_at,settled_at)
 SELECT l.id,w.user_id,'人工充值',l.amount_nano,l.created_at,$2::timestamptz FROM ledger_entries l JOIN wallets w ON w.id=l.wallet_id WHERE l.id=$1 AND l.ref_type='admin' AND l.kind='adjust' AND l.amount_nano>0 ON CONFLICT DO NOTHING`, id, settled)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return apperr.Validation("请选择未入账的正向人工充值", nil)
	}
	return nil
}
func addMemberBatch(ctx context.Context, q db.Querier, id uuid.UUID, paid string) error {
	var kind string
	var n int64
	if e := q.QueryRow(ctx, "SELECT kind,COALESCE(amount_nano,0) FROM redeem_batches WHERE id=$1", id).Scan(&kind, &n); e != nil {
		return e
	}
	if kind == BatchKindPlan {
		p, e := money.Parse(paid)
		if e != nil || p <= 0 {
			return apperr.Validation("套餐码需填写每次兑换的实收金额", nil)
		}
		n = int64(p)
	}
	tag, e := q.Exec(ctx, "INSERT INTO membership_batches(batch_id,amount_nano) VALUES($1,$2) ON CONFLICT DO NOTHING", id, n)
	if e != nil {
		return e
	}
	if tag.RowsAffected() != 1 {
		return apperr.VersionConflict()
	}
	return nil
}
func (h *Handler) saveMembers(w http.ResponseWriter, r *http.Request) {
	var in memberImport
	if e := httpx.DecodeJSON(r, &in); e != nil {
		httpx.WriteError(w, r, e)
		return
	}
	s := h.svc
	ctx := r.Context()
	preview := r.Method == "POST"
	rollback := errors.New("preview")
	var result []memberRow
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		old, e := membershipConfig(ctx, tx)
		if e != nil {
			return e
		}
		c := in.Config
		if c.Version != old.Version {
			return apperr.VersionConflict()
		}
		if e = c.validate(); e != nil {
			return e
		}
		now := s.now()
		c.Started = old.Started
		if c.Started.IsZero() && c.Enabled {
			c.Started = now
		}
		if !old.Started.IsZero() {
			if len(c.Levels) != len(old.Levels) {
				return apperr.Validation("已启用的等级数量不可修改", nil)
			}
			for i, l := range c.Levels {
				if l.Threshold != old.Levels[i].Threshold || l.Keep != old.Levels[i].Keep {
					return apperr.Validation("启用后冻结成长和保级门槛，避免重算历史月份", nil)
				}
			}
		}
		c.Version++
		raw, e := json.Marshal(c)
		if e != nil {
			return e
		}
		tag, e := tx.Exec(ctx, "UPDATE membership_config SET settings=$1,version=version+1 WHERE id=1 AND version=$2", string(raw), old.Version)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return apperr.VersionConflict()
		}
		for id, paid := range in.Batches {
			if e = addMemberBatch(ctx, tx, id, paid); e != nil {
				return e
			}
		}
		for _, id := range in.Manual {
			if e = addManual(ctx, tx, id, &now); e != nil {
				return e
			}
		}
		if preview {
			result, e = listMembers(ctx, tx, c, now)
			if e != nil {
				return e
			}
			return rollback
		}
		return s.audit(ctx, tx, actor(r), meta(r), "membership.save", "membership", "1", map[string]any{"before": old, "after": c, "batches": in.Batches, "manual": in.Manual})
	})
	if errors.Is(err, rollback) {
		err = nil
	}
	memberReply(w, r, map[string]any{"members": result}, err)
}
func (h *Handler) reverseMember(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   uuid.UUID `json:"id"`
		Note string    `json:"note"`
	}
	if e := httpx.DecodeJSON(r, &in); e != nil {
		httpx.WriteError(w, r, e)
		return
	}
	if strings.TrimSpace(in.Note) == "" || len(in.Note) > 600 {
		httpx.WriteError(w, r, apperr.Validation("请填写退款原因", nil))
		return
	}
	s := h.svc
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		tag, e := tx.Exec(ctx, `INSERT INTO membership_entries(id,user_id,source,amount_nano,created_at,reversal_of)
 SELECT $1,user_id,$2,-amount_nano,$3,id FROM (`+growthSources+`) g WHERE id=$4 AND amount_nano>0 ON CONFLICT DO NOTHING`, uuid.New(), "冲正 "+in.ID.String(), s.now(), in.ID)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return apperr.VersionConflict()
		}
		return s.audit(ctx, tx, actor(r), meta(r), "membership.reverse", "growth", in.ID.String(), map[string]any{"note": in.Note})
	})
	memberReply(w, r, map[string]bool{"ok": err == nil}, err)
}
