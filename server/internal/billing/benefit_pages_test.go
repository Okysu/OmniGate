package billing

import (
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"net/http/httptest"
	"omnigate/internal/identity"
	"strings"
	"testing"
	"time"
)

func TestBenefitPageLifecycle(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin := f.user(identity.RoleSystemAdmin)
	u := f.user(identity.RoleUser)
	router := chi.NewRouter()
	NewHandler(f.svc).PublicCampaignRoutes(router)
	public := func() string {
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/public/benefit-pages", nil))
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		return w.Body.String()
	}
	path := "/api/admin/benefits/pages/ny"
	page := benefitPage{Title: "January", Color: "#abc123", Blocks: []pageBlock{{Kind: "text", Show: "all", Columns: 1}}}
	body := map[string]any{"page": page, "action": "publish", "version": 0}
	if code, _ := h.do(u, identity.RoleUser, "PUT", path, body); code != 403 {
		t.Fatal(code)
	}
	save := func(version int, action string) {
		body["version"] = version
		body["action"] = action
		body["page"] = page
		if code, result := h.do(admin, identity.RoleSystemAdmin, "PUT", path, body); code != 200 {
			t.Fatal(code, result)
		}
	}
	save(0, "publish")
	if !strings.Contains(public(), "January") {
		t.Fatal(public())
	}
	if code, result := h.do(u, identity.RoleUser, "GET", "/api/benefits/pages/ny/progress", nil); code != 200 || result["recharge"] != "0" {
		t.Fatal(code, result)
	}
	_, codes := f.batch(BatchInput{Amount: amt("50"), Count: 1})
	if _, e := f.svc.Redeem(f.ctx, u, codes[0], RequestMeta{}); e != nil {
		t.Fatal(e)
	}
	plan := campaignPlan(t, f, 1, true)
	gift := newCampaign(t, f, Campaign{Stock: 1, RewardType: "subscription", PlanID: &plan.ID})
	if _, e := f.svc.ClaimCampaign(f.ctx, u, gift.ID, uuid.New(), 0, RequestMeta{}); e != nil {
		t.Fatal(e)
	}
	if code, result := h.do(u, identity.RoleUser, "GET", "/api/benefits/pages/ny/progress", nil); code != 200 || result["recharge"] != "50" || result["quota"].(map[string]any)[gift.ID.String()] != "10" {
		t.Fatal(code, result)
	}
	if code, result := h.do(f.user(identity.RoleUser), identity.RoleUser, "GET", "/api/benefits/pages/ny/progress", nil); code != 200 || result["recharge"] != "0" || len(result["quota"].(map[string]any)) != 0 {
		t.Fatal(code, result)
	}
	page.Title = "private"
	save(1, "save")
	if strings.Contains(public(), "private") || !strings.Contains(public(), "January") {
		t.Fatal(public())
	}
	if code, _ := h.do(admin, identity.RoleSystemAdmin, "PUT", path, body); code != 409 {
		t.Fatal(code)
	}
	future := time.Now().Add(time.Hour)
	page.Starts = &future
	save(2, "publish")
	if strings.Contains(public(), "private") {
		t.Fatal(public())
	}
	page.Starts = nil
	save(3, "offline")
	if strings.Contains(public(), "private") {
		t.Fatal(public())
	}
	if code, result := h.do(admin, identity.RoleSystemAdmin, "GET", path, nil); code != 200 || len(result["items"].([]any)) != 4 {
		t.Fatal(code, result)
	}
}

func TestBenefitPageFeatured(t *testing.T) {
	p := benefitPage{Title: "Featured", Color: "#123456", Layout: "featured", Banner: "winter", Focus: "right", Countdown: true, Cover: "https://example.org/bg.png", Blocks: []pageBlock{{Kind: "campaigns", Show: "all", Columns: 2, Display: "tiers", Icon: "coins", DefaultTab: true}}}
	if !p.valid() {
		t.Fatal("valid featured page rejected")
	}
	for _, v := range []*string{&p.Layout, &p.Banner, &p.Focus, &p.Cover, &p.Blocks[0].Display, &p.Blocks[0].Icon} {
		old := *v
		*v = "javascript:invalid"
		if p.valid() {
			t.Fatal("invalid option accepted", old)
		}
		*v = old
	}
}
