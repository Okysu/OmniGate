package routing

import "testing"

func TestModelRouteValidation(t *testing.T) {
	good := ModelRoute{Alias: "auto", Mode: "sticky", Primary: "a", Advanced: "b", HighReasoning: true, Enabled: true}
	existing := ModelRoutes{Version: 1, Routes: []ModelRoute{good}}
	if err := existing.validate([]string{"a", "b"}, ModelRoutes{}); err != nil {
		t.Fatal(err)
	}
	if err := existing.validate([]string{"a"}, existing); err != nil {
		t.Fatal("retired target blocked unrelated edits")
	}
	for _, edit := range []func(*ModelRoute){
		func(r *ModelRoute) { r.Alias = "a" },
		func(r *ModelRoute) { r.Alias = "model/path" },
		func(r *ModelRoute) { r.Advanced = "auto" },
		func(r *ModelRoute) { r.Advanced = "a" },
		func(r *ModelRoute) { r.Mode = "unknown" },
		func(r *ModelRoute) { r.Mode = "priority" },
		func(r *ModelRoute) { r.HighReasoning = false },
		func(r *ModelRoute) { r.ThresholdKiB = 65537 },
	} {
		c := good
		edit(&c)
		if (ModelRoutes{Routes: []ModelRoute{c}}).validate([]string{"a", "b"}, ModelRoutes{}) == nil {
			t.Errorf("accepted %+v", c)
		}
	}
	if (ModelRoutes{Routes: []ModelRoute{good, good}}).validate([]string{"a", "b"}, existing) == nil {
		t.Fatal("duplicate alias")
	}
}
