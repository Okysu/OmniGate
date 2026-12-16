package plugin

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"testing"

	"omnigate/internal/plugin/engine"
)

func TestEdgeTransformRejectsUnknown(t *testing.T) {
	if _, err := EdgeTransform(engine.New(engine.Config{}, slog.Default()), "unreviewed"); err == nil {
		t.Fatal("unreviewed transform accepted")
	}
}
func TestEdgeOpenDesign(t *testing.T) {
	raw, err := os.ReadFile("../../../private-plugins/community.opendesign/src/index.ts")
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("optional OpenDesign sources not installed")
	}
	if err != nil {
		t.Fatal(err)
	}
	bundle, d := Compile(map[string]string{"src/index.ts": string(raw)}, "src/index.ts")
	if bundle == "" {
		t.Fatal(d)
	}
	e := engine.New(engine.Config{}, slog.Default())
	p, err := EdgeTransform(e, bundle)
	if err != nil {
		t.Fatal(err)
	}
	req := UpstreamRequest{Dialect: "openai.responses", Path: "/responses", Headers: map[string]string{}, Body: json.RawMessage(`{"model":"local","input":"keep me"}`)}
	out, err := p.RunHooks(t.Context(), ChannelEnv{}, req)
	if err != nil || out.Path != req.Path {
		t.Fatal(err)
	}
	var fields map[string]string
	if json.Unmarshal(out.Body, &fields) != nil || fields["input"] != "keep me" {
		t.Fatal("changed model input")
	}
	req.Dialect = "openai.chat"
	if _, err = p.RunHooks(t.Context(), ChannelEnv{}, req); err == nil {
		t.Fatal("dialect guard bypassed")
	}
}
