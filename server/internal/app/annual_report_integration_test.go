package app_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAnnualReportPage(t *testing.T) {
	e := setupGateway(t)
	png := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	var picture, asked atomic.Value
	picture.Store(base64.StdEncoding.EncodeToString(png))
	var writes atomic.Int64
	fail := atomic.Bool{}
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var in struct {
			Messages []struct{ Role, Content string }
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		if strings.HasSuffix(r.URL.Path, "/images/generations") {
			fmt.Fprintf(w, `{"created":1,"data":[{"b64_json":%q}]}`, picture.Load())
			return
		}
		content := "ok"
		if len(in.Messages) == 2 {
			writes.Add(1)
			asked.Store(in.Messages[1].Content)
			if fail.Load() {
				http.Error(w, `{"error":{"message":"boom"}}`, 500)
				return
			}
			content = `{"persona":"测试员","days":"来过 1 天。","tokens":"用掉 999 亿。"}`
		}
		raw, _ := json.Marshal(content)
		fmt.Fprintf(w, `{"id":"c","object":"chat.completion","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":2}}`, raw)
	}))
	t.Cleanup(up.Close)
	e.channel(e.admin, map[string]any{"name": "report", "type": "openai", "baseUrl": up.URL + "/v1", "scope": "global", "models": models("m1")})

	list := e.mustDo(e.admin, "GET", "/api/admin/benefits/page-models", nil, 200)
	if fmt.Sprint(list["text"], list["image"]) != "[m1] [m1]" {
		t.Fatal(list)
	}
	e.mustDo(e.carol, "GET", "/api/admin/benefits/page-models", nil, 403)
	e.mustDo(e.carol, "POST", "/api/admin/benefits/images", map[string]any{"model": "m1", "prompt": "x"}, 403)
	e.mustDo(e.admin, "POST", "/api/admin/benefits/images", map[string]any{"model": "nope", "prompt": "x"}, 422)
	made := e.mustDo(e.admin, "POST", "/api/admin/benefits/images", map[string]any{"model": "m1", "prompt": "a tree", "size": "1536x1024"}, 200)
	cover := made["url"].(string)
	resp, err := http.Get(e.h.srv.URL + cover) // no session
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || resp.ContentLength != int64(len(png)) || !strings.Contains(resp.Header.Get("Cache-Control"), "immutable") {
		t.Fatalf("picture = %d %v", resp.StatusCode, resp.Header)
	}
	picture.Store(base64.StdEncoding.EncodeToString([]byte("<html><script>alert(1)</script></html>")))
	e.mustDo(e.admin, "POST", "/api/admin/benefits/images", map[string]any{"model": "m1", "prompt": "x"}, 409)
	if n := len(e.mustDo(e.admin, "GET", "/api/admin/benefits/images", nil, 200)["items"].([]any)); n != 1 {
		t.Fatalf("stored pictures = %d", n)
	}

	year := time.Now().UTC().Add(8 * time.Hour).Year()
	page := map[string]any{"layout": "report", "report": map[string]any{"year": year, "model": "m1"}, "title": "R", "summary": "", "cover": cover, "color": "#112233",
		"radius": 20, "gap": 20, "startsAt": nil, "endsAt": nil, "hideChildren": false, "blocks": []any{}}
	put := func(slug string, p map[string]any, status int) {
		t.Helper()
		e.mustDo(e.admin, "PUT", "/api/admin/benefits/pages/"+slug, map[string]any{"version": 0, "action": "publish", "page": p}, status)
	}
	put("r", page, 200)
	bad := map[string]any{}
	for k, v := range page {
		bad[k] = v
	}
	bad["layout"] = "featured"
	put("bad", bad, 422)
	bad["layout"], bad["cover"] = "report", "/api/public/benefit-images/../../admin"
	put("bad", bad, 422)

	words := func(status int) map[string]any {
		t.Helper()
		out, _ := e.mustDo(e.carol, "POST", "/api/benefits/pages/r/words", nil, status)["lines"].(map[string]any)
		return out
	}
	if len(words(200)) != 0 || writes.Load() != 0 {
		t.Fatal("wrote about a year without usage")
	}
	_, key := e.key(e.carol, map[string]any{"name": "secret-key-name"})
	r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m1","messages":[{"role":"user","content":"private question"}]}`))
	r.RemoteAddr = "127.0.0.1:1234"
	r.Header.Set("Authorization", "Bearer "+key)
	rec := httptest.NewRecorder()
	e.app.Handler().ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if err := e.app.FlushLogs(context.Background()); err != nil {
		t.Fatal(err)
	}
	rep := e.mustDo(e.carol, "GET", fmt.Sprint("/api/stats/report?year=", year), nil, 200)
	if rep["requests"].(float64) != 1 || rep["tokens"].(float64) != 12 || rep["activeDays"].(float64) != 1 {
		t.Fatal(rep)
	}
	e.mustDo(e.carol, "GET", "/api/stats/report?year=1999", nil, 422)

	fail.Store(true)
	if len(words(200)) != 0 {
		t.Fatal("lines from a failed call")
	}
	fail.Store(false)
	before := writes.Load()
	got := words(200)
	// The invented number is dropped; the rest is stored and not written again.
	if got["persona"] != "测试员" || got["days"] != "来过 1 天。" || got["tokens"] != nil {
		t.Fatalf("lines = %v", got)
	}
	if again := words(200); len(again) != 2 || writes.Load() != before+1 {
		t.Fatalf("written again: %v, %d calls", again, writes.Load())
	}
	for _, private := range []string{"private question", "secret-key-name", e.userID(e.carol), "carol"} {
		if strings.Contains(strings.ToLower(asked.Load().(string)), strings.ToLower(private)) {
			t.Fatalf("facts contain %q: %s", private, asked.Load())
		}
	}
	e.mustDo(e.carol, "POST", "/api/benefits/pages/none/words", nil, 404)
}
