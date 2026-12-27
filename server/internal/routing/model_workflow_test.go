package routing

import (
	"strings"
	"testing"
)

func TestWorkflowValidation(t *testing.T) {
	makeGraph := func() *ModelWorkflow {
		return &ModelWorkflow{Entry: "start", Policy: "dynamic", Nodes: []WorkflowNode{
			{ID: "start", Name: "group", Kind: "condition", Branches: []WorkflowBranch{{Match: "contains", Value: "test", To: "judge"}}, Fallback: "exec"},
			{ID: "judge", Name: "difficulty", Kind: "classifier", Model: "a", Branches: []WorkflowBranch{{Label: "hard", To: "exec"}}, Fallback: "exec"},
			{ID: "exec", Name: "execute", Kind: "model", Model: "b"},
		}}
	}
	models := []string{"a", "b"}
	if err := makeGraph().validate(models); err != "" {
		t.Fatal(err)
	}
	for name, edit := range map[string]func(*ModelWorkflow){
		"cycle":             func(g *ModelWorkflow) { g.Nodes[1].Fallback = "start" },
		"self":              func(g *ModelWorkflow) { g.Nodes[1].Branches[0].To = "judge" },
		"bad ref":           func(g *ModelWorkflow) { g.Nodes[0].Fallback = "oops" },
		"disconnected":      func(g *ModelWorkflow) { g.Entry = "judge" },
		"duplicate":         func(g *ModelWorkflow) { g.Nodes[2].ID = "start" },
		"classifier alias":  func(g *ModelWorkflow) { g.Nodes[1].Model = "auto" },
		"private terminal":  func(g *ModelWorkflow) { g.Nodes[2].Model = "hidden" },
		"no choices":        func(g *ModelWorkflow) { g.Nodes[1].Branches = nil },
		"long choice":       func(g *ModelWorkflow) { g.Nodes[1].Branches[0].Label = strings.Repeat("字", 241) },
		"bad condition":     func(g *ModelWorkflow) { g.Nodes[0].Branches[0].Match = "script" },
		"terminal fallback": func(g *ModelWorkflow) { g.Nodes[2].Fallback = "start" },
		"too deep": func(g *ModelWorkflow) {
			for _, id := range []string{"third", "second", "first"} {
				g.Nodes = append(g.Nodes, WorkflowNode{ID: id, Name: id, Kind: "classifier", Model: "a", Branches: []WorkflowBranch{{Label: "yes", To: "exec"}}, Fallback: g.Entry})
				g.Entry = id
			}
		},
	} {
		g := makeGraph()
		edit(g)
		if g.validate(models) == "" {
			t.Errorf("accepted %s", name)
		}
	}
	var g *ModelWorkflow
	if g.validate(models) == "" {
		t.Fatal("nil")
	}
	saved := ModelRoutes{Routes: []ModelRoute{{Alias: "auto", Mode: "workflow", Workflow: makeGraph()}}}
	edited := ModelRoutes{Routes: []ModelRoute{{Alias: "auto", Mode: "workflow", Workflow: makeGraph()}}}
	if err := edited.validate(nil, saved); err != nil {
		t.Fatal(err)
	}
	edited.Routes[0].Workflow.Nodes[1].Model = "new"
	if err := edited.validate(nil, saved); err == nil {
		t.Fatal("changed hidden model")
	}
}
