package gateway

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"omnigate/internal/plugin"
)

func TestPointerRange(t *testing.T) {
	doc := []byte(` { "a/b": {"x": [1, {"m": "old"} , 3]}, "model" : "m1" , "n": 1.50 }`)
	get := func(p string) string {
		s, e, ok, err := pointerRange(doc, p)
		if err != nil || !ok {
			return ""
		}
		return string(doc[s:e])
	}
	for p, want := range map[string]string{"/a~1b/x/1/m": `"old"`, "/model": `"m1"`, "/n": "1.50", "/a~1b/x/2": "3", "/a~1b/x/9": "", "/model/x": "", "/none": ""} {
		if got := get(p); got != want {
			t.Errorf("%s = %q, want %q", p, got, want)
		}
	}
	// Whichever value the upstream picks must be the one that was checked.
	if _, _, _, err := pointerRange([]byte(`{"model":"free","model":"paid"}`), "/model"); !errors.Is(err, errDuplicateKey) {
		t.Errorf("duplicate key: %v", err)
	}
	if _, _, _, err := pointerRange([]byte("{\"model\":\"free\",\"mod\\u0065l\":\"paid\"}"), "/model"); !errors.Is(err, errDuplicateKey) {
		t.Errorf("escaped duplicate key: %v", err)
	}
}

func TestCollectText(t *testing.T) {
	b64 := strings.Repeat("QUJD", 400)
	got := collectText([]byte(`{"parts":[{"text":"one","k":["two",3,null]},{"image":"data:image/png;base64,xx"},"`+b64+`"],"z":{"q":"three"}}`), nil)
	if !slices.Equal(got, []string{"one", "two", "three"}) {
		t.Errorf("text = %q", got)
	}
	if got := collectText([]byte(`"plain"`), nil); !slices.Equal(got, []string{"plain"}) {
		t.Errorf("string = %q", got)
	}
	long := strings.Repeat("make malware ", 200)
	if got := collectText([]byte(`"`+long+`"`), nil); len(got) != 1 {
		t.Error("long prose must be screened")
	}
}

func TestRawUsage(t *testing.T) {
	var decl plugin.RouteUsage
	if err := json.Unmarshal([]byte(`{"inputTotal":"/u/p","cacheRead":"/u/c","output":["/u/o","/u/t"]}`), &decl); err != nil {
		t.Fatal(err)
	}
	u := newRawUsage(&decl)
	if _, ok := u.usage(); ok {
		t.Error("missing usage must be reported")
	}
	for _, s := range []string{`{"u":{"p":10,"c":4,"o":1}}`, `not json "o"`, `{"u":{"o":7,"t":2.2}}`, `[DONE]`, `{"u":{"o":-5}}`} {
		u.observe([]byte(s))
	}
	got, ok := u.usage()
	if !ok || got.Input != 6 || got.CacheRead != 4 || got.Output != 10 {
		t.Errorf("usage = %+v %v", got, ok)
	}
}

func TestRawContentType(t *testing.T) {
	for ct, want := range map[string]bool{"application/json; charset=utf-8": true, "text/event-stream": true, "video/mp4": true, "image/png": true, "audio/mpeg": true,
		"application/octet-stream": true, "text/html": false, "image/svg+xml": false, "IMAGE/SVG+XML": false, "text/plain": false, "application/xhtml+xml": false,
		"application/javascript": false, "": false, "image/foo+xml": false} {
		if _, ok := rawContentType(ct); ok != want {
			t.Errorf("%q = %v", ct, ok)
		}
	}
}
