package plugin

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func routeManifest(t *testing.T, routes string) *Manifest {
	t.Helper()
	src := `{"id":"acme.x","name":"X","version":"1.0.0","sdk":1,"extends":"openai.chat","entry":"src/index.ts",
	 "permissions":{"network":["$baseUrl"],"secrets":["apiKey"],"schedule":[]},"capabilities":{},"hooks":[],"uiContributions":[],"routes":` + routes + `}`
	var m Manifest
	if err := json.Unmarshal([]byte(src), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

const videoRoutes = `[
 {"base":"openai.chat"},
 {"base":"raw","method":"POST","path":"/v1/videos","upstreamPath":"/videos","model":"/model","stream":"never","text":["/prompt"],"usage":"perRequest","task":{"kind":"video","create":"/id"}},
 {"base":"raw","method":"GET","path":"/v1/videos/{id}","upstreamPath":"/videos/{id}","task":{"kind":"video","lookup":"id"}}]`

func TestValidateRoutes(t *testing.T) {
	errs := func(m *Manifest) string {
		var out []string
		for _, d := range m.validateRoutes() {
			if d.Severity != "warning" {
				out = append(out, d.Message)
			}
		}
		return strings.Join(out, "\n")
	}
	if s := errs(routeManifest(t, videoRoutes)); s != "" {
		t.Fatalf("valid routes rejected: %s", s)
	}
	raw := func(fields string) string {
		return `[{"base":"raw","method":"POST","path":"/v2/x","upstreamPath":"/x","model":"/model","stream":"never","text":[],"usage":"perRequest"` + fields + `}]`
	}
	for name, c := range map[string]struct{ routes, want string }{
		"reserved root":    {raw(`,"path":"/api/x"`), "保留"},
		"core route":       {raw(`,"path":"/v1/chat/completions"`), "重叠"},
		"core by param":    {raw(`,"path":"/v1/{x}"`), "重叠"},
		"param first":      {raw(`,"path":"/{a}/b"`), "不可用"},
		"one segment":      {raw(`,"path":"/foo"`), "不可用"},
		"dot segment":      {raw(`,"upstreamPath":"/a/../b"`), "upstreamPath"},
		"cookie":           {raw(`,"forwardHeaders":["Cookie"]`), "forwardHeaders"},
		"bad auth":         {raw(`,"auth":"header:Host"`), "auth"},
		"no usage":         {strings.Replace(raw(""), `,"usage":"perRequest"`, "", 1), "usage"},
		"no text":          {strings.Replace(raw(""), `,"text":[]`, "", 1), "text"},
		"unknown usage":    {raw(`,"usage":{"tokens":"/n"}`), "不受支持"},
		"unpaired task":    {raw(`,"task":{"kind":"video","create":"/id"}`), "成对"},
		"streaming create": {raw(`,"stream":"/stream","task":{"kind":"video","create":"/id"}`), "task.create"},
		"duplicate":        {strings.TrimSuffix(raw(""), "]") + "," + strings.TrimPrefix(raw(""), "["), "重复声明"},
		"ambiguous":        {strings.TrimSuffix(raw(`,"path":"/v2/{a}/x"`), "]") + "," + strings.TrimPrefix(raw(`,"path":"/v2/y/{b}"`), "["), "先后"},
		"native fields":    {`[{"base":"openai.chat","path":"/x/y"}]`, "只能设置"},
		"other base":       {`[{"base":"anthropic.messages"}]`, "必须设置 upstreamPath"},
		"empty":            {`[]`, "空列表"},
	} {
		got := errs(routeManifest(t, c.routes))
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestTemplates(t *testing.T) {
	p := func(s string) *Template {
		x, err := ParseTemplate(s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	g := p("/v1beta/models/{model}:generateContent")
	match := func(tpl *Template, path string) (map[string]string, bool) {
		segs, ok := SplitPath(path)
		if !ok {
			return nil, false
		}
		return tpl.Match(segs)
	}
	if m, ok := match(g, "/v1beta/models/gemini%2D3:generateContent"); !ok || m["model"] != "gemini-3" {
		t.Errorf("match = %v %v", m, ok)
	}
	for _, bad := range []string{"/v1beta/models/:generateContent", "/v1beta/models/a%2Fb:generateContent", "/v1beta/models/..:generateContent",
		"/v1beta/models/a%00:generateContent", "/v1beta/models/a:streamGenerateContent", "/v1beta/models/a:generateContent/", "/v1beta/models/%zz:generateContent"} {
		if m, ok := match(g, bad); ok {
			t.Errorf("%s matched %v", bad, m)
		}
	}
	if s, err := g.Expand(map[string]string{"model": "a b?c"}); err != nil || s != "/v1beta/models/a%20b%3Fc:generateContent" {
		t.Errorf("expand = %q %v", s, err)
	}
	if p("/v1/videos/list").Compare(p("/v1/videos/{id}")) <= 0 || p("/v1/videos/list").Ambiguous(p("/v1/videos/{id}")) {
		t.Error("a literal must win over a parameter")
	}
	if p("/v1/a/{x}").Shape() != p("/v1/a/{y}").Shape() {
		t.Error("parameter names are not part of the address")
	}
}

func TestDiffManifestRoutes(t *testing.T) {
	a := routeManifest(t, videoRoutes)
	if d := DiffManifests(a, routeManifest(t, videoRoutes)); d.NeedsApproval() || len(d.Added)+len(d.Removed) > 0 {
		t.Errorf("unchanged: %+v", d)
	}
	// Any field of a raw route: here only the usage declaration.
	if d := DiffManifests(a, routeManifest(t, strings.Replace(videoRoutes, `"perRequest"`, `{"output":"/n"}`, 1))); !d.NeedsApproval() || !slices.Equal(d.Added, []string{"route:POST /v1/videos → /videos"}) || len(d.Removed) > 0 {
		t.Errorf("usage change: %+v", d)
	}
	if d := DiffManifests(a, routeManifest(t, `[{"base":"openai.chat"}]`)); d.NeedsApproval() || len(d.Removed) != 2 {
		t.Errorf("removed routes: %+v", d)
	}
	if d := DiffManifests(a, routeManifest(t, strings.Replace(videoRoutes, `"base":"openai.chat"`, `"base":"openai.chat","auth":"x-api-key"`, 1))); !d.NeedsApproval() {
		t.Errorf("native auth change: %+v", d)
	}
}

func TestRouteConflict(t *testing.T) {
	c := func(routes string) *RawRoute {
		r, err := CompileRaw(routeManifest(t, routes).RawRoutes()[0])
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	a := c(videoRoutes)
	if s := Conflict(a, c(strings.NewReplacer(`"/videos"`, `"/other"`, `"perRequest"`, `{"output":"/n"}`, `["/prompt"]`, `["/input"]`).Replace(videoRoutes))); s != "" {
		t.Errorf("per-channel fields conflict: %s", s)
	}
	if s := Conflict(a, c(strings.Replace(videoRoutes, `"model":"/model"`, `"model":"/input/model"`, 1))); s == "" {
		t.Error("different model locations must conflict")
	}
}

// Every top-level address of the web app must be reserved.
func TestReservedRootsCoverWebRoutes(t *testing.T) {
	b, err := os.ReadFile("../../../web/src/router/index.ts")
	if err != nil {
		t.Skip("web sources not available")
	}
	for _, m := range regexp.MustCompile(`path: '/?([a-z][a-z.-]*)`).FindAllStringSubmatch(string(b), -1) {
		if !slices.Contains(reservedRoots, m[1]) {
			t.Errorf("web route /%s is not reserved", m[1])
		}
	}
}
