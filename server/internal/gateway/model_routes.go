package gateway

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/tidwall/gjson"

	"omnigate/internal/affinity"
	"omnigate/internal/channel"
	"omnigate/internal/keys"
	"omnigate/internal/protocol"
	"omnigate/internal/routing"
)

// The console can only select actual, visible targets. Nil is the public
// catalog for platform templates, never the administrator's private channels.
func (g *Gateway) ModelRouteModels(uid uuid.UUID) []string {
	out := []string{}
	for m := range g.reg.Models(uid, nil) {
		for _, rt := range g.reg.Candidates(uid, m, nil) {
			if rt.Supports(protocol.OpenAIChat) || rt.Supports(protocol.OpenAIResponses) || rt.Supports(protocol.Anthropic) {
				out = append(out, m)
				break
			}
		}
	}
	slices.Sort(out)
	return out
}

func (g *Gateway) appendModelAliases(names []string, a *keys.Auth, visible map[string]int) []string {
	routes := g.opts.Routes.PersonalRoutes(a.UserID)
	if len(routes) == 0 {
		return names
	}
	all := g.reg.Models(a.UserID, nil)
	can := func(m string) bool { return m != "" && visible[m] > 0 && a.Key.Policy.AllowsModel(m) }
	for _, cfg := range routes {
		visible := can(cfg.Primary) || can(cfg.Advanced)
		if cfg.Mode == "workflow" {
			visible = workflowAllowed(cfg.Workflow, can)
		}
		if cfg.Enabled && all[cfg.Alias] == 0 && visible {
			names = append(names, cfg.Alias)
		}
	}
	return names
}

type modelChoice struct {
	key                [32]byte
	scope, responseKey [32]byte
	root               uuid.UUID
	previous, selected uuid.UUID
	mode               string
	pinned, advanced   bool
}

// A separate bounded LRU reuses the channel affinity store's sliding expiry.
// Store opaque model ids only. Identity includes the signed-in key's owner,
// the key, the dialect and the rule definition (not just its display alias).
func modelIdentity(name string) uuid.UUID {
	digest := sha256.Sum256([]byte(name))
	return uuid.UUID(digest[:16])
}

// Unlike an account id, a session id can safely distinguish concurrent tasks
// from the same user. Recognize both structured and older Claude CLI metadata.
func sessionHint(r *http.Request, st *reqState) (string, string) {
	if v := strings.TrimSpace(r.Header.Get("X-OmniGate-Session")); v != "" {
		return v, "explicit"
	}
	for _, h := range []string{"X-Claude-Code-Session-Id", "Session_id", "Session-Id", "X-Session-Id", "X-Conversation-Id", "X-Thread-Id"} {
		if v := strings.TrimSpace(r.Header.Get(h)); v != "" {
			return v, "client"
		}
	}
	meta := gjson.GetBytes(st.body, "metadata")
	for _, key := range []string{"session_id", "conversation_id", "thread_id"} {
		if v := strings.TrimSpace(meta.Get(key).Str); v != "" {
			return key + "=" + v, "metadata"
		}
	}
	if st.dialect == protocol.Anthropic {
		raw := meta.Get("user_id").Str
		if v := strings.TrimSpace(gjson.Get(raw, "session_id").Str); v != "" {
			return v, "claude"
		}
		if _, v, ok := strings.Cut(raw, "_session_"); ok && strings.TrimSpace(v) != "" {
			return v, "claude"
		}
	}
	if st.dialect == protocol.OpenAIResponses {
		conv := gjson.GetBytes(st.body, "conversation")
		if conv.IsObject() {
			conv = conv.Get("id")
		}
		if v := strings.TrimSpace(conv.Str); v != "" {
			return v, "conversation"
		}
	}
	return "", ""
}

func (g *Gateway) bindModelSession(r *http.Request, st *reqState, cfg routing.ModelRoute, c *modelChoice) string {
	cfg.Description = ""
	spec, _ := json.Marshal(cfg)
	c.scope = sha256.Sum256([]byte(st.auth.UserID.String() + st.auth.Key.ID.String() + st.dialect + "\x00" + string(spec)))
	id, source := sessionHint(r, st)
	if id == "" && st.dialect == protocol.OpenAIResponses {
		if prev := gjson.GetBytes(st.body, "previous_response_id").Str; prev != "" {
			if root, ok := g.modelPins.Get(c.responseLink(prev)); ok {
				c.root, source = root, "response-chain"
			}
		}
	}
	if c.root == uuid.Nil {
		if id == "" {
			if p := strings.TrimSpace(gjson.GetBytes(st.body, "prompt_cache_key").Str); p != "" {
				id, source = p, "prompt-cache-key"
			} else if st.edge != nil && st.edge.meta.Anchor != "" {
				id, source = st.edge.meta.Anchor, "history"
			} else if anchor := affinity.Anchor(st.dialect, st.body); anchor != "" {
				id, source = anchor, "history"
			} else {
				return "none"
			}
		}
		c.root = modelIdentity(string(c.scope[:]) + source + "\x00" + id)
	}
	c.key = sha256.Sum256(append([]byte("model-session/"), c.root[:]...))
	c.pinned = true
	return source
}

// Associate the client-visible Responses id with a scoped opaque root. The
// link is committed only after successful completion, and has the same LRU/TTL.
func (c *modelChoice) responseLink(id string) [32]byte {
	return sha256.Sum256([]byte("model-response/" + string(c.scope[:]) + id))
}

func (st *reqState) noteRouteResponse(out []byte, stream bool) {
	c := st.choice
	if st.dialect != protocol.OpenAIResponses || c == nil || !c.pinned || c.responseKey != ([32]byte{}) {
		return
	}
	var id string
	if stream {
		for line := range bytes.Lines(out) {
			if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
				if id = gjson.GetBytes(data, "response.id").Str; id != "" {
					break
				}
			}
		}
	} else {
		id = gjson.GetBytes(out, "id").Str
	}
	if id != "" && len(id) <= 512 {
		c.responseKey = c.responseLink(id)
	}
}

func chooseModel(cfg routing.ModelRoute, body []byte, effort string, prev uuid.UUID) (string, string) {
	if cfg.Mode == "priority" {
		return cfg.Primary, "priority"
	}
	if cfg.Mode == "sticky" || cfg.Mode == "upgrade" {
		if prev == modelIdentity(cfg.Advanced) {
			return cfg.Advanced, "session"
		}
		if cfg.Mode == "sticky" && prev == modelIdentity(cfg.Primary) {
			return cfg.Primary, "session"
		}
	}
	if cfg.HighReasoning {
		switch effort {
		case "high", "xhigh", "max", "ultra":
			return cfg.Advanced, "reasoning"
		}
	}
	if cfg.Tools && gjson.GetBytes(body, "tools.0").IsObject() {
		return cfg.Advanced, "tools"
	}
	if cfg.ThresholdKiB > 0 && len(body) >= cfg.ThresholdKiB*1024 {
		return cfg.Advanced, "size"
	}
	if prev == modelIdentity(cfg.Primary) {
		return cfg.Primary, "session"
	}
	return cfg.Primary, "default"
}

// Preflight only. Do not consume breaker probes, channel round-robin slots,
// quota or wallet reservations when checking an alternative.
func (g *Gateway) availableForRoute(st *reqState, model string) bool {
	a := st.auth
	if model == "" || !a.Key.Policy.AllowsModel(model) {
		return false
	}
	cands, _ := g.candidates(a.UserID, a.Key.Policy.AllowedChannels, model, st.dialect, g.match(model, a.UserRole, st.start))
	for _, c := range cands {
		if !g.reg.Breaker.RetryAt(channel.Target{Channel: c.rt.ID, Model: model}).After(st.start) {
			return true
		}
	}
	return false
}

func (g *Gateway) resolveModelRoute(w http.ResponseWriter, r *http.Request, st *reqState) *protocol.GatewayError {
	a := st.auth
	for _, cfg := range g.opts.Routes.PersonalRoutes(a.UserID) {
		if !cfg.Enabled || cfg.Alias != st.info.Model {
			continue
		}
		// Real model names always win, even if one appeared after this alias was saved.
		if len(g.reg.Candidates(a.UserID, cfg.Alias, nil)) != 0 {
			return nil
		}
		if _, err := st.fullBody(); err != nil {
			return edgeFailure()
		}
		decision := &modelChoice{mode: cfg.Mode}
		if cfg.Mode == "workflow" && cfg.Workflow != nil {
			decision.mode = cfg.Workflow.Policy
		}
		if decision.mode == "sticky" || decision.mode == "upgrade" {
			source := g.bindModelSession(r, st, cfg, decision)
			w.Header().Set("X-OmniGate-Session-Source", source)
			if decision.pinned {
				decision.previous, _ = g.modelPins.Get(decision.key)
			}
		}
		effort := st.requestedEffort
		if effort == "" && (cfg.HighReasoning || cfg.Mode == "workflow") {
			effort = protocol.LogEffort(st.dialect, st.body)
		}
		var target, reason string
		if cfg.Mode == "workflow" {
			var err *protocol.GatewayError
			target, reason, err = g.runWorkflow(w, r, st, cfg.Workflow, effort, decision.previous)
			if err != nil {
				return err
			}
		} else {
			target, reason = chooseModel(cfg, st.body, effort, decision.previous)
		}
		if cfg.Mode != "workflow" && cfg.AllowAlternate && !g.availableForRoute(st, target) {
			other := cfg.Primary
			if target == other {
				other = cfg.Advanced
			}
			if g.availableForRoute(st, other) {
				target, reason = other, "unavailable"
			}
		}
		if !a.Key.Policy.AllowsModel(target) {
			return protocol.NewError(protocol.ErrPermission, "this API key is not allowed to use the selected model")
		}
		if err := st.switchModel(target); err != nil {
			return protocol.NewError(protocol.ErrInvalidRequest, "cannot set selected model")
		}
		decision.selected = modelIdentity(target)
		decision.advanced = target == cfg.Advanced
		st.choice = decision
		w.Header().Set("X-OmniGate-Route", cfg.Alias)
		w.Header().Set("X-OmniGate-Model", target)
		w.Header().Set("X-OmniGate-Reason", reason)
		return nil
	}
	return nil
}

func (g *Gateway) commitModelChoice(c *modelChoice) {
	if !c.pinned {
		return
	}
	// A slower concurrent call must not revert a promotion or change the
	// winner of the first successful turn of a sticky conversation.
	g.pinMu.Lock()
	defer g.pinMu.Unlock()
	now, ok := g.modelPins.Get(c.key)
	if ok && now != c.previous && (c.mode == "sticky" || c.previous != uuid.Nil || !c.advanced) {
		return
	}
	g.modelPins.Set(c.key, c.selected, "model-route", 30*time.Minute, 32768)
	if c.responseKey != ([32]byte{}) {
		g.modelPins.Set(c.responseKey, c.root, "response-chain", 30*time.Minute, 32768)
	}
}
