package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/subscription"
)

func (a *App) workspaceRoutes(r chi.Router) {
	r.Get("/me/workspaces", a.myWorkspaces)
	r.Put("/me/workspaces/name", a.renameWorkspace)
	m := r.With(auth.Require(authz.BillingOwn))
	m.Post("/me/workspaces/query-keys", a.createWorkspaceKey)
	m.Get("/me/workspaces/query-keys", a.listWorkspaceKeys)
	m.Delete("/me/workspaces/query-keys/{id}", a.deleteWorkspaceKey)
}

type workspaceView struct {
	ID            uuid.UUID                        `json:"id"`
	Name          string                           `json:"name"`
	Role          identity.Role                    `json:"-"`
	Wallet        map[string]string                `json:"wallet,omitempty"`
	Subscriptions []*subscription.SubscriptionView `json:"subscriptions"`
}

func (a *App) myWorkspaces(w http.ResponseWriter, r *http.Request) {
	uid := auth.PrincipalFrom(r.Context()).UserID
	a.workspaceSummary(w, r, uid, uuid.Nil)
}

func workspaceKeyHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func (a *App) queryWorkspaces(w http.ResponseWriter, r *http.Request) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") || !strings.HasPrefix(token, "ogw_") {
		httpx.WriteError(w, r, apperr.Unauthenticated())
		return
	}
	var issuer, key uuid.UUID
	var role identity.Role
	err := a.pool.QueryRow(r.Context(), `SELECT k.issuer_id,k.id,u.role FROM workspace_query_keys k JOIN users u ON u.id=k.issuer_id WHERE k.token_hash=$1 AND (u.status='active' OR u.disabled_until<=$2) AND NOT `+identity.SuspendedSibling("u.id", "$2"), workspaceKeyHash(token), time.Now().UTC()).Scan(&issuer, &key, &role)
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, apperr.Unauthenticated())
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := authz.Principal{Role: role}
	if !p.Can(authz.BillingOwn) {
		httpx.WriteError(w, r, apperr.Forbidden())
		return
	}
	a.workspaceSummary(w, r, issuer, key)
}

func (a *App) workspaceSummary(w http.ResponseWriter, r *http.Request, issuer, key uuid.UUID) {
	ctx := r.Context()
	sql := `SELECT id,name,role FROM workspace_directory WHERE id IN ` + identity.WorkspaceIDs("$1")
	args := []any{issuer}
	if key != uuid.Nil {
		sql += ` AND id IN (SELECT workspace_id FROM workspace_query_grants WHERE key_id=$2)`
		args = append(args, key)
	}
	if raw := r.URL.Query().Get("workspace_id"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			httpx.WriteError(w, r, apperr.Validation("工作区 ID 无效", nil))
			return
		}
		if key == uuid.Nil {
			sql += " AND id=$2"
		} else {
			sql += " AND id=$3"
		}
		args = append(args, id)
	}
	rows, err := a.pool.Query(ctx, sql+" ORDER BY name,id", args...)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	items := []workspaceView{}
	for rows.Next() {
		var v workspaceView
		if err = rows.Scan(&v.ID, &v.Name, &v.Role); err != nil {
			break
		}
		items = append(items, v)
	}
	rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(items) == 0 {
		httpx.WriteError(w, r, apperr.Forbidden())
		return
	}
	totals := map[string]money.Amount{}
	visible := items[:0]
	for _, v := range items {
		p := authz.Principal{Role: v.Role}
		if p.Can(authz.BillingOwn) {
			wallet, err := a.billing.GetWallet(ctx, v.ID)
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			v.Wallet = map[string]string{"balance": wallet.Balance.String(), "reserved": wallet.Reserved.String(), "available": wallet.Available().String(), "currency": wallet.Currency}
			v.Subscriptions, err = subscription.ReadActiveViews(ctx, a.pool, v.ID, time.Now())
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
			totals[wallet.Currency], err = totals[wallet.Currency].Add(wallet.Available())
			if err != nil {
				httpx.WriteError(w, r, err)
				return
			}
		} else if key != uuid.Nil {
			continue
		}
		visible = append(visible, v)
	}
	if len(visible) == 0 {
		httpx.WriteError(w, r, apperr.Forbidden())
		return
	}
	formatted := map[string]string{}
	for currency, total := range totals {
		formatted[currency] = total.String()
	}
	out := map[string]any{"workspaces": visible, "availableByCurrency": formatted}
	if key == uuid.Nil {
		out["currentWorkspaceId"] = issuer
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 200, out)
}

func validWorkspaceName(name string) bool { return name != "" && utf8.RuneCountInString(name) <= 80 }

func (a *App) renameWorkspace(w http.ResponseWriter, r *http.Request) {
	var req struct{ Name string }
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !validWorkspaceName(req.Name) {
		httpx.WriteError(w, r, apperr.Validation("名称须为 1 至 80 个字符", nil))
		return
	}
	uid := auth.PrincipalFrom(r.Context()).UserID
	_, err := a.pool.Exec(r.Context(), `INSERT INTO workspace_links(workspace_id,person_id,label) VALUES($1,$1,$2) ON CONFLICT(workspace_id) DO UPDATE SET label=excluded.label`, uid, req.Name)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(204)
}

type workspaceKeyInfo struct {
	ID           uuid.UUID   `json:"id"`
	Name         string      `json:"name"`
	WorkspaceIDs []uuid.UUID `json:"workspaceIds"`
}

func (a *App) createWorkspaceKey(w http.ResponseWriter, r *http.Request) {
	var req workspaceKeyInfo
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	if !validWorkspaceName(req.Name) || len(req.WorkspaceIDs) == 0 {
		httpx.WriteError(w, r, apperr.Validation("请输入名称并选择工作区", nil))
		return
	}
	uid := auth.PrincipalFrom(r.Context()).UserID
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	token := "ogw_" + hex.EncodeToString(secret[:])
	req.ID = uuid.New()
	err := db.InTx(r.Context(), a.pool, func(tx db.Tx) error {
		ctx := r.Context()
		if _, err := tx.Exec(ctx, `INSERT INTO workspace_query_keys(id,issuer_id,name,token_hash,created_at) VALUES($1,$2,$3,$4,$5)`, req.ID, uid, req.Name, workspaceKeyHash(token), time.Now().UTC()); err != nil {
			return err
		}
		for _, id := range req.WorkspaceIDs {
			var p authz.Principal
			err := tx.QueryRow(ctx, `SELECT role FROM workspace_directory WHERE id=$2 AND id IN `+identity.WorkspaceIDs("$1"), uid, id).Scan(&p.Role)
			if db.IsNoRows(err) {
				return apperr.Forbidden()
			}
			if err != nil {
				return err
			}
			if !p.Can(authz.BillingOwn) {
				return apperr.Forbidden()
			}
			if _, err := tx.Exec(ctx, `INSERT INTO workspace_query_grants(key_id,workspace_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, req.ID, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, 201, map[string]any{"id": req.ID, "token": token})
}
func (a *App) listWorkspaceKeys(w http.ResponseWriter, r *http.Request) {
	uid := auth.PrincipalFrom(r.Context()).UserID
	rows, err := a.pool.Query(r.Context(), `SELECT k.id,k.name,g.workspace_id FROM workspace_query_keys k JOIN workspace_query_grants g ON g.key_id=k.id WHERE k.issuer_id=$1 ORDER BY k.created_at,k.id,g.workspace_id`, uid)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	items := []workspaceKeyInfo{}
	for rows.Next() {
		var k workspaceKeyInfo
		var id uuid.UUID
		if err := rows.Scan(&k.ID, &k.Name, &id); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if len(items) == 0 || items[len(items)-1].ID != k.ID {
			items = append(items, k)
		}
		last := &items[len(items)-1]
		last.WorkspaceIDs = append(last.WorkspaceIDs, id)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}
func (a *App) deleteWorkspaceKey(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound("查询 Key"))
		return
	}
	tag, err := a.pool.Exec(r.Context(), `DELETE FROM workspace_query_keys WHERE id=$1 AND issuer_id=$2`, id, auth.PrincipalFrom(r.Context()).UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if tag.RowsAffected() == 0 {
		httpx.WriteError(w, r, apperr.NotFound("查询 Key"))
		return
	}
	w.WriteHeader(204)
}
