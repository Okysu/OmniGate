package control

import (
	"strings"
	"testing"
)

func TestParseVerdict(t *testing.T) {
	v, err := parseVerdict("```json\n{\"violation\":true,\"category\":\"Cyber\",\"confidence\":0.9,\"reason\":\"编写勒索软件\"}\n```")
	if err != nil || !v.Violation || v.Category != "cyber" || !v.bans(.8) || v.bans(.95) {
		t.Fatalf("verdict=%+v %v", v, err)
	}
	// Violation with category none is not actionable.
	v, err = parseVerdict(`{"violation":true,"category":"none","confidence":1,"reason":""}`)
	if err != nil || v.Violation || v.bans(0) {
		t.Fatalf("none verdict=%+v %v", v, err)
	}
	v, err = parseVerdict(`前缀 {"violation":false,"category":"jailbreak","confidence":0.2,"reason":"角色扮演"} 后缀`)
	if err != nil || v.Violation || v.Category != "none" {
		t.Fatalf("benign verdict=%+v %v", v, err)
	}
	for _, raw := range []string{``, `不是 JSON`, `{"violation":true}`, `{"violation":true,"category":"cyber","confidence":2}`, `{"violation":true,"category":"spam","confidence":0.9}`, `{"category":"cyber","confidence":0.9}`} {
		if _, err := parseVerdict(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

func TestReviewSystemAndRuleValidation(t *testing.T) {
	if s := reviewSystem(""); !strings.HasPrefix(s, DefaultReviewPrompt) || !strings.Contains(s, `"violation"`) {
		t.Fatal("default prompt or contract missing")
	}
	if s := reviewSystem("自定义"); !strings.HasPrefix(s, "自定义") || !strings.Contains(s, `"category"`) {
		t.Fatal("contract must follow custom prompt")
	}
	for _, benign := range []string{"角色扮演", "广告文案", "营销"} {
		if !strings.Contains(DefaultReviewPrompt, benign) {
			t.Fatalf("default prompt must exclude %s", benign)
		}
	}
	ok := Rule{Action: "review_ban", WindowSeconds: 3600, WindowHits: 3, ReviewThreshold: .8, ReviewModels: []string{"m"}}
	if !validEscalationRule(ok) {
		t.Fatal("valid rule rejected")
	}
	for _, bad := range []func(*Rule){
		func(r *Rule) { r.WindowSeconds = 59 }, func(r *Rule) { r.WindowHits = 0 }, func(r *Rule) { r.WindowHits = 51 },
		func(r *Rule) { r.ReviewThreshold = 0 }, func(r *Rule) { r.ReviewModels = nil }, func(r *Rule) { r.ReviewModels = []string{" "} },
	} {
		r := ok
		bad(&r)
		if validEscalationRule(r) {
			t.Fatalf("invalid rule accepted %+v", r)
		}
	}
	items := []reviewItem{{Excerpt: strings.Repeat("长", 3000)}}
	prepareEvidence(items, 1500)
	e := reviewEvidence(items, 60)
	if !strings.Contains(e, `"flaggedRequests":1`) || strings.Count(e, "长") > 1500 {
		t.Fatal("evidence not bounded")
	}
}
