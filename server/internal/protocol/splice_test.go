package protocol

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestEditMembers(t *testing.T) {
	set := memberEdit{"model", []byte(`"up"`)}
	for _, tc := range []struct {
		in, want string
		edits    []memberEdit
	}{
		{`{"z":1,"model":"a","b":{"model":"x"}}`, `{"z":1,"model":"up","b":{"model":"x"}}`, []memberEdit{set}},
		{" {\n  \"z\" : \"\\u00e9<\" ,\n  \"model\" : \"a\"\n} ", " {\n  \"z\" : \"\\u00e9<\" ,\n  \"model\" : \"up\"\n} ", []memberEdit{set}},
		{`{}`, `{"model":"up"}`, []memberEdit{set}},
		{`{"a":[1,"]}"]}`, `{"model":"up","a":[1,"]}"]}`, []memberEdit{set}},
		{`{"mod\u0065l":"a","s":"\\"}`, `{"mod\u0065l":"up","s":"\\"}`, []memberEdit{set}},
		{`{"a":1,"b":2,"c":3}`, `{"b":2,"c":3}`, []memberEdit{{name: "a"}}},
		{`{"a":1,"b":2,"c":3}`, `{"a":1,"c":3}`, []memberEdit{{name: "b"}}},
		{`{"a":1,"b":2,"c":3}`, `{"a":1,"b":2}`, []memberEdit{{name: "c"}}},
		{`{"a":1}`, `{}`, []memberEdit{{name: "a"}, {name: "x"}}},
		{`{"a":-1.5e3,"model":null}`, `{"a":-1.5e3,"model":"up"}`, []memberEdit{set}},
	} {
		out, ok := editMembers([]byte(tc.in), tc.edits...)
		if !ok || string(out) != tc.want {
			t.Errorf("%s: got %s %v, want %s", tc.in, out, ok, tc.want)
		}
	}
	if _, ok := editMembers([]byte(`{"a":1,"\u0061":2}`), set); ok {
		t.Error("duplicate names must be re-encoded")
	}
	if out, err := setMembers([]byte(`{"model":"a","model":"b"}`), set); err != nil || string(out) != `{"model":"up"}` {
		t.Errorf("duplicates: %s %v", out, err)
	}
	for _, bad := range []string{`[1]`, `null`, `{"a":1`, `{"a":1}x`, `7`, ``} {
		if out, err := setMembers([]byte(bad), set); err == nil {
			t.Errorf("%q accepted: %s", bad, out)
		}
	}
}

// Splicing must mean the same as decoding, editing and re-encoding.
func FuzzEditMembers(f *testing.F) {
	for _, s := range []string{`{"model":"a","x":[{"y":"\"}"}]}`, "{\t\"a\":\"\\\\\",\"b\":{}}", `{"":0}`, `{"a":"\u2028"}`} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, b []byte) {
		var want map[string]any
		if json.Unmarshal(b, &want) != nil || want == nil {
			return
		}
		out, ok := editMembers(b, memberEdit{"model", []byte(`"up"`)}, memberEdit{name: "x"})
		if !ok {
			return
		}
		want["model"] = "up"
		delete(want, "x")
		var got map[string]any
		if err := json.Unmarshal(out, &got); err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%q -> %q (%v)", b, out, err)
		}
	})
}

func BenchmarkRewriteForPassthrough(b *testing.B) {
	body := []byte(`{"messages":[{"role":"user","content":"` + strings.Repeat("hello world ", 20000) + `"}],"model":"m","stream":true}`)
	b.SetBytes(int64(len(body)))
	b.ReportAllocs()
	for b.Loop() {
		if _, err := RewriteForPassthrough(Anthropic, body, "up", true); err != nil {
			b.Fatal(err)
		}
	}
}

func TestSSEPending(t *testing.T) {
	r := NewSSEReader(strings.NewReader("data: 1\n\ndata: 2\r\n\r\ndata: 3\n\n\n"))
	if r.Pending() {
		t.Fatal("nothing was read yet")
	}
	for i, want := range []bool{true, true, false} {
		if _, err := r.Next(); err != nil {
			t.Fatal(err)
		}
		if got := r.Pending(); got != want {
			t.Errorf("after event %d: pending %v", i+1, got)
		}
	}
}

func TestAddCacheControl(t *testing.T) {
	chat := `{"model":"m","messages":[{"role":"system","content":"sys"},{"role":"user","content":"one"},{"role":"assistant","content":"two"},{"role":"user","content":"three"},{"role":"assistant","content":"four"},{"role":"user","content":"five"}],"tools":[{"type":"function","function":{"name":"f","parameters":{"type":"object"}}}]}`
	body, _, err := ConvertRequest(OpenAIChat, Anthropic, []byte(chat), "up", "max_tokens", 0)
	if err != nil {
		t.Fatal(err)
	}
	out := AddCacheControl(body)
	if n := bytes.Count(out, []byte(`"cache_control"`)); n != 3 {
		t.Fatalf("%d breakpoints: %s", n, out)
	}
	var req AnthropicRequest
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatal(err)
	}
	marked := func(raw json.RawMessage) bool { return bytes.Contains(raw, []byte("cache_control")) }
	if !marked(req.System) || marked(req.Messages[0].Content) || !marked(req.Messages[2].Content) || !marked(req.Messages[4].Content) {
		t.Errorf("wrong places: %s", out)
	}
	// Without a system prompt the tools are the stable prefix.
	out = AddCacheControl([]byte(`{"tools":[{"name":"a"},{"name":"b"}],"messages":[{"role":"user","content":[{"type":"text","text":"x"},{"type":"text","text":""}]}]}`))
	if want := `{"tools":[{"name":"a"},{"cache_control":{"type":"ephemeral"},"name":"b"}],"messages":[{"role":"user","content":[{"cache_control":{"type":"ephemeral"},"type":"text","text":"x"},{"type":"text","text":""}]}]}`; string(out) != want {
		t.Errorf("tools: %s", out)
	}
	if in := `{"messages":[]}`; string(AddCacheControl([]byte(in))) != in {
		t.Error("nothing to mark must leave the body alone")
	}
}
