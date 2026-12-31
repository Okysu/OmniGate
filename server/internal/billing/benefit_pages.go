package billing

import (
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"omnigate/internal/apperr"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/subscription"
)

type pageBlock struct {
	Display    string   `json:"display,omitempty"`
	Icon       string   `json:"icon,omitempty"`
	DefaultTab bool     `json:"defaultTab,omitempty"`
	Kind       string   `json:"kind"`
	Title      string   `json:"title"`
	Text       string   `json:"text"`
	Show       string   `json:"show"`
	IDs        []string `json:"ids"`
	Target     string   `json:"target"`
	Columns    int      `json:"columns"`
	Tabs       bool     `json:"tabs"`
}
type benefitPage struct {
	Report    *pageReport `json:"report,omitempty"`
	Layout    string      `json:"layout,omitempty"`
	Badge     string      `json:"badge,omitempty"`
	Banner    string      `json:"banner,omitempty"`
	Focus     string      `json:"focus,omitempty"`
	Countdown bool        `json:"countdown,omitempty"`
	Title     string      `json:"title"`
	Summary   string      `json:"summary"`
	Cover     string      `json:"cover"`
	Color     string      `json:"color"`
	Radius    int         `json:"radius"`
	Gap       int         `json:"gap"`
	Starts    *time.Time  `json:"startsAt"`
	Ends      *time.Time  `json:"endsAt"`
	Hide      bool        `json:"hideChildren"`
	Blocks    []pageBlock `json:"blocks"`
}
type pageRecord struct {
	Slug    string      `json:"slug"`
	Version int         `json:"version"`
	Live    int         `json:"live"`
	Saved   string      `json:"savedAt"`
	Page    benefitPage `json:"page"`
}

var pageSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)
var pageBanners = []string{"", "plain", "winter", "dawn", "spring", "steps", "stars", "gift"}
var pageColor = regexp.MustCompile(`^#[a-fA-F0-9]{6}$`)

func (p benefitPage) visible(now time.Time) bool {
	return (p.Starts == nil || !now.Before(*p.Starts)) && (p.Ends == nil || now.Before(*p.Ends))
}
func (p benefitPage) valid() bool {
	if strings.TrimSpace(p.Title) == "" || len(p.Title) > 240 || !pageColor.MatchString(p.Color) || p.Gap < 0 || p.Gap > 64 || p.Radius < 0 || p.Radius > 48 || len(p.Blocks) == 0 && p.Report == nil || len(p.Blocks) > 60 || p.Starts != nil && p.Ends != nil && !p.Ends.After(*p.Starts) {
		return false
	}
	if (p.Layout != "" && p.Layout != "classic" && p.Layout != "featured" && p.Layout != "report") || (p.Layout == "report") != (p.Report != nil) || len(p.Badge) > 120 ||
		!slices.Contains(pageBanners, p.Banner) ||
		(p.Focus != "" && p.Focus != "center" && p.Focus != "left" && p.Focus != "right") {
		return false
	}
	if p.Report != nil && (p.Report.Year < 2020 || p.Report.Year > 2100 || len(p.Report.Model) > 200) {
		return false
	}
	if p.Cover != "" && !pageImage.MatchString(p.Cover) {
		u, e := url.Parse(p.Cover)
		if e != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return false
		}
	}
	for _, b := range p.Blocks {
		if b.Columns < 1 || b.Columns > 3 || len(b.IDs) > 100 {
			return false
		}
		switch b.Display {
		case "", "auto", "tiers", "choices":
		default:
			return false
		}
		switch b.Icon {
		case "", "gift", "tree", "coins", "flame", "orbit", "star":
		default:
			return false
		}
		switch b.Kind {
		case "text", "stats", "timer", "campaigns", "table", "faq", "button", "plans", "progress", "rebates":
		default:
			return false
		}
		switch b.Show {
		case "all", "guest", "member", "claimed", "eligible", "unclaimed", "paid":
		default:
			return false
		}
	}
	return true
}
func (h *Handler) savePage(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Version int         `json:"version"`
		Action  string      `json:"action"`
		Page    benefitPage `json:"page"`
	}
	slug := chi.URLParam(r, "slug")
	if e := httpx.DecodeJSON(r, &in); e != nil {
		httpx.WriteError(w, r, e)
		return
	}
	body, _ := json.Marshal(in.Page)
	if !pageSlug.MatchString(slug) || !in.Page.valid() || len(body) > 256*1024 || in.Version < 0 || (in.Action != "save" && in.Action != "publish" && in.Action != "offline") {
		httpx.WriteError(w, r, apperr.Validation("请检查专题地址、标题、封面、区块和展示时间", nil))
		return
	}
	ctx := r.Context()
	out := pageRecord{Slug: slug, Version: in.Version + 1, Page: in.Page, Saved: h.svc.now().UTC().Format(time.RFC3339)}
	err := db.InTx(ctx, h.svc.pool, func(tx db.Tx) error {
		if in.Version == 0 {
			if _, e := tx.Exec(ctx, "INSERT INTO benefit_pages(slug,version) VALUES($1,0)", slug); e != nil {
				if db.IsUniqueViolation(e) {
					return apperr.VersionConflict()
				}
				return e
			}
		}
		var old int
		if e := tx.QueryRow(ctx, "SELECT version,live_version FROM benefit_pages WHERE slug=$1 FOR UPDATE", slug).Scan(&old, &out.Live); e != nil {
			return e
		}
		if old != in.Version {
			return apperr.VersionConflict()
		}
		switch in.Action {
		case "publish":
			out.Live = out.Version
		case "offline":
			out.Live = 0
		}
		if _, e := tx.Exec(ctx, "INSERT INTO benefit_page_versions(slug,version,body,author,saved_at) VALUES($1,$2,$3,$4,$5)", slug, out.Version, string(body), actor(r).ID.String(), out.Saved); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, "UPDATE benefit_pages SET version=$2, live_version=$3 WHERE slug=$1", slug, out.Version, out.Live)
		return e
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, out)
}

const pageSelect = "SELECT p.slug,v.version,p.live_version,v.saved_at,v.body FROM benefit_pages p JOIN benefit_page_versions v ON v.slug=p.slug "

func (h *Handler) adminPages(w http.ResponseWriter, r *http.Request) { h.listPages(w, r, false, "") }
func (h *Handler) pageHistory(w http.ResponseWriter, r *http.Request) {
	h.listPages(w, r, false, chi.URLParam(r, "slug"))
}
func (h *Handler) publicPages(w http.ResponseWriter, r *http.Request) { h.listPages(w, r, true, "") }
func (h *Handler) listPages(w http.ResponseWriter, r *http.Request, public bool, slug string) {
	where := "WHERE v.version=p.version"
	var args []any
	if public {
		where = "WHERE v.version=p.live_version"
	} else if slug != "" {
		where = "WHERE p.slug=$1"
		args = append(args, slug)
	}
	rows, e := h.svc.pool.Query(r.Context(), pageSelect+where+" ORDER BY v.saved_at DESC,v.version DESC", args...)
	if e != nil {
		httpx.WriteError(w, r, e)
		return
	}
	defer rows.Close()
	items := []pageRecord{}
	now := h.svc.now()
	for rows.Next() {
		var item pageRecord
		var raw string
		if e = rows.Scan(&item.Slug, &item.Version, &item.Live, &item.Saved, &raw); e == nil {
			e = json.Unmarshal([]byte(raw), &item.Page)
		}
		if e != nil {
			httpx.WriteError(w, r, e)
			return
		}
		if !public || item.Page.visible(now) {
			items = append(items, item)
		}
	}
	if e = rows.Err(); e != nil {
		httpx.WriteError(w, r, e)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}

// Only the authenticated person's real recharges and granted
// lifetime quota are counted. Page content never determines entitlement.
func (h *Handler) pageProgress(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := actor(r).ID
	var raw string
	var p benefitPage
	err := h.svc.pool.QueryRow(ctx, pageSelectBody, chi.URLParam(r, "slug")).Scan(&raw)
	if err != nil && !db.IsNoRows(err) {
		httpx.WriteError(w, r, err)
		return
	}
	if err != nil || json.Unmarshal([]byte(raw), &p) != nil || !p.visible(h.svc.now()) {
		httpx.WriteError(w, r, apperr.NotFound("专题"))
		return
	}
	var paid bool
	start := time.Unix(0, 0)
	if p.Starts != nil {
		start = *p.Starts
	}
	if err = h.svc.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM plan_purchases WHERE user_id=$1 AND price_nano>0)`, uid).Scan(&paid); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	list, err := recharges(ctx, h.svc.pool, uid)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// The page shows the person's recharges in all of their workspaces.
	var recharged money.Amount
	now := h.svc.now()
	for _, item := range list {
		if item.at.Before(start) || item.at.After(now) {
			continue
		}
		if recharged, err = recharged.Add(item.amount); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	rows, e := h.svc.pool.Query(ctx, `SELECT c.campaign_id,s.rules FROM benefit_claims c JOIN subscriptions s ON s.id=c.subscription_id WHERE c.user_id IN `+identity.WorkspaceIDs("$1"), uid)
	if e != nil {
		httpx.WriteError(w, r, e)
		return
	}
	defer rows.Close()
	amounts := map[string]money.Amount{}
	for rows.Next() {
		var id, body string
		var rules []subscription.Rule
		if e = rows.Scan(&id, &body); e == nil {
			e = json.Unmarshal([]byte(body), &rules)
		}
		if e != nil {
			httpx.WriteError(w, r, e)
			return
		}
		for _, rule := range rules {
			if rule.Window.Kind == "lifetime" && rule.Meter == "charge" {
				v, e := money.Parse(rule.Limit)
				if e == nil {
					amounts[id], e = amounts[id].Add(v)
				}
				if e != nil {
					httpx.WriteError(w, r, e)
					return
				}
			}
		}
	}
	if e = rows.Err(); e != nil {
		httpx.WriteError(w, r, e)
		return
	}
	quota := map[string]string{}
	for k, v := range amounts {
		quota[k] = v.String()
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteJSON(w, 200, map[string]any{"paid": paid, "recharge": recharged.String(), "quota": quota})
}

const pageSelectBody = "SELECT v.body FROM benefit_pages p JOIN benefit_page_versions v ON v.slug=p.slug AND v.version=p.live_version WHERE p.slug=$1"
