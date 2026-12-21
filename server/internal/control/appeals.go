package control

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/audit"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/identity"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/protocol"
)

type AppealForm struct {
	Purpose       string `json:"purpose"`
	Client        string `json:"client"`
	Context       string `json:"context"`
	Explanation   string `json:"explanation"`
	Authorization string `json:"authorization"`
	Remediation   string `json:"remediation"`
	Confirmed     bool   `json:"confirmed"`
}

func (f *AppealForm) valid() bool {
	for _, field := range []struct {
		v        *string
		min, max int
	}{
		{&f.Purpose, 2, 160}, {&f.Client, 1, 100}, {&f.Context, 10, 1200}, {&f.Explanation, 10, 1200}, {&f.Authorization, 0, 600}, {&f.Remediation, 0, 600},
	} {
		*field.v = protocol.Redact(strings.TrimSpace(*field.v))
		if n := utf8.RuneCountInString(*field.v); n < field.min || n > field.max || strings.ContainsRune(*field.v, 0) {
			return false
		}
	}
	return f.Confirmed
}

type appealRecord struct {
	ID   uuid.UUID `json:"id"`
	User uuid.UUID `json:"userId"`
	Name string    `json:"name"`

	Event   string       `json:"eventId"`
	Form    AppealForm   `json:"form"`
	Status  string       `json:"status"`
	Report  appealReport `json:"report"`
	Created time.Time    `json:"createdAt"`
}

func (s *Service) Appeal(w http.ResponseWriter, r *http.Request, t auth.AppealTicket) {
	ctx := r.Context()
	// Bind the form to this suspension even if another login replaces the cookie in a second tab.
	ref := digest([]byte(t.User.String() + ":" + t.Case))
	var status string
	err := s.pool.QueryRow(ctx, `SELECT status FROM control_appeals WHERE user_id=$1 AND suspension_id=$2`, t.User, t.Case).Scan(&status)
	if err != nil && !db.IsNoRows(err) {
		httpx.WriteError(w, r, err)
		return
	}
	conflict := apperr.New(apperr.KindConflict, "appeal_unavailable", "本次封禁已提交申诉或状态已变更，请刷新查看")
	if status != "" {
		if r.Method == http.MethodPost {
			httpx.WriteError(w, r, conflict)
			return
		}
		httpx.WriteJSON(w, 200, map[string]string{"status": status})
		return
	}
	uid, key, err := identity.NewStore(s.pool).ActiveSuspension(ctx, t.Login, time.Now().UTC())
	if err != nil || uid != t.User || key != t.Case {
		httpx.WriteError(w, r, conflict)
		return
	}
	if r.Method == http.MethodGet {
		httpx.WriteJSON(w, 200, map[string]string{"status": "available", "caseId": ref})
		return
	}
	var in struct {
		Case string     `json:"caseId"`
		Form AppealForm `json:"form"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32768)
	if err := httpx.DecodeJSON(r, &in); err != nil || in.Case != ref || !in.Form.valid() {
		httpx.WriteError(w, r, apperr.Validation("请检查申诉内容、字数及确认项，或重新登录后再试", nil))
		return
	}
	id := uuid.New()
	raw, _ := json.Marshal(in.Form)
	err = db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var event string
		now := time.Now().UTC()
		err := tx.QueryRow(ctx, `SELECT suspension_event FROM users WHERE id=$1 AND suspension_id=$2 AND status='disabled' AND (disabled_until IS NULL OR disabled_until>$3) AND id IN `+identity.WorkspaceIDs("$4")+` FOR UPDATE`, uid, key, now, t.Login).Scan(&event)
		if db.IsNoRows(err) {
			return conflict
		}
		if err != nil {
			return err
		}
		res, err := tx.Exec(ctx, `INSERT INTO control_appeals(id,user_id,suspension_id,event_id,form,status,created_at,updated_at) VALUES($1,$2,$3,$4,$5,'pending',$6,$6) ON CONFLICT(user_id,suspension_id) DO NOTHING`, id, uid, key, event, string(raw), now)
		if err != nil {
			return err
		}
		if res.RowsAffected() != 1 {
			return conflict
		}
		return s.appealAudit(ctx, tx, id, uid, &t.Login, "submitted")
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.queueAppeal(id)
	httpx.WriteJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
}

func (s *Service) appealAudit(ctx context.Context, tx db.Tx, id, user uuid.UUID, actor *uuid.UUID, status string) error {
	key := id.String()
	return s.audit.Record(ctx, tx, audit.Entry{Action: "control.appeal." + status, ActorID: actor, ResourceType: "control_appeal", ResourceID: &key, Metadata: map[string]any{"userId": user.String()}})
}

func (s *Service) listAppeals(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	pg := httpx.ParsePage(r)
	rows, err := s.pool.Query(r.Context(), `SELECT a.id,a.user_id,u.display_name,a.event_id,a.form,a.status,a.report,a.created_at,count(*) OVER() FROM control_appeals a JOIN users u ON u.id=a.user_id ORDER BY CASE WHEN a.status='manual' THEN 0 ELSE 1 END,a.created_at DESC LIMIT $1 OFFSET $2`, pg.PageSize, pg.Offset())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	items := []appealRecord{}
	total := 0
	for rows.Next() {
		var a appealRecord
		var form, report string
		if err := rows.Scan(&a.ID, &a.User, &a.Name, &a.Event, &form, &a.Status, &report, &a.Created, &total); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if err := json.Unmarshal([]byte(form), &a.Form); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if report != "" {
			if err := json.Unmarshal([]byte(report), &a.Report); err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		}
		items = append(items, a)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items, "total": total})
}

func (s *Service) decideAppeal(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	var in struct {
		Decision string `json:"decision"`
	}
	if err != nil || httpx.DecodeJSON(r, &in) != nil || (in.Decision != "approved" && in.Decision != "rejected") {
		httpx.WriteError(w, r, apperr.Validation("请选择解除或维持封禁", nil))
		return
	}
	actor := auth.PrincipalFrom(r.Context())
	if !actor.Can(authz.UsersWrite) {
		httpx.WriteError(w, r, apperr.Forbidden())
		return
	}
	status, err := s.finishAppeal(r.Context(), id, &actor.UserID, in.Decision, nil)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]string{"status": status})
}

// Serialize reviewer decisions with account changes. A new ban or manual edit
// can never be lifted by an earlier automatic review.
func (s *Service) finishAppeal(ctx context.Context, id uuid.UUID, actor *uuid.UUID, status string, report *appealReport) (string, error) {
	var uid uuid.UUID
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var key, event, previous, raw string
		if err := tx.QueryRow(ctx, `SELECT user_id,suspension_id,event_id,status,report FROM control_appeals WHERE id=$1 FOR UPDATE`, id).Scan(&uid, &key, &event, &previous, &raw); err != nil {
			if db.IsNoRows(err) {
				return apperr.NotFound("申诉")
			}
			return err
		}
		if (actor != nil && (previous != "manual" || uid == *actor)) || (actor == nil && previous != "processing") {
			return apperr.VersionConflict()
		}
		var source string
		now := time.Now().UTC()
		err := tx.QueryRow(ctx, `SELECT suspension_event FROM users WHERE id=$1 AND status='disabled' AND suspension_id=$2 AND (disabled_until IS NULL OR disabled_until>$3) FOR UPDATE`, uid, key, now).Scan(&source)
		if db.IsNoRows(err) {
			status = "closed"
		} else if err != nil {
			return err
		} else if actor == nil && status == "approved" {
			if report == nil || !report.clear() || source == "" || source != event {
				status = "manual"
			} else {
				var exists bool
				if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM control_events WHERE id=$1 AND user_id=$2 AND action_state='completed' AND action IN ('ban','review_ban') AND failure=FALSE)`, event, uid).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					status = "manual"
				}
			}
		}
		if status == "approved" {
			if _, err := tx.Exec(ctx, `UPDATE users SET status='active',disabled_reason=NULL,disabled_until=NULL,suspension_event='',version=version+1,updated_at=$2 WHERE id=$1`, uid, now); err != nil {
				return err
			}
		}
		if report != nil {
			b, _ := json.Marshal(report)
			raw = string(b)
		}
		if _, err := tx.Exec(ctx, `UPDATE control_appeals SET status=$2,report=$3,updated_at=$4 WHERE id=$1`, id, status, raw, now); err != nil {
			return err
		}
		return s.appealAudit(ctx, tx, id, uid, actor, status)
	})
	if err != nil {
		return "", err
	}
	if status == "approved" && s.OnRestored != nil {
		s.OnRestored(ctx, uid)
	}
	if s.AppealNotification != nil {
		if err := s.AppealNotification(ctx, id, uid, status); err != nil {
			slog.Warn("appeal notification failed", "id", id, "error", err)
		}
	}
	return status, nil
}
