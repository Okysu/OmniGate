package usergroup

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/subscription"
)

type enrollment struct {
	Enabled   bool        `json:"enabled"`
	Reviewer  *uuid.UUID  `json:"reviewerId"`
	Reviewers []uuid.UUID `json:"reviewerIds"`
	Fields    []Field     `json:"fields"`
	Version   int         `json:"version"`
}

func readEnrollment(ctx context.Context, q db.Querier, g uuid.UUID) (enrollment, error) {
	out := enrollment{Fields: []Field{}}
	err := q.QueryRow(ctx, `SELECT enabled,reviewer_id,fields,version FROM group_enrollment WHERE group_id=$1`, g).Scan(&out.Enabled, &out.Reviewer, &out.Fields, &out.Version)
	if db.IsNoRows(err) {
		err = nil
	}
	return out, err
}

type groupEndpoint func(*http.Request, uuid.UUID) (any, error)

func endpoint(fn groupEndpoint) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "用户组")
		if !ok {
			return
		}
		out, err := fn(r, id)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		httpx.WriteJSON(w, 200, out)
	}
}
func (h *Handler) enrollmentAdmin(r chi.Router) {
	admin := r.With(auth.Require(authz.UsersWrite), auth.Require(authz.BillingManage))
	admin.Get("/groups/{id}/welfare", endpoint(h.groupSettings))
	admin.Put("/groups/{id}/enrollment", endpoint(h.saveForm))
	admin.Post("/groups/{id}/group-plan", endpoint(h.configurePlan))
	admin.Put("/groups/{id}/monthly-credit", endpoint(h.configureCredit))
}
func (h *Handler) PublicEnrollmentRoutes(r chi.Router) {
	r.Get("/public/groups/{id}/join", endpoint(h.joinBenefits))
}

type joinBenefitPlan struct {
	Name     string              `json:"name"`
	Duration string              `json:"duration"`
	Models   []string            `json:"models"`
	Rules    []subscription.Rule `json:"rules"`
}

func (h *Handler) joinBenefits(r *http.Request, g uuid.UUID) (any, error) {
	ctx := r.Context()
	var name string
	var credit int64
	err := h.svc.pool.QueryRow(ctx, `SELECT g.name,g.monthly_credit_nano
		FROM user_groups g JOIN group_enrollment e ON e.group_id=g.id
		WHERE g.id=$1 AND e.enabled`, g).Scan(&name, &credit)
	if db.IsNoRows(err) {
		return nil, apperr.NotFound("入组申请")
	}
	if err != nil {
		return nil, err
	}
	rows, err := h.svc.pool.Query(ctx, `SELECT p.name,p.duration,p.models,p.rules FROM group_plans gp
		JOIN plans p ON p.id=gp.plan_id JOIN group_enrollment e ON e.group_id=gp.group_id
		WHERE gp.group_id=$1 AND e.enabled AND p.status='active' ORDER BY p.name,p.id`, g)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := []joinBenefitPlan{}
	for rows.Next() {
		var plan joinBenefitPlan
		if err := rows.Scan(&plan.Name, &plan.Duration, &plan.Models, &plan.Rules); err != nil {
			return nil, err
		}
		for i := range plan.Rules {
			plan.Rules[i].PluginVersionID = nil
		}
		plans = append(plans, plan)
	}
	return map[string]any{"name": name, "monthlyCredit": money.Amount(credit).String(), "plans": plans}, rows.Err()
}

func (h *Handler) EnrollmentRoutes(r chi.Router) {
	r.Get("/groups/{id}/join", endpoint(h.joinForm))
	r.Post("/groups/{id}/join", endpoint(h.apply))
	r.Get("/groups/review-assignments", h.assignments)
	r.Get("/groups/{id}/applications", endpoint(h.queue))
	r.Post("/groups/{id}/applications/review", endpoint(h.review))
}
func lockGroup(ctx context.Context, tx db.Tx, g uuid.UUID) error {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM user_groups WHERE id=$1 FOR UPDATE`, g).Scan(&id)
	if db.IsNoRows(err) {
		return apperr.NotFound("用户组")
	}
	return err
}
func (h *Handler) groupSettings(r *http.Request, g uuid.UUID) (any, error) {
	ctx := r.Context()
	form, err := readEnrollment(ctx, h.svc.pool, g)
	if err != nil {
		return nil, err
	}
	extra, err := h.svc.pool.Query(ctx, `SELECT user_id FROM group_additional_reviewers WHERE group_id=$1 ORDER BY user_id`, g)
	if err != nil {
		return nil, err
	}
	form.Reviewers, err = db.CollectRows[uuid.UUID](extra)
	if err != nil {
		return nil, err
	}
	if form.Reviewer != nil {
		form.Reviewers = append([]uuid.UUID{*form.Reviewer}, form.Reviewers...)
	}
	var amount int64
	if err := h.svc.pool.QueryRow(ctx, `SELECT monthly_credit_nano FROM user_groups WHERE id=$1`, g).Scan(&amount); err != nil {
		if db.IsNoRows(err) {
			return nil, apperr.NotFound("用户组")
		}
		return nil, err
	}
	rows, err := h.svc.pool.Query(ctx, `SELECT plan_id FROM group_plans WHERE group_id=$1 ORDER BY plan_id`, g)
	if err != nil {
		return nil, err
	}
	ids, err := db.CollectRows[uuid.UUID](rows)
	return map[string]any{"form": form, "plans": ids, "monthlyCredit": money.Amount(amount).String()}, err
}
func (h *Handler) configureCredit(r *http.Request, g uuid.UUID) (any, error) {
	var b struct {
		Amount   string `json:"amount"`
		Previous string `json:"previous"`
	}
	if err := httpx.DecodeJSON(r, &b); err != nil {
		return nil, err
	}
	amount, err := money.Parse(b.Amount)
	if err != nil || amount < 0 {
		return nil, fieldError("请输入有效的非负赠金金额")
	}
	previous, err := money.Parse(b.Previous)
	if err != nil || previous < 0 {
		return nil, fieldError("缺少原赠金金额，请刷新后重试")
	}
	ctx := r.Context()
	err = db.InTx(ctx, h.svc.pool, func(tx db.Tx) error {
		if err := lockGroup(ctx, tx, g); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE user_groups SET monthly_credit_nano=$2 WHERE id=$1 AND monthly_credit_nano=$3`, g, int64(amount), int64(previous))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return apperr.VersionConflict()
		}
		return h.svc.record(ctx, tx, auth.PrincipalFrom(ctx), MetaOf(r), "group.monthly_credit_config", "user_group", g.String(), map[string]any{"before": previous.String(), "after": amount.String()})
	})
	return map[string]string{"monthlyCredit": amount.String()}, err
}
func (h *Handler) saveForm(r *http.Request, g uuid.UUID) (any, error) {
	var f enrollment
	if err := httpx.DecodeJSON(r, &f); err != nil {
		return nil, err
	}
	if f.Fields == nil {
		f.Fields = []Field{}
	}
	if err := validateFields(f.Fields); err != nil {
		return nil, err
	}
	legacy := f.Reviewers == nil
	if legacy && f.Reviewer != nil {
		f.Reviewers = []uuid.UUID{*f.Reviewer}
	}
	f.Reviewer = nil
	if len(f.Reviewers) > 0 {
		f.Reviewer = &f.Reviewers[0]
	}
	if f.Enabled && f.Reviewer == nil {
		return nil, fieldError("启用申请前请选择审核员")
	}
	ctx := r.Context()
	err := db.InTx(ctx, h.svc.pool, func(tx db.Tx) error {
		if err := lockGroup(ctx, tx, g); err != nil {
			return err
		}
		prior, err := readEnrollment(ctx, tx, g)
		if err != nil {
			return err
		}
		if prior.Version != f.Version {
			return apperr.VersionConflict()
		}
		if f.Enabled {
			var def bool
			if err := tx.QueryRow(ctx, `SELECT is_default FROM user_groups WHERE id=$1`, g).Scan(&def); err != nil {
				return err
			}
			if def {
				return fieldError("新用户已自动加入默认组")
			}
		}
		if legacy {
			var hasExtra bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM group_additional_reviewers WHERE group_id=$1)`, g).Scan(&hasExtra); err != nil {
				return err
			}
			if hasExtra {
				return fieldError("本组有多位审核员，请刷新页面后提交完整审核员列表")
			}
		}
		seen := make(map[uuid.UUID]bool)
		for _, id := range f.Reviewers {
			if seen[id] {
				return fieldError("审核员重复")
			}
			seen[id] = true
			var valid bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND status='active')`, id).Scan(&valid); err != nil {
				return err
			}
			if !valid {
				return fieldError("请选择有效的审核员")
			}
		}
		raw, err := json.Marshal(f.Fields)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO group_enrollment(group_id,enabled,reviewer_id,fields) VALUES ($1,$2,$3,$4)
  ON CONFLICT(group_id) DO UPDATE SET enabled=excluded.enabled,reviewer_id=excluded.reviewer_id,fields=excluded.fields,version=group_enrollment.version+1`, g, f.Enabled, f.Reviewer, raw)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `DELETE FROM group_additional_reviewers WHERE group_id=$1`, g); err != nil {
			return err
		}
		for i, id := range f.Reviewers {
			if i == 0 {
				continue
			}
			if _, err := tx.Exec(ctx, `INSERT INTO group_additional_reviewers(group_id,user_id) VALUES($1,$2)`, g, id); err != nil {
				return err
			}
		}
		return h.svc.record(ctx, tx, auth.PrincipalFrom(ctx), MetaOf(r), "group.enrollment_config", "user_group", g.String(), map[string]any{"enabled": f.Enabled, "reviewerId": f.Reviewer, "reviewerIds": f.Reviewers})
	})
	return true, err
}
func (h *Handler) configurePlan(r *http.Request, g uuid.UUID) (any, error) {
	var b struct {
		PlanID  uuid.UUID `json:"planId"`
		Enable  bool      `json:"enable"`
		Adopt   bool      `json:"adopt"`
		Preview bool      `json:"preview"`
	}
	if err := httpx.DecodeJSON(r, &b); err != nil {
		return nil, err
	}
	ctx := r.Context()
	var out subscription.BenefitImpact
	err := db.InTx(ctx, h.svc.pool, func(tx db.Tx) error {
		if err := lockGroup(ctx, tx, g); err != nil {
			return err
		}
		var err error
		out, err = subscription.ConfigureGroupPlan(ctx, tx, g, b.PlanID, b.Enable, b.Adopt, b.Preview, h.svc.now())
		if err != nil || b.Preview {
			return err
		}
		return h.svc.record(ctx, tx, auth.PrincipalFrom(ctx), MetaOf(r), "group.plan_config", "user_group", g.String(), map[string]any{"planId": b.PlanID, "enabled": b.Enable, "impact": out})
	})
	return out, err
}
func (h *Handler) joinForm(r *http.Request, g uuid.UUID) (any, error) {
	ctx := r.Context()
	uid := auth.PrincipalFrom(ctx).UserID
	f, err := readEnrollment(ctx, h.svc.pool, g)
	if err != nil {
		return nil, err
	}
	if !f.Enabled {
		return nil, apperr.NotFound("入组申请")
	}
	var name string
	var member bool
	err = h.svc.pool.QueryRow(ctx, `SELECT g.name,u.group_id=g.id FROM user_groups g JOIN users u ON u.id=$2 WHERE g.id=$1`, g, uid).Scan(&name, &member)
	if err != nil {
		return nil, err
	}
	var status string
	err = h.svc.pool.QueryRow(ctx, `SELECT status FROM group_applications WHERE group_id=$1 AND user_id=$2`, g, uid).Scan(&status)
	if db.IsNoRows(err) {
		err = nil
	}
	return map[string]any{"name": name, "member": member, "fields": f.Fields, "version": f.Version, "status": status}, err
}
func (h *Handler) apply(r *http.Request, g uuid.UUID) (any, error) {
	var b struct {
		Answers map[string]string `json:"answers"`
		Version int               `json:"version"`
	}
	if err := httpx.DecodeJSON(r, &b); err != nil {
		return nil, err
	}
	ctx := r.Context()
	uid := auth.PrincipalFrom(ctx).UserID
	err := db.InTx(ctx, h.svc.pool, func(tx db.Tx) error {
		if err := lockGroup(ctx, tx, g); err != nil {
			return err
		}
		f, err := readEnrollment(ctx, tx, g)
		if err != nil {
			return err
		}
		if !f.Enabled {
			return apperr.NotFound("入组申请")
		}
		if f.Version != b.Version {
			return apperr.VersionConflict()
		}
		answers, err := validateAnswers(f.Fields, b.Answers)
		if err != nil {
			return err
		}
		var member bool
		if err := tx.QueryRow(ctx, `SELECT group_id=$2 FROM users WHERE id=$1`, uid, g).Scan(&member); err != nil {
			return err
		}
		if member {
			return fieldError("你已在此组")
		}
		for _, field := range f.Fields {
			if !field.Unique {
				continue
			}
			var changed bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM group_verified_fields WHERE group_id=$1 AND user_id=$2 AND field_key=$3 AND value<>$4)`, g, uid, field.Key, strings.ToUpper(answers[field.Key])).Scan(&changed); err != nil {
				return err
			}
			if changed {
				return fieldError("「" + field.Label + "」须与本账号已核验的信息一致")
			}
		}
		raw, err := json.Marshal(answers)
		if err != nil {
			return err
		}
		fields, err := json.Marshal(f.Fields)
		if err != nil {
			return err
		}
		submission, err := uuid.NewV7()
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO group_applications(group_id,user_id,answers,fields,status,updated_at,submission_id) VALUES ($1,$2,$3,$4,'pending',$5,$6)
  ON CONFLICT(group_id,user_id) DO UPDATE SET submission_id=excluded.submission_id,answers=excluded.answers,fields=excluded.fields,status='pending',valid_until=NULL,updated_at=excluded.updated_at WHERE group_applications.status IN ('rejected','revoked')`, g, uid, raw, fields, h.svc.now(), submission)
		if err == nil && tag.RowsAffected() == 0 {
			return fieldError("申请已提交")
		}
		return err
	})
	return true, err
}
func (h *Handler) assignments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := h.svc.pool.Query(ctx, `SELECT g.id,g.name FROM group_enrollment e JOIN user_groups g ON g.id=e.group_id WHERE e.reviewer_id=$1 OR EXISTS(SELECT 1 FROM group_additional_reviewers r WHERE r.group_id=e.group_id AND r.user_id=$1) ORDER BY g.name`, auth.PrincipalFrom(ctx).UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	items := []Ref{}
	for rows.Next() {
		var v Ref
		if err := rows.Scan(&v.ID, &v.Name); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}
func canReview(ctx context.Context, q db.Querier, g uuid.UUID, p *authz.Principal) error {
	if p.Can(authz.UsersWrite) {
		return nil
	}
	var ok bool
	if err := q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM group_enrollment WHERE group_id=$1 AND reviewer_id=$2 UNION ALL SELECT 1 FROM group_additional_reviewers WHERE group_id=$1 AND user_id=$2)`, g, p.UserID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return apperr.Forbidden()
	}
	return nil
}

type application struct {
	Submission *uuid.UUID        `json:"submissionId"`
	User       uuid.UUID         `json:"userId"`
	Name       string            `json:"name"`
	Status     string            `json:"status"`
	Answers    map[string]string `json:"answers"`
	Fields     []Field           `json:"fields"`
	Until      *time.Time        `json:"validUntil"`
}

func (h *Handler) queue(r *http.Request, g uuid.UUID) (any, error) {
	ctx := r.Context()
	out := []application{}
	err := db.InTx(ctx, h.svc.pool, func(tx db.Tx) error {
		if err := lockGroup(ctx, tx, g); err != nil {
			return err
		}
		if err := canReview(ctx, tx, g, auth.PrincipalFrom(ctx)); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT u.id,u.display_name,a.status,a.answers,a.fields,a.valid_until,a.submission_id FROM group_applications a JOIN users u ON u.id=a.user_id WHERE a.group_id=$1 ORDER BY a.updated_at DESC`, g)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a application
			if err := rows.Scan(&a.User, &a.Name, &a.Status, &a.Answers, &a.Fields, &a.Until, &a.Submission); err != nil {
				return err
			}
			out = append(out, a)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		rows.Close()
		members, err := tx.Query(ctx, `SELECT u.id,u.display_name FROM users u JOIN user_groups g ON g.id=u.group_id WHERE g.id=$1 AND NOT g.is_default AND NOT EXISTS(SELECT 1 FROM group_applications a WHERE a.group_id=g.id AND a.user_id=u.id AND a.status='approved') ORDER BY u.display_name,u.id`, g)
		if err != nil {
			return err
		}
		defer members.Close()
		for members.Next() {
			a := application{Status: "member", Fields: []Field{}, Answers: map[string]string{}}
			if err := members.Scan(&a.User, &a.Name); err != nil {
				return err
			}
			out = append(out, a)
		}
		return members.Err()
	})
	return map[string]any{"items": out}, err
}
func verifyIdentity(ctx context.Context, tx db.Tx, g, uid uuid.UUID, fields []Field, answers map[string]string) error {
	for _, f := range fields {
		if !f.Unique {
			continue
		}
		value := strings.ToUpper(answers[f.Key])
		tag, err := tx.Exec(ctx, `INSERT INTO group_verified_fields(group_id,user_id,field_key,value) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, g, uid, f.Key, value)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			var same bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM group_verified_fields WHERE group_id=$1 AND user_id=$2 AND field_key=$3 AND value=$4)`, g, uid, f.Key, value).Scan(&same); err != nil {
				return err
			}
			if !same {
				return fieldError("「" + f.Label + "」与已核验的身份记录冲突")
			}
		}
	}
	return nil
}
func (h *Handler) review(r *http.Request, g uuid.UUID) (any, error) {
	var b struct {
		User       uuid.UUID  `json:"userId"`
		Action     string     `json:"action"`
		Submission *uuid.UUID `json:"submissionId"`
		Until      *time.Time `json:"validUntil"`
	}
	if err := httpx.DecodeJSON(r, &b); err != nil {
		return nil, err
	}
	ctx := r.Context()
	p := auth.PrincipalFrom(ctx)
	s := h.svc
	now := s.now()
	var change *Change
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		if err := lockGroup(ctx, tx, g); err != nil {
			return err
		}
		if err := canReview(ctx, tx, g, p); err != nil {
			return err
		}
		if p.UserID == b.User && !p.Can(authz.UsersWrite) {
			return apperr.Forbidden()
		}
		if b.Action == "remove" {
			def, err := exitTarget(ctx, tx, g, b.User)
			if err != nil {
				return err
			}
			if def == uuid.Nil || def == g {
				return apperr.VersionConflict()
			}
			change, err = s.moveTx(ctx, tx, p, b.User, def, MetaOf(r), now)
			return err
		}
		var a application
		err := tx.QueryRow(ctx, `SELECT status,fields,answers,submission_id FROM group_applications WHERE group_id=$1 AND user_id=$2 FOR UPDATE`, g, b.User).Scan(&a.Status, &a.Fields, &a.Answers, &a.Submission)
		if db.IsNoRows(err) {
			return apperr.NotFound("申请")
		}
		if err != nil {
			return err
		}
		if b.Submission == nil || a.Submission == nil || *b.Submission != *a.Submission {
			return apperr.VersionConflict()
		}
		var target uuid.UUID
		switch b.Action {
		case "approved", "rejected":
			if a.Status != "pending" {
				return apperr.VersionConflict()
			}
			if b.Action == "approved" {
				if b.Until != nil && !b.Until.After(now) {
					return fieldError("资格到期时间须在将来")
				}
				f, err := readEnrollment(ctx, tx, g)
				if err != nil {
					return err
				}
				if !f.Enabled {
					return fieldError("入组申请已关闭")
				}
				valid, err := validateAnswers(f.Fields, a.Answers)
				if err != nil {
					return err
				}
				if err := verifyIdentity(ctx, tx, g, b.User, f.Fields, valid); err != nil {
					return err
				}
				target = g
			}
		case "revoked":
			if a.Status != "approved" {
				return apperr.VersionConflict()
			}
			if target, err = exitTarget(ctx, tx, g, b.User); err != nil {
				return err
			}
		default:
			return fieldError("无效的审核操作")
		}
		if target != uuid.Nil {
			if change, err = s.moveTx(ctx, tx, p, b.User, target, MetaOf(r), now); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE group_applications SET status=$3,valid_until=$4,updated_at=$5 WHERE group_id=$1 AND user_id=$2`, g, b.User, b.Action, b.Until, now)
		if err != nil {
			return err
		}
		return s.record(ctx, tx, p, MetaOf(r), "group.application_review", "user", b.User.String(), map[string]any{"groupId": g, "decision": b.Action, "validUntil": b.Until})
	})
	if err == nil {
		s.afterMove(ctx, change)
	}
	return true, err
}
func exitTarget(ctx context.Context, tx db.Tx, g, uid uuid.UUID) (uuid.UUID, error) {
	var current, def uuid.UUID
	if err := subscription.LockUser(ctx, tx, uid); err != nil {
		return def, err
	}
	if err := tx.QueryRow(ctx, `SELECT group_id FROM users WHERE id=$1 FOR UPDATE`, uid).Scan(&current); err != nil {
		return def, err
	}
	if current != g {
		return def, nil
	}
	err := tx.QueryRow(ctx, `SELECT id FROM user_groups WHERE is_default`).Scan(&def)
	return def, err
}
func (s *Service) afterMove(ctx context.Context, c *Change) {
	if c != nil {
		s.membershipChanged()
		if s.OnUserMoved != nil {
			s.OnUserMoved(ctx, *c)
		}
	}
}
