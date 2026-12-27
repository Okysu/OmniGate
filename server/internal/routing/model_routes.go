package routing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

// Templates are copied, never executed implicitly. A template edit must not
// change a user's model (and therefore their spend) on the next request.
type ModelRoute struct {
	Alias          string         `json:"alias"`
	Description    string         `json:"description"`
	Mode           string         `json:"mode"`
	Primary        string         `json:"primary"`
	Advanced       string         `json:"advanced"`
	ThresholdKiB   int            `json:"thresholdKiB"`
	Tools          bool           `json:"tools"`
	HighReasoning  bool           `json:"highReasoning"`
	AllowAlternate bool           `json:"allowAlternate"`
	Enabled        bool           `json:"enabled"`
	Workflow       *ModelWorkflow `json:"workflow,omitempty"`
}

type ModelRoutes struct {
	Version int          `json:"version"`
	Routes  []ModelRoute `json:"routes"`
}

const templateScope = "platform"

var aliasPattern = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,63}$`)

func (d ModelRoutes) validate(models []string, existing ModelRoutes) error {
	if len(d.Routes) > 32 || d.Routes == nil || d.Version < 0 {
		return invalid(map[string]any{"routes": "最多 32 条路由，请携带版本号和路由数组"})
	}
	seen := map[string]bool{}
	for i, r := range d.Routes {
		fail := func(reason string) error {
			return apperr.Validation(fmt.Sprintf("第 %d 条路由%s", i+1, reason), map[string]any{"index": i})
		}
		switch {
		case !aliasPattern.MatchString(r.Alias):
			return fail("名称须以小写字母开头，只能含小写字母、数字、点、横线或下划线，最长 64 位")
		case seen[r.Alias]:
			return fail("名称已被其他路由或实际模型使用")
		// A retired model must not block changes to unrelated aliases, or
		// prevent the owner from disabling the stale route.
		case slices.ContainsFunc(existing.Routes, func(old ModelRoute) bool {
			if !r.Enabled {
				old.Enabled = false
			}
			return reflect.DeepEqual(r, old)
		}):
			seen[r.Alias] = true
			continue
		case slices.Contains(models, r.Alias):
			return fail("名称已被实际模型使用")
		case utf8.RuneCountInString(r.Description) > 160:
			return fail("说明超过 160 字")
		case r.Mode == "workflow":
			if r.Primary != "" || r.Advanced != "" || r.AllowAlternate || r.Tools || r.HighReasoning || r.ThresholdKiB != 0 {
				return fail("工作流不能同时配置简单规则")
			}
			if reason := r.Workflow.validate(models); reason != "" {
				return fail("工作流" + reason)
			}
		case r.Workflow != nil:
			return fail("简单规则不能同时配置工作流")
		case r.Mode != "priority" && r.Mode != "sticky" && r.Mode != "upgrade" && r.Mode != "dynamic":
			return fail("策略无效")
		case !slices.Contains(models, r.Primary) || r.Advanced != "" && !slices.Contains(models, r.Advanced):
			return fail("请选择可用的实际对话模型")
		case r.Primary == r.Advanced:
			return fail("两个模型不能相同")
		case r.ThresholdKiB < 0 || r.ThresholdKiB > 65536:
			return fail("请求大小阈值应在 0 到 65536 KiB 之间")
		case r.Mode == "priority" && (r.HighReasoning || r.Tools || r.ThresholdKiB != 0 || (r.Advanced != "") != r.AllowAlternate):
			return fail("固定模式仅支持主模型和可选备用模型")
		case r.Mode != "priority" && (r.Advanced == "" || !r.Tools && !r.HighReasoning && r.ThresholdKiB == 0):
			return fail("请指定进阶模型并选择至少一项触发条件")
		}
		seen[r.Alias] = true
	}
	return nil
}

func (s *Service) loadModelRoutes(ctx context.Context) (map[string]ModelRoutes, error) {
	rows, err := s.pool.Query(ctx, "SELECT scope_id, version, routes FROM model_routes")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]ModelRoutes)
	for rows.Next() {
		var scope, raw string
		var d ModelRoutes
		if err := rows.Scan(&scope, &d.Version, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &d.Routes); err != nil {
			return nil, err
		}
		out[scope] = d
	}
	return out, rows.Err()
}

// Returned route slices belong to the immutable routing snapshot.
func (s *Service) modelRoutes(scope string) ModelRoutes {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if d, ok := s.aliases[scope]; ok {
		return d
	}
	return ModelRoutes{Routes: []ModelRoute{}}
}

func (s *Service) PersonalRoutes(userID uuid.UUID) []ModelRoute {
	if s == nil {
		return nil
	}
	return s.modelRoutes(userID.String()).Routes
}

func (s *Service) saveRoutes(ctx context.Context, a Actor, m RequestMeta, d ModelRoutes, platform bool) error {
	scope := a.ID.String()
	userID := &a.ID
	if platform {
		scope = templateScope
		userID = nil
	}
	raw, err := json.Marshal(d.Routes)
	if err != nil {
		return err
	}
	err = db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var res db.Result
		var err error
		if d.Version == 0 {
			res, err = tx.Exec(ctx, `INSERT INTO model_routes(scope_id,user_id,version,routes) VALUES($1,$2,1,$3) ON CONFLICT(scope_id) DO NOTHING`, scope, userID, string(raw))
		} else {
			res, err = tx.Exec(ctx, `UPDATE model_routes SET version=version+1,routes=$1 WHERE scope_id=$2 AND version=$3`, string(raw), scope, d.Version)
		}
		if err != nil {
			return err
		}
		if res.RowsAffected() != 1 {
			return apperr.VersionConflict()
		}
		return s.audit(ctx, tx, a, m, "model_routes.update", userID, map[string]any{"platform": platform, "count": len(d.Routes), "version": d.Version + 1})
	})
	if err == nil {
		s.reloadAfterWrite(ctx)
	}
	return err
}

func (h *Handler) ModelRoutes(r chi.Router) {
	m := r.With(auth.Require(authz.KeysOwn))
	m.Get("/model-routes", h.listModelRoutes)
	m.Put("/model-routes", h.saveModelRoutes(false))
}

func (h *Handler) listModelRoutes(w http.ResponseWriter, r *http.Request) {
	p := auth.PrincipalFrom(r.Context())
	templates := h.svc.modelRoutes(templateScope)
	if !p.Can(authz.RoutesManage) {
		templates.Routes = slices.DeleteFunc(slices.Clone(templates.Routes), func(r ModelRoute) bool { return !r.Enabled })
	}
	result := map[string]any{"personal": h.svc.modelRoutes(p.UserID.String()), "platform": templates, "models": h.preview.ModelRouteModels(p.UserID)}
	if p.Can(authz.RoutesManage) {
		result["platformModels"] = h.preview.ModelRouteModels(uuid.Nil)
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) saveModelRoutes(platform bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var d ModelRoutes
		if err := httpx.DecodeJSON(r, &d); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		a := actor(r)
		uid, scope := a.ID, a.ID.String()
		if platform {
			uid, scope = uuid.Nil, templateScope
		}
		for i := range d.Routes {
			d.Routes[i].Description = strings.TrimSpace(d.Routes[i].Description)
		}
		if err := d.validate(h.preview.ModelRouteModels(uid), h.svc.modelRoutes(scope)); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if err := h.svc.saveRoutes(r.Context(), a, meta(r), d, platform); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		d.Version++
		httpx.WriteJSON(w, http.StatusOK, d)
	}
}
