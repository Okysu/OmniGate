package billing

import (
	"maps"
	"testing"
)

func TestParseReportLines(t *testing.T) {
	facts := `{"使用天数":128,"Token 总量":"3.2 亿"}`
	got := parseReportLines("```json\n"+`{"persona":"深夜造梦师","days":"128 天里，你总会回来。","tokens":"3.2 亿个 Token，说了好多话。",
		"models":"你用了 99 个模型","hours":7,"peak":"<b>x</b>","partner":"  ","other":"x"}`+"\n```", facts)
	want := map[string]string{"persona": "深夜造梦师", "days": "128 天里，你总会回来。", "tokens": "3.2 亿个 Token，说了好多话。"}
	if !maps.Equal(got, want) {
		t.Fatalf("lines = %v", got)
	}
	if got := parseReportLines("抱歉，我不能", facts); len(got) != 0 {
		t.Fatalf("no JSON = %v", got)
	}
}
