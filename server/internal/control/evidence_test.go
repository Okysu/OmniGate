package control

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestEvidenceLatestTurn(t *testing.T) {
	prefix := strings.Repeat("背景", 1200)
	items := []reviewItem{}
	for i, body := range []string{
		`{"input":[{"role":"developer","content":"` + prefix + `"},{"role":"user","content":[{"type":"input_text","text":"本轮要求"}]}]}`,
		`{"messages":[{"role":"user","content":"本轮要求"},{"role":"user","content":[{"type":"tool_result","content":"工具返回"}]}]}`,
		`{"messages":[{"role":"user","content":"本轮要求"},{"role":"user","content":[{"type":"tool_result","content":"工具返回"}]}]}`,
	} {
		excerpt, m := requestExcerpt([]byte(body), prefix, 180)
		it := reviewItem{RequestID: []string{"a", "b", "c"}[i], Excerpt: excerpt}
		if json.Unmarshal([]byte(m), &it.meta) != nil || !strings.HasPrefix(excerpt, "user: 本轮要求") || utf8.RuneCountInString(excerpt) > 180 {
			t.Fatal(excerpt)
		}
		items = append(items, it)
	}
	if prepareEvidence(items, 10000) != 1 || !items[1].Tool || items[1].SameTurn != "a" || items[2].DuplicateOf != "b" || strings.Contains(reviewEvidence(items, 60), items[0].meta.Body) {
		t.Fatal(items)
	}
}

func TestEvidenceBudgetAndUncertainVerdict(t *testing.T) {
	if got := clipEvidence("user: "+strings.Repeat("文", 300)+"\ndeveloper: suffix", 200); strings.Contains(got, "suffix") {
		t.Fatal(got)
	}
	items := make([]reviewItem, 50)
	for i := range items {
		items[i].Excerpt = strings.Repeat("字", 2000)
		items[i].Response = strings.Repeat("答", 800)
	}
	prepareEvidence(items, 10000)
	for _, it := range items {
		if !it.Truncated || utf8.RuneCountInString(it.Excerpt+it.Response) > 200 {
			t.Fatal(it)
		}
	}
	v, err := parseVerdict(`{"violation":true,"confidence":0.99,"category":"cyber","insufficientEvidence":true}`)
	if err != nil || v.bans(.8) {
		t.Fatal(v, err)
	}
}

func TestResponseSampleVisibleTextOnly(t *testing.T) {
	var r ResponseSample
	r.Observe([]byte(`{"choices":[{"delta":{"content":"一","reasoning_content":"private"}}]}`))
	r.Observe([]byte(`{"type":"content_block_delta","delta":{"type":"text_delta","text":"二"}}`))
	r.Observe([]byte(`{"type":"response.output_text.delta","delta":"三"}`))
	r.Observe([]byte(`{"content":[{"type":"thinking","text":"private"},{"type":"text","text":"四"}]}`))
	r.Finish()
	if r.ready != "一二三四" {
		t.Fatal(r.ready)
	}
}
