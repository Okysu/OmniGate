package channel

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/audit"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/identity"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

type Hosting struct {
	UserID          uuid.UUID `json:"userId"`
	Prefix          string    `json:"prefix"`
	ShareBPS        int       `json:"shareBps"`
	Version         uuid.UUID `json:"version"`
	PublicModels    []string  `json:"publicModels"`
	AvailableModels []string  `json:"availableModels,omitempty"`
}

type hostingInput struct {
	UserID       *uuid.UUID `json:"userId"`
	Prefix       string     `json:"prefix"`
	ShareBPS     int        `json:"shareBps"`
	Version      uuid.UUID  `json:"version"`
	PublicModels []string   `json:"publicModels"`
}

func hostedAlias(prefix string, m ModelMap) string {
	alias, ok := strings.CutPrefix(m.Model, prefix+"/")
	if !ok || alias == "" || strings.Contains(alias, "/") || !strings.HasPrefix(m.UpstreamModel, prefix+"/") ||
		len(m.UpstreamModel) <= len(prefix)+1 {
		return ""
	}
	return alias
}

func (s *Store) hosting(ctx context.Context) (map[uuid.UUID]*Hosting, error) {
	rows, err := s.pool.Query(ctx, `SELECT h.channel_id, h.user_id, h.prefix, h.share_bps, h.version, h.public_models
		FROM channel_hosting h JOIN channels c ON c.id=h.channel_id
		JOIN users owner ON owner.id=c.owner_id JOIN users recipient ON recipient.id=h.user_id
		WHERE c.scope='shared' AND owner.role='system_admin' AND owner.status='active' AND recipient.status='active'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]*Hosting{}
	for rows.Next() {
		var id uuid.UUID
		var h Hosting
		var models string
		if err := rows.Scan(&id, &h.UserID, &h.Prefix, &h.ShareBPS, &h.Version, &models); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(models), &h.PublicModels); err != nil {
			return nil, err
		}
		out[id] = &h
	}
	return out, rows.Err()
}

func (h *Handler) hosting(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	p := auth.PrincipalFrom(ctx)
	s := h.svc
	if r.Method == http.MethodGet {
		entries, err := s.store.hosting(ctx)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		item := entries[id]
		if p.Role != identity.RoleSystemAdmin && (item == nil || item.UserID != p.UserID) {
			httpx.WriteError(w, r, apperr.NotFound("托管"))
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"hosting": item})
		return
	}
	var in hostingInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	publish := strings.HasSuffix(r.URL.Path, "/publication")
	err := s.updateHosting(ctx, p, id, in, publish, meta(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) updateHosting(ctx context.Context, p *authz.Principal, id uuid.UUID, in hostingInput, publish bool, m Meta) error {
	if !publish && p.Role != identity.RoleSystemAdmin {
		return apperr.Forbidden()
	}
	err := db.InTx(ctx, s.store.pool, func(tx db.Tx) error {
		var owner uuid.UUID
		err := tx.QueryRow(ctx, `SELECT c.owner_id FROM channels c JOIN users u ON u.id=c.owner_id
			WHERE c.id=$1 AND c.scope='shared' AND u.role='system_admin' AND u.status='active' FOR UPDATE OF c`, id).Scan(&owner)
		if db.IsNoRows(err) {
			return apperr.NotFound("管理员共享渠道")
		}
		if err != nil {
			return err
		}
		var actor uuid.UUID
		var prefix string
		var version uuid.UUID
		action := "channel.hosting_configure"
		if publish {
			err = tx.QueryRow(ctx, `SELECT user_id,prefix,version FROM channel_hosting WHERE channel_id=$1 AND user_id=$2`, id, p.UserID).Scan(&actor, &prefix, &version)
			if db.IsNoRows(err) {
				return apperr.NotFound("托管")
			}
			if err != nil {
				return err
			}
			if version != in.Version {
				return apperr.VersionConflict()
			}
			action = "channel.hosting_publish"
		} else if in.UserID != nil {
			actor, prefix = *in.UserID, strings.TrimSpace(in.Prefix)
			if actor == owner || prefix == "" || strings.ContainsAny(prefix, "/ \t\r\n") || len(prefix) > 200 || in.ShareBPS < 0 || in.ShareBPS > 10000 {
				return apperr.Validation("托管人、账号前缀或分成比例无效", nil)
			}
		}
		if actor != uuid.Nil {
			var status string
			err = tx.QueryRow(ctx, `SELECT sh.status FROM channel_shares sh JOIN users u ON u.id=sh.user_id
				WHERE sh.channel_id=$1 AND sh.user_id=$2 AND u.status='active' FOR UPDATE OF sh`, id, actor).Scan(&status)
			if db.IsNoRows(err) || err == nil && (status == ShareDeclined || publish && status != ShareAccepted) {
				return apperr.Validation("请选择已邀请的用户，接受共享后才可公开模型", nil)
			}
			if err != nil {
				return err
			}
			if err := validateHostingModels(ctx, tx, id, prefix, in.PublicModels, publish); err != nil {
				return err
			}
		}
		switch {
		case publish:
			models, err := json.Marshal(in.PublicModels)
			if err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `UPDATE channel_hosting SET public_models=$2, version=$3 WHERE channel_id=$1`, id, string(models), uuid.New()); err != nil {
				return err
			}
		case in.UserID == nil:
			if _, err := tx.Exec(ctx, `DELETE FROM channel_hosting WHERE channel_id=$1`, id); err != nil {
				return err
			}
		default:
			if actor == uuid.Nil {
				return apperr.Validation("托管人无效", nil)
			}
			if _, err := tx.Exec(ctx, `INSERT INTO channel_hosting(channel_id,user_id,prefix,share_bps,version)
				VALUES($1,$2,$3,$4,$5) ON CONFLICT(channel_id) DO UPDATE SET user_id=excluded.user_id,
				prefix=excluded.prefix,share_bps=excluded.share_bps,version=excluded.version,public_models='[]'`,
				id, actor, prefix, in.ShareBPS, uuid.New()); err != nil {
				return err
			}
		}
		resource := id.String()
		return s.audit.Record(ctx, tx, audit.Entry{ActorID: &p.UserID, ActorName: &p.Name, Action: action, ResourceType: "channel", ResourceID: &resource,
			IPPrefix: m.IPPrefix, RequestID: m.RequestID, Metadata: map[string]any{"userId": in.UserID, "prefix": in.Prefix, "shareBps": in.ShareBPS, "publicModels": in.PublicModels}})
	})
	if err == nil {
		s.reg.Invalidate()
	}
	return err
}

func validateHostingModels(ctx context.Context, q db.Querier, id uuid.UUID, prefix string, selected []string, publish bool) error {
	rows, err := q.Query(ctx, `SELECT model,upstream_model FROM channel_models WHERE channel_id=$1`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	valid := map[string]string{}
	existing := map[string]bool{}
	for rows.Next() {
		var m ModelMap
		if err := rows.Scan(&m.Model, &m.UpstreamModel); err != nil {
			return err
		}
		existing[m.Model] = true
		if alias := hostedAlias(prefix, m); alias != "" {
			valid[m.Model] = alias
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if !publish && len(valid) == 0 {
		return apperr.Validation("渠道没有匹配账号前缀的模型", nil)
	}
	seen := map[string]bool{}
	for _, model := range selected {
		alias := valid[model]
		if alias == "" || existing[alias] || seen[alias] {
			return apperr.Validation("公开模型无效或与渠道内的模型重名", nil)
		}
		seen[alias] = true
	}
	return nil
}

func (r *Runtime) addHostedModels(h *Hosting) {
	if h == nil || !r.shared[h.UserID] {
		return
	}
	for _, m := range slices.Clone(r.Models) {
		if !slices.Contains(h.PublicModels, m.Model) {
			continue
		}
		alias := hostedAlias(h.Prefix, m)
		if _, exists := r.upstream[alias]; alias == "" || exists {
			continue
		}
		if r.hosted == nil {
			r.hosted = make(map[string]*Hosting)
		}
		r.hosted[alias] = h
		r.upstream[alias] = m.UpstreamModel
		m.Model = alias
		r.Models = append(r.Models, m)
	}
}

func (r *Runtime) HostingFor(model string) *Hosting { return r.hosted[model] }
