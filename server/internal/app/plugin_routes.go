package app

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/channel"
	"omnigate/internal/gateway"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/pricing"
)

// Route list for administrators (docs/contracts/plugin-routes.md §9).

const routesDisabled = "disabled" // gateway.pluginRoutesEnabled is off

type gatewayRoute struct {
	Method    string          `json:"method"`
	Path      string          `json:"path"`
	Source    string          `json:"source"` // core | plugin
	Providers []routeProvider `json:"providers"`
}

type routeProvider struct {
	ChannelID     uuid.UUID `json:"channelId"`
	ChannelName   string    `json:"channelName"`
	PluginID      uuid.UUID `json:"pluginId"`
	PluginName    string    `json:"pluginName"`
	PluginVersion string    `json:"pluginVersion"`
	// UpstreamPath is this provider's own upstream address.
	UpstreamPath string `json:"upstreamPath"`
	Active       bool   `json:"active"`
	Reason       string `json:"reason,omitempty"` // disabled | not_platform | conflict
	// UnpricedModels are billed per request but have no per-request price:
	// their requests are free.
	UnpricedModels []string `json:"unpricedModels,omitempty"`
}

// coreRoutes lists the registered data-plane routes.
func coreRoutes(r chi.Routes) []gatewayRoute {
	var out []gatewayRoute
	_ = chi.Walk(r, func(method, path string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(path, "/v1/") || strings.HasPrefix(path, "/dashboard/") {
			out = append(out, gatewayRoute{Method: method, Path: path, Source: "core", Providers: []routeProvider{}})
		}
		return nil
	})
	return out
}

func (a *App) gatewayRoutes(r chi.Router) {
	r.With(auth.Require(authz.SettingsRead)).Get("/gateway/routes", a.listRoutes)
	r.With(auth.Require(authz.SettingsRead)).Post("/gateway/routes/dry-run", a.dryRunRoute)
}

// dryRunRoute shows what the gateway would send upstream for a request
// (docs/contracts/plugin-route-handlers.md §6).
func (a *App) dryRunRoute(w http.ResponseWriter, r *http.Request) {
	var in gateway.DryRunRequest
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := auth.PrincipalFrom(r.Context())
	out, err := a.gw.DryRun(r.Context(), p.UserID, p.Role, in)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (a *App) listRoutes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	enabled := a.r5.settings.PluginRoutesEnabled(ctx)
	byKey := map[string]int{}
	items := slices.Clone(a.coreRoutes)
	for _, info := range a.registry.Routes().Infos() {
		i, ok := byKey[info.Route.Key()]
		if !ok {
			i = len(items)
			byKey[info.Route.Key()] = i
			items = append(items, gatewayRoute{Method: info.Route.Method, Path: info.Route.Path, Source: "plugin"})
		}
		pl := info.RT.Plugin
		p := routeProvider{ChannelID: info.RT.ID, ChannelName: info.RT.Name, PluginID: pl.PluginID, PluginName: pl.Key,
			PluginVersion: pl.Version, UpstreamPath: info.Route.UpstreamPath, Reason: info.Reason}
		if p.Reason == "" && !enabled {
			p.Reason = routesDisabled
		}
		p.Active = p.Reason == ""
		var err error
		if p.UnpricedModels, err = a.unpriced(ctx, info); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		items[i].Providers = append(items[i].Providers, p)
	}
	slices.SortStableFunc(items, func(x, y gatewayRoute) int {
		if c := strings.Compare(x.Path, y.Path); c != 0 {
			return c
		}
		return strings.Compare(x.Method, y.Method)
	})
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"pluginRoutesEnabled": enabled, "items": items})
}

func (a *App) unpriced(ctx context.Context, info channel.RouteInfo) ([]string, error) {
	if u := info.Route.Usage; u == nil || !u.PerRequest || info.Reason == channel.RouteNotPlatform {
		return nil, nil
	}
	models := info.RT.ModelNames()
	if m := info.Route.FixedModel(); m != "" {
		if !slices.Contains(models, m) {
			return nil, nil
		}
		models = []string{m}
	}
	slices.Sort(models)
	var out []string
	for _, m := range models {
		price, err := a.prices.Lookup(ctx, pricing.KindSell, m, nil, time.Now())
		if err != nil {
			return nil, err
		}
		if price == nil || price.PerRequest == 0 {
			out = append(out, m)
		}
	}
	return out, nil
}

// pruneTasks deletes the owners of expired asynchronous tasks (daily).
func (a *App) pruneTasks(ctx context.Context, now time.Time) {
	if err := a.tasks.Prune(ctx, now); err != nil && ctx.Err() == nil {
		a.log.Error("plugin task cleanup failed", "err", err)
	}
}
