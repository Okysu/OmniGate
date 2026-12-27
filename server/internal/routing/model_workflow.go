package routing

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// A workflow is a small, bounded DAG. Only model nodes may finish a turn.
// Branch targets are IDs, never model names supplied by classifier output.
type ModelWorkflow struct {
	Entry  string         `json:"entry"`
	Policy string         `json:"policy"`
	Nodes  []WorkflowNode `json:"nodes"`
}

type WorkflowNode struct {
	ID       string           `json:"id"`
	Name     string           `json:"name"`
	Kind     string           `json:"kind"`
	Model    string           `json:"model,omitempty"`
	Branches []WorkflowBranch `json:"branches,omitempty"`
	Fallback string           `json:"fallback,omitempty"`
}

type WorkflowBranch struct {
	Label string `json:"label,omitempty"`
	Match string `json:"match,omitempty"`
	Value string `json:"value,omitempty"`
	To    string `json:"to"`
}

const MaxClassifications = 3

func (b WorkflowBranch) validCondition() bool {
	if b.Label != "" {
		return false
	}
	switch b.Match {
	case "high", "tools":
		return b.Value == ""
	case "size":
		n, err := strconv.Atoi(b.Value)
		return err == nil && n > 0 && n <= 65536 && strconv.Itoa(n) == b.Value
	case "contains":
		return strings.TrimSpace(b.Value) != "" && utf8.RuneCountInString(b.Value) <= 128
	case "protocol":
		return b.Value == "openai.chat" || b.Value == "openai.responses" || b.Value == "anthropic.messages"
	}
	return false
}

func (g *ModelWorkflow) validate(models []string) string {
	if g == nil || (g.Policy != "sticky" && g.Policy != "dynamic") || len(g.Nodes) == 0 || len(g.Nodes) > 16 {
		return "请选择会话策略并配置 1 到 16 个节点"
	}
	nodes := make(map[string]WorkflowNode, len(g.Nodes))
	for _, n := range g.Nodes {
		if !aliasPattern.MatchString(n.ID) || nodes[n.ID].ID != "" || strings.TrimSpace(n.Name) == "" || utf8.RuneCountInString(n.Name) > 40 {
			return "节点 ID 重复或名称无效"
		}
		nodes[n.ID] = n
		if n.Kind == "classifier" || n.Kind == "model" {
			if !slices.Contains(models, n.Model) {
				return "请选择可用的实际模型"
			}
		} else if n.Kind != "condition" || n.Model != "" {
			return "节点类型或模型无效"
		}
		if n.Kind == "model" {
			if len(n.Branches) > 0 || n.Fallback != "" {
				return "执行模型不能再连接下一级"
			}
			continue
		}
		if len(n.Branches) < 1 || len(n.Branches) > 8 || n.Fallback == "" {
			return "每个判断节点需要 1 到 8 个分支和默认去向"
		}
		seen := map[string]bool{}
		for _, b := range n.Branches {
			if n.Kind == "classifier" {
				if b.Match != "" || b.Value != "" || strings.TrimSpace(b.Label) == "" || utf8.RuneCountInString(b.Label) > 240 {
					return "分类描述须为 1 到 240 字"
				}
			} else if !b.validCondition() {
				return "条件类型或参数无效"
			}
			key := b.Match + "\x00" + strings.TrimSpace(b.Label+b.Value)
			if seen[key] {
				return "同一节点的分支重复"
			}
			seen[key] = true
		}
	}
	// Memoize the longest paid path from each node, including shared subgraphs.
	depth := map[string]int{}
	var visit func(string) (int, string)
	visit = func(id string) (int, string) {
		n, ok := nodes[id]
		if !ok {
			return 0, "存在未连接的入口或分支"
		}
		if d, ok := depth[id]; ok {
			if d < 0 {
				return 0, "不能循环连接"
			}
			return d, ""
		}
		depth[id] = -1
		d := 0
		if n.Kind != "model" {
			for i := 0; i <= len(n.Branches); i++ {
				target := n.Fallback
				if i < len(n.Branches) {
					target = n.Branches[i].To
				}
				child, err := visit(target)
				if err != "" {
					return 0, err
				}
				d = max(d, child)
			}
			if n.Kind == "classifier" {
				d++
			}
		}
		depth[id] = d
		return d, ""
	}
	d, err := visit(g.Entry)
	if err != "" {
		return err
	}
	if len(depth) != len(g.Nodes) {
		return "有无法从入口到达的节点"
	}
	if d > MaxClassifications {
		return "单条路径最多调用 3 次分类模型"
	}
	return ""
}
