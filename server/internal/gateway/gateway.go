// Package gateway is the data plane (/v1/*): key authentication, policy,
// routing with fallback, protocol conversion, streaming, metering and billing.
package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptrace"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/affinity"
	"omnigate/internal/apperr"
	"omnigate/internal/channel"
	"omnigate/internal/clientdetect"
	"omnigate/internal/control"
	"omnigate/internal/identity"
	"omnigate/internal/journal"
	"omnigate/internal/keys"
	"omnigate/internal/limits"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/platform/netguard"
	"omnigate/internal/platform/secretbox"
	"omnigate/internal/plugin"
	"omnigate/internal/plugin/engine"
	"omnigate/internal/pricing"
	"omnigate/internal/protocol"
	"omnigate/internal/requestlog"
	"omnigate/internal/routing"
	"omnigate/internal/subscription"
	"omnigate/internal/usergroup"
)

// Quota is implemented by internal/subscription.Service.
type Quota interface {
	Decide(ctx context.Context, userID uuid.UUID, model, keyOverflow string, now time.Time) (*subscription.Decision, error)
	// RecordUsage counts a finished request against the subscription's rules
	// (custom meters receive the request's BillingCtx, phase9-api.md §3).
	RecordUsage(ctx context.Context, in subscription.RecordInput) error
}

// Billing is implemented by internal/billing.Service. SettleUsage runs
// record (the usage counters) in the settlement transaction.
type Billing interface {
	ReserveModel(ctx context.Context, userID uuid.UUID, requestID, model string, estimate money.Amount) error
	SettleUsage(ctx context.Context, userID uuid.UUID, requestID string, charge money.Amount, record func(context.Context, db.Querier) error) error
}

// Limits supplies runtime limits from the system settings
// (gateway.maxAttempts, gateway.retryOn).
type Limits interface {
	GatewayMaxAttempts(ctx context.Context) int
	GatewayRetryOn(ctx context.Context) []string
	ReservationCap(ctx context.Context) money.Amount
}

type Options struct {
	EdgeBox       *secretbox.Keyring
	CreditHosting func(context.Context, string, uuid.UUID, uuid.UUID, int, bool, *money.Amount) error
	Control       *control.Service
	UserAgent     string
	MaxBodyBytes  int64         // request body limit (default 64 MiB)
	MaxAttempts   int           // upstream attempts per request (default 3; Limits wins when set)
	StreamIdle    time.Duration // abort a stream after this long without data (default 5m)
	MaxRespBytes  int64         // non-streaming upstream body limit (default 64 MiB)
	// MaxImageBodyBytes is the image endpoint request body limit (default 64 MiB).
	MaxImageBodyBytes int64
	// Limits reads maxAttempts from system settings (optional).
	Limits Limits
	// Routes supplies administrator route rules (optional; nil = no rules).
	Routes *routing.Service
	// Usage applies user groups (price multiplier, rpm / rpd, spend limits)
	// and API key spend limits (optional; nil = multiplier 1, no limits).
	Usage *limits.Service
	// Journal receives settlements that keep failing (ADR-0010; nil: they
	// are logged as errors and lost).
	Journal *journal.Journal
	// Affinity pins client sessions to channels and passes session headers
	// through (phase12-api.md; nil = off).
	Affinity *affinity.Service
	// Account serves GET /v1/account and the legacy dashboard billing
	// endpoints (nil: they answer 404).
	Account AccountSource
	// PluginRoutes reports whether raw plugin routes are served (nil = off).
	PluginRoutes func(context.Context) bool
	// Tasks records the owners of tasks created through raw routes.
	Tasks *TaskStore
	// DisconnectDrain is how long a stream is read after its client hung up
	// (nil or 0 = stop at once; drain.go).
	DisconnectDrain func(context.Context) time.Duration
}

type Gateway struct {
	keys        *keys.Service
	reg         *channel.Registry
	prices      *pricing.Service
	billing     Billing
	holds       holdHistory
	quota       Quota
	logs        *requestlog.Writer
	log         *slog.Logger
	opts        Options
	wg          sync.WaitGroup
	performance routing.Performance
	modelPins   *affinity.Store
	pinMu       sync.Mutex
	latency     *routing.Latency
	closing     chan struct{} // closed by StopDraining
	closeOnce   sync.Once
}

func New(k *keys.Service, reg *channel.Registry, prices *pricing.Service, b Billing, q Quota, logs *requestlog.Writer, log *slog.Logger, o Options) *Gateway {
	if o.MaxBodyBytes == 0 {
		o.MaxBodyBytes = defaultBodyBytes
	}
	if o.MaxAttempts == 0 {
		o.MaxAttempts = 3
	}
	if o.StreamIdle == 0 {
		o.StreamIdle = 5 * time.Minute
	}
	if o.MaxRespBytes == 0 {
		o.MaxRespBytes = 64 << 20
	}
	if o.MaxImageBodyBytes == 0 {
		o.MaxImageBodyBytes = defaultImageBodyBytes
	}
	g := &Gateway{modelPins: affinity.NewStore(nil), keys: k, reg: reg, prices: prices, billing: b, quota: q, logs: logs, log: log, opts: o, latency: routing.NewLatency(), closing: make(chan struct{})}
	if o.Routes != nil {
		g.latency = o.Routes.Latency
	}
	return g
}

// maxAttempts returns the effective per-request attempt limit without a route rule.
func (g *Gateway) maxAttempts(ctx context.Context) int {
	if g.opts.Limits != nil {
		if m := g.opts.Limits.GatewayMaxAttempts(ctx); m > 0 {
			return m
		}
	}
	return g.opts.MaxAttempts
}

// retryOn returns the retry classes used when no route rule matches.
func (g *Gateway) retryOn(ctx context.Context) []string {
	if g.opts.Limits != nil {
		if r := g.opts.Limits.GatewayRetryOn(ctx); r != nil {
			return r
		}
	}
	return routing.DefaultRetryClasses
}

// match returns the route rule for model and role (nil when none).
func (g *Gateway) match(model string, role identity.Role, at time.Time) *routing.Rule {
	if g.opts.Routes == nil {
		return nil
	}
	return g.opts.Routes.MatchAt(model, role, at)
}

// A fallback served by a selected channel keeps the originating rule.
// Other models follow the rules for a direct request.
func (g *Gateway) fallbackRule(source *routing.Rule, model string, role identity.Role, at time.Time) *routing.Rule {
	if slices.Contains(source.ScopedFallbacks, model) {
		return source
	}
	return g.match(model, role, at)
}

// Wait blocks until background settlement goroutines finish (shutdown, tests).
func (g *Gateway) Wait() { g.wg.Wait() }

func (g *Gateway) Routes(r chi.Router) {
	r.Get("/models", g.models)
	r.Post("/chat/completions", g.handle(protocol.OpenAIChat))
	r.Post("/completions", g.handle(protocol.OpenAICompletions))
	r.Post("/responses", g.handle(protocol.OpenAIResponses))
	r.Get("/responses", g.responsesWS) // Responses WebSocket mode
	r.Post("/embeddings", g.handle(protocol.OpenAIEmbeddings))
	r.Post("/rerank", g.handle(protocol.Rerank))
	r.Post("/images/generations", g.handle(protocol.OpenAIImagesGenerations))
	r.Post("/images/edits", g.handle(protocol.OpenAIImagesEdits))
	r.Post("/images/variations", g.handle(protocol.OpenAIImagesVariations))
	r.Post("/audio/transcriptions", g.handle(protocol.OpenAIAudioTranscriptions))
	r.Post("/audio/translations", g.handle(protocol.OpenAIAudioTranslations))
	r.Post("/audio/speech", g.handle(protocol.OpenAIAudioSpeech))
	r.Post("/messages", g.handle(protocol.Anthropic))
	r.Post("/messages/count_tokens", g.countTokens)
	g.AccountRoutes(r)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if h := g.PluginRoute(r); h != nil {
			h.ServeHTTP(w, r)
			return
		}
		writeError(w, r, dialectFor(r), protocol.NewError(protocol.ErrInvalidRequest, "unknown endpoint "+r.URL.Path))
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		if h := g.PluginRoute(r); h != nil {
			h.ServeHTTP(w, r)
			return
		}
		e := protocol.NewError(protocol.ErrInvalidRequest, "method not allowed")
		e.Status = http.StatusMethodNotAllowed
		writeError(w, r, dialectFor(r), e)
	})
}

func dialectFor(r *http.Request) string {
	if strings.Contains(r.URL.Path, "/messages") || r.Header.Get("anthropic-version") != "" {
		return protocol.Anthropic
	}
	return protocol.OpenAIChat
}

func writeError(w http.ResponseWriter, r *http.Request, dialect string, e *protocol.GatewayError) {
	if s := logState(r); s != nil {
		s.entry.StatusCode = e.Status
		s.entry.ErrorClass, s.entry.ErrorMessage = &e.Class, &e.Message
	}
	w.Header().Set("Content-Type", "application/json")
	if e.RetryAfter > 0 {
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(e.RetryAfter.Seconds()))))
	}
	w.WriteHeader(e.Status)
	_, _ = w.Write(protocol.EncodeError(dialect, e))
}

func presentedKey(r *http.Request) string {
	if v := r.Header.Get("x-api-key"); v != "" {
		return strings.TrimSpace(v)
	}
	if v, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return strings.TrimSpace(v)
	}
	return ""
}

// authenticate applies key, IP allowlist and RPM checks.
func (g *Gateway) authenticate(r *http.Request) (*keys.Auth, *protocol.GatewayError) {
	a, err := g.keys.Authenticate(r.Context(), presentedKey(r))
	recordAuth(r, a)
	if err != nil {
		g.log.ErrorContext(r.Context(), "key lookup failed", "err", err)
		return nil, protocol.NewError(protocol.ErrInternal, "internal error")
	}
	if a == nil {
		return nil, protocol.NewError(protocol.ErrAuthentication, "invalid or missing OmniGate API key")
	}
	if d := a.UserDisabled; d != nil {
		msg := "account disabled"
		if d.Reason != "" {
			msg += ": " + d.Reason
		}
		if d.Until != nil {
			msg += " (until " + d.Until.UTC().Format(time.RFC3339) + ")"
		}
		return nil, protocol.NewError(protocol.ErrAccountDisabled, msg)
	}
	if !a.Key.Policy.AllowsIP(httpx.ClientIP(r.Context())) {
		return nil, protocol.NewError(protocol.ErrPermission, "this API key is not allowed from your IP address")
	}
	if !g.keys.AllowRequest(a.Key) {
		return nil, protocol.NewError(protocol.ErrRateLimited, "API key rate limit (RPM) exceeded")
	}
	go g.keys.Touch(context.WithoutCancel(r.Context()), a.Key.ID)
	return a, nil
}

func (g *Gateway) models(w http.ResponseWriter, r *http.Request) {
	dialect := protocol.OpenAIChat
	if r.Header.Get("anthropic-version") != "" {
		dialect = protocol.Anthropic
	}
	a, gerr := g.authenticate(r)
	if gerr != nil {
		writeError(w, r, dialect, gerr)
		return
	}
	var names []string
	visible := g.reg.Models(a.UserID, a.Key.Policy.AllowedChannels)
	for m := range visible {
		if a.Key.Policy.AllowsModel(m) {
			names = append(names, m)
		}
	}
	names = g.appendModelAliases(names, a, visible)
	slices.Sort(names)
	now := time.Now().UTC()
	var body map[string]any
	if dialect == protocol.Anthropic {
		data := make([]map[string]any, len(names))
		for i, n := range names {
			data[i] = map[string]any{"type": "model", "id": n, "display_name": n, "created_at": now.Format(time.RFC3339)}
		}
		body = map[string]any{"data": data, "has_more": false, "first_id": first(names), "last_id": last(names)}
	} else {
		data := make([]map[string]any, len(names))
		for i, n := range names {
			data[i] = map[string]any{"id": n, "object": "model", "created": now.Unix(), "owned_by": "omnigate"}
		}
		body = map[string]any{"object": "list", "data": data}
	}
	httpx.WriteJSON(w, http.StatusOK, body)
}

// countTokens serves Anthropic's token counting endpoint: forwarded to an
// Anthropic channel when one serves the model, otherwise estimated (clearly a
// heuristic, ≈4 bytes/token) because OpenAI-compatible upstreams have no
// equivalent endpoint. Not billed.
func (g *Gateway) countTokens(w http.ResponseWriter, r *http.Request) {
	a, gerr := g.authenticate(r)
	if gerr != nil {
		writeError(w, r, protocol.Anthropic, gerr)
		return
	}
	var lease bodyLease
	defer lease.release()
	body, err := readJSONBody(w, r, g.opts.MaxBodyBytes, nil, &lease)
	if errors.Is(err, errLargeBusy) {
		w.Header().Set("Retry-After", "5")
		writeError(w, r, protocol.Anthropic, protocol.NewError(protocol.ErrRateLimited, err.Error()))
		return
	}
	if err != nil {
		e := protocol.NewError(protocol.ErrInvalidRequest, "failed to read request body")
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			e.Status = http.StatusRequestEntityTooLarge
		}
		writeError(w, r, protocol.Anthropic, e)
		return
	}
	var req struct {
		Model string `json:"model"`
	}
	parseErr := json.Unmarshal(body, &req)
	if s := logState(r); s != nil {
		s.entry.Model = req.Model
	}
	if parseErr != nil || req.Model == "" {
		writeError(w, r, protocol.Anthropic, protocol.NewError(protocol.ErrInvalidRequest, "missing model"))
		return
	}
	probe := &reqState{auth: a, start: time.Now(), dialect: protocol.Anthropic, client: clientdetect.Detect(r.Header), body: body, info: protocol.RequestInfo{Model: req.Model, BodyBytes: len(body)}}
	if err := g.resolveModelRoute(w, r, probe); err != nil {
		writeError(w, r, protocol.Anthropic, err)
		return
	}
	req.Model, body = probe.info.Model, probe.body
	if !a.Key.Policy.AllowsModel(req.Model) {
		writeError(w, r, protocol.Anthropic, protocol.NewError(protocol.ErrPermission, "model not allowed for this key"))
		return
	}
	now := time.Now()
	rule := g.match(req.Model, a.UserRole, now)
	cands, _ := g.candidates(a.UserID, a.Key.Policy.AllowedChannels, req.Model, protocol.Anthropic, rule)
	if len(cands) == 0 && rule != nil && probe.choice == nil {
		for _, fallback := range rule.FallbackModels {
			if fallback == req.Model || !a.Key.Policy.AllowsModel(fallback) {
				continue
			}
			fallbackRule := g.fallbackRule(rule, fallback, a.UserRole, now)
			cands, _ = g.candidates(a.UserID, a.Key.Policy.AllowedChannels, fallback, protocol.Anthropic, fallbackRule)
			if len(cands) > 0 {
				rule = fallbackRule
				break
			}
		}
	}
	if len(cands) == 0 {
		writeError(w, r, protocol.Anthropic, protocol.NewError(protocol.ErrModelNotFound, fmt.Sprintf("model %q is not available for this API key", req.Model)))
		return
	}
	for _, c := range g.arrange(r.Context(), cands, rule, now, false) {
		rt := c.rt
		target := channel.Target{Channel: rt.ID, Model: c.model}
		if rt.Dialect(protocol.Anthropic, c.model) != protocol.Anthropic || !g.reg.Breaker.Allow(target) {
			continue
		}
		up, _ := rt.UpstreamModel(c.model)
		out, err := protocol.RewriteForPassthrough(protocol.Anthropic, body, up, false)
		if err != nil {
			break
		}
		timeout := rt.Timeout()
		if timeout <= 0 {
			timeout = time.Minute // count_tokens is a fast call even on channels without a timeout
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		ureq, err := rt.NewRequest(ctx, protocol.Anthropic, out, r.Header, g.opts.UserAgent)
		if err == nil {
			ureq.URL.Path += "/count_tokens"
			if resp, err := g.reg.Do(rt, ureq); err == nil {
				raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				resp.Body.Close()
				g.reg.Breaker.Release(target)
				var probe struct {
					InputTokens *int64 `json:"input_tokens"`
				}
				if resp.StatusCode == http.StatusOK && json.Unmarshal(raw, &probe) == nil && probe.InputTokens != nil {
					cancel()
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(raw)
					return
				}
			} else {
				g.reg.Breaker.Release(target)
			}
		} else {
			g.reg.Breaker.Release(target)
		}
		cancel()
		break
	}
	w.Header().Set("X-OmniGate-Estimated", "true")
	httpx.WriteJSON(w, http.StatusOK, map[string]int64{"input_tokens": protocol.EstimateTokens(len(body))})
}

func first(s []string) any {
	if len(s) == 0 {
		return nil
	}
	return s[0]
}

func last(s []string) any {
	if len(s) == 0 {
		return nil
	}
	return s[len(s)-1]
}

// routeCand is a candidate channel with route-rule overrides applied.
type routeCand struct {
	model           string
	preferred       bool
	effectiveWeight *float64
	rt              *channel.Runtime
	tier            channel.Tier // relative to the requesting user
	priority        int
	weight          int
	upstream        string // upstream dialect for this request
	hops            int
}

// candidates returns the channels that may serve model: the user's usable
// channels (narrowed by the key policy), each tagged with its tier
// (docs/contracts/phase5-api.md §1). A route rule only affects the platform
// tier: its targets restrict platform channels (a rule never widens access)
// and override their priority/weight; own and shared channels are always
// candidates. Channels that cannot serve the client dialect at all are
// returned separately.
func (g *Gateway) candidates(userID uuid.UUID, allowed []uuid.UUID, model, dialect string, rule *routing.Rule) (usable, unsupported []routeCand) {
	return tagCandidates(g.reg.Candidates(userID, model, allowed), userID, model, dialect, rule)
}

func tagCandidates(all []*channel.Runtime, userID uuid.UUID, model, dialect string, rule *routing.Rule) (usable, unsupported []routeCand) {
	if rule != nil && len(rule.Targets) > 0 {
		byID := make(map[uuid.UUID]*channel.Runtime, len(all))
		var kept []*channel.Runtime
		for _, rt := range all {
			if rt.TierFor(userID) == channel.TierPlatform {
				byID[rt.ID] = rt
			} else {
				kept = append(kept, rt)
			}
		}
		for _, t := range rule.Targets { // target order is the round-robin order
			if rt, ok := byID[t.ChannelID]; ok {
				kept = append(kept, rt)
			}
		}
		if rule.PreferTargets {
			for _, rt := range all {
				if rt.TierFor(userID) == channel.TierPlatform {
					if _, listed := rule.TargetFor(rt.ID); !listed {
						kept = append(kept, rt)
					}
				}
			}
		}
		all = kept
	}
	for _, rt := range all {
		c := routeCand{model: model, rt: rt, tier: rt.TierFor(userID), priority: rt.Priority, weight: rt.Weight, upstream: rt.Dialect(dialect, model)}
		if dialect == dialectRaw {
			c.upstream = dialect
		}
		c.hops = protocol.ConversionHops(dialect, c.upstream)
		if rule != nil && c.tier == channel.TierPlatform {
			if t, ok := rule.TargetFor(rt.ID); ok {
				c.preferred = rule.PreferTargets
				if t.Priority != nil {
					c.priority = *t.Priority
				}
				if t.Weight != nil {
					c.weight = *t.Weight
				}
			}
		}
		if dialect == dialectRaw || rt.Supports(dialect) {
			usable = append(usable, c)
		} else {
			unsupported = append(unsupported, c)
		}
	}
	return usable, unsupported
}

// arrange returns the attempt order: own → shared → platform. Own and shared
// channels use the default order (priority, protocol fit, weight); the
// platform tier is ranked by the rule's strategy.
func (g *Gateway) arrange(ctx context.Context, cands []routeCand, rule *routing.Rule, at time.Time, advance bool) []routeCand {
	out := make([]routeCand, 0, len(cands))
	for _, tier := range channel.Tiers {
		var group []routeCand
		for _, c := range cands {
			if c.tier == tier {
				group = append(group, c)
			}
		}
		if len(group) == 0 {
			continue
		}
		if tier == channel.TierPlatform {
			out = append(out, g.rank(ctx, group, rule, at, advance)...)
		} else {
			out = append(out, g.rank(ctx, group, nil, at, false)...)
		}
	}
	return out
}

// latencyOf returns the channel's TTFB average for model in ms (nil = no data).
func (g *Gateway) latencyOf(id uuid.UUID, model string) *float64 {
	if v, ok := g.latency.Get(id, model); ok {
		return &v
	}
	return nil
}

// costOf returns the channel's input + output cost price per million tokens
// for model (looked up like settlement: upstream model + channel), nil if none.
func (g *Gateway) costOf(ctx context.Context, rt *channel.Runtime, model string, at time.Time) *money.Amount {
	up, _ := rt.UpstreamModel(model)
	p, err := g.prices.Lookup(ctx, pricing.KindCost, up, &rt.ID, at)
	if err != nil || p == nil {
		return nil
	}
	sum, err := p.InputPerM.Add(p.OutputPerM)
	if err != nil {
		return nil
	}
	if sum, err = p.ScheduleMultiplier(at).Apply(sum); err != nil {
		return nil
	}
	return &sum
}

// rank orders candidates by the rule's strategy (default: priority with
// native protocol first). advance=false peeks the round-robin counter.
func (g *Gateway) rank(ctx context.Context, cands []routeCand, rule *routing.Rule, at time.Time, advance bool) []routeCand {
	strategy, pref := routing.StrategyPriority, routing.PreferNative
	var rr uint64
	if rule != nil {
		strategy, pref = rule.Strategy, rule.ProtocolPreference
		if strategy == routing.StrategyRoundRobin {
			if advance {
				rr = g.opts.Routes.NextRoundRobin(rule.ID)
			} else {
				rr = g.opts.Routes.PeekRoundRobin(rule.ID)
			}
		}
	}
	rc := make([]routing.Candidate, len(cands))
	for i, c := range cands {
		rc[i] = routing.Candidate{Preferred: c.preferred, Priority: c.priority, Weight: c.weight, Hops: c.hops}
		switch strategy {
		case routing.StrategyAdaptive:
			w := float64(max(c.weight, 1)) * g.performance.Factor(c.rt.ID, c.model, at)
			cands[i].effectiveWeight = &w
			rc[i].Weight = int(math.Round(100 * w))
		case routing.StrategyLeastLatency:
			rc[i].LatencyMs = g.latencyOf(c.rt.ID, c.model)
		case routing.StrategyLowestCost:
			rc[i].Cost = g.costOf(ctx, c.rt, c.model, at)
		}
	}
	out := make([]routeCand, len(cands))
	for i, j := range routing.Order(strategy, pref, rc, rr, rand.Float64) {
		out[i] = cands[j]
	}
	return out
}

// reqState carries everything about one gateway request.
type reqState struct {
	bodyLease       bodyLease
	compression     *compressionStats
	edge            *edgeSession
	job             *edgeJob
	member          pricing.Multiplier
	hosting         *channel.Hosting
	timing          timingPoint
	firstByte       timingPoint
	upstreamTTFB    time.Duration
	controlChecked  map[string]bool
	controlResponse *control.ResponseSample
	controlBody     []byte // text-only JSON for multipart prompts; binary uploads stay local
	// deferHealth is set while an attempt may still be retried on the same
	// channel: its transient failure is held in pending instead of counting
	// against the channel, so one request's retries count once.
	deferHealth bool
	pending     *pendingFailure
	// retryAfter is the upstream's Retry-After of the last failed attempt.
	retryAfter time.Duration
	// stripReasoning removes the reasoning handed back in the history from
	// the upstream body (set after the upstream could not verify it).
	stripReasoning                      bool
	dialect                             string
	start                               time.Time
	auth                                *keys.Auth
	info                                protocol.RequestInfo
	body                                []byte
	requestedEffort                     string
	sentEffort, retryEffort, nextEffort string
	compat                              protocol.Compat
	entry                               *requestlog.Entry
	written                             bool
	warnings                            []string
	// tools restores the client's agent tools in this attempt's response.
	tools *protocol.ToolMap
	// subscription covering this request (wallet is skipped when set)
	subscription *uuid.UUID
	// reserved is set once balance was reserved for the request.
	reserved bool
	// multipart is the spooled body of a multipart image request (body is nil).
	multipart *multipartBody
	// group is the key owner's user group (nil without Options.Usage).
	group *usergroup.Group
	// limited is set once the request limits were checked (before the first
	// attempt); counted when the request passed them (it counts for rpd).
	limited, counted bool
	// abort is set when a committed binary response broke off: the connection
	// is aborted after the request was settled and logged (audio.go).
	abort bool
	// affinity is the request's session affinity state (nil = no rule applied).
	affinity *affinity.Session
	choice   *modelChoice
	// Each classification must settle before the next node checks spend and quota.
	classifier, settlementPending bool
	// client is the client detected from the request headers (once per
	// request; affinity client_include and the log entry use it).
	client clientdetect.Client
	// raw is set for raw plugin routes (raw.go).
	raw *rawState
	// drain is how long the current attempt outlives its client; delivered
	// is set once stream output reached it (drain.go).
	drain     time.Duration
	delivered atomic.Bool
}

// groupMultiplier is the sell-price multiplier of the request's user group.
func (st *reqState) groupMultiplier() pricing.Multiplier {
	if st.group == nil {
		return pricing.One
	}
	return st.group.Multiplier
}

// cleanup releases request resources (the spooled image body).
func (st *reqState) cleanup() {
	st.bodyLease.release()
	if st.multipart != nil {
		st.multipart.spool.close()
	}
}

// switchModel rewrites the request for a fallback model (before any byte was
// sent to the client).
func (st *reqState) switchModel(model string) error {
	if st.multipart != nil || st.raw != nil {
		// Raw routes write the upstream model of st.info.Model as well.
		// The multipart encoder writes the channel's upstream model of st.info.Model.
		st.info.Model = model
		return nil
	}
	b, err := protocol.SetModel(st.body, model)
	if err != nil {
		return err
	}
	st.body, st.info.Model = b, model
	return nil
}

func (g *Gateway) handle(dialect string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// A delegated turn negotiates the stream with the client at the Edge.
		if r.Context().Value(edgeContextKey{}) == nil && edgeDialect(r.URL.Path) != "" {
			stream := &compressedStream{ResponseWriter: w, enabled: acceptsGzip(r.Header)}
			defer stream.finish()
			w = stream
		}
		g.run(w, r, dialect, dialect, func(r *http.Request, st *reqState) *protocol.GatewayError { return g.serve(w, r, st) })
	}
}

// run executes one model request around serve: request state, error
// response (in errDialect), settlement and log.
func (g *Gateway) run(w http.ResponseWriter, r *http.Request, dialect, errDialect string, serve func(*http.Request, *reqState) *protocol.GatewayError) {
	// The whole request counts as in-flight work for Wait: settlement
	// goroutines started in finish are then always added while the
	// counter is positive (never racing a concurrent Wait), and Wait also
	// covers requests whose client already saw the response end.
	g.wg.Add(1)
	defer g.wg.Done()
	s := logState(r)
	if s == nil {
		s = newLogState(r)
		r = r.WithContext(context.WithValue(r.Context(), requestLogKey{}, s))
	}
	st := &reqState{dialect: dialect, start: s.entry.StartedAt, entry: s.entry}
	st.entry.Inbound = dialect
	// Only the client id and version are logged, never the raw headers.
	st.client = clientdetect.Detect(r.Header)
	st.entry.Client = &st.client.ID
	if st.client.Version != "" {
		st.entry.ClientVersion = &st.client.Version
	}
	defer st.cleanup()
	gerr := serve(r, st)
	if gerr != nil && !st.written {
		writeError(w, r, errDialect, gerr)
	}
	g.finish(st, gerr)
	s.logged = true
	if st.abort {
		panic(http.ErrAbortHandler)
	}
}

func (g *Gateway) serve(w http.ResponseWriter, r *http.Request, st *reqState) *protocol.GatewayError {
	authStart := time.Now()
	a, gerr := g.authenticate(r)
	if r.Context().Value(edgeContextKey{}) != nil {
		st.endStage(stageAuth, authStart)
	}
	if gerr != nil {
		return gerr
	}
	st.auth = a
	st.entry.UserID, st.entry.KeyID, st.entry.KeyName = &a.UserID, &a.Key.ID, &a.Key.Name
	if g.opts.Usage != nil {
		grp, err := g.opts.Usage.Group(r.Context(), a.GroupID)
		if err != nil {
			g.log.ErrorContext(r.Context(), "user group lookup failed", "err", err)
			return protocol.NewError(protocol.ErrInternal, "internal error")
		}
		st.group = grp
	}
	if a.Key.Policy.CompatMode == "lenient" {
		st.compat = protocol.Lenient
	}

	if st.raw != nil {
		if gerr := g.readRaw(w, r, st); gerr != nil {
			return gerr
		}
	} else if protocol.IsImages(st.dialect) {
		if gerr := g.readImageRequest(w, r, st); gerr != nil {
			return gerr
		}
	} else if protocol.IsAudio(st.dialect) {
		if gerr := g.readAudioRequest(w, r, st); gerr != nil {
			return gerr
		}
	} else if gerr := g.readRequest(w, r, st); gerr != nil {
		return gerr
	}
	info := st.info
	st.entry.Model, st.entry.Stream = info.Model, info.Stream
	if st.raw == nil && (openAIText(st.dialect) || st.dialect == protocol.Anthropic) {
		if err := g.resolveModelRoute(w, r, st); err != nil {
			return err
		}
		info = st.info
	}
	if !a.Key.Policy.AllowsModel(info.Model) {
		return protocol.NewError(protocol.ErrPermission, fmt.Sprintf("this API key is not allowed to use model %q", info.Model))
	}
	if st.raw != nil && st.raw.task != nil {
		return g.serveTask(w, r, st)
	}
	return g.route(w, r, st)
}

// readBody reads the request body within the size and memory limits.
func (g *Gateway) readBody(w http.ResponseWriter, r *http.Request, st *reqState) ([]byte, *protocol.GatewayError) {
	body, err := readJSONBody(w, r, g.opts.MaxBodyBytes, nil, &st.bodyLease)
	if err != nil {
		if errors.Is(err, errLargeBusy) {
			w.Header().Set("Retry-After", "5")
			return nil, protocol.NewError(protocol.ErrRateLimited, errLargeBusy.Error())
		}
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return nil, tooLarge(g.opts.MaxBodyBytes)
		}
		if errors.Is(err, errEncoding) {
			return nil, protocol.NewError(protocol.ErrInvalidRequest, "invalid gzip body or unsupported content encoding")
		}
		return nil, protocol.NewError(protocol.ErrClientClosed, "failed to read request body")
	}
	return body, nil
}

// readRequest reads a JSON request body and fills st.body and st.info.
func (g *Gateway) readRequest(w http.ResponseWriter, r *http.Request, st *reqState) *protocol.GatewayError {
	body, gerr := g.readBody(w, r, st)
	if gerr != nil {
		return gerr
	}
	st.body = body
	if es, ok := r.Context().Value(edgeContextKey{}).(*edgeSession); ok {
		if int64(es.meta.Size) > g.opts.MaxBodyBytes {
			return tooLarge(g.opts.MaxBodyBytes)
		}
		if err := st.bodyLease.admit(int64(es.meta.Size)); err != nil {
			w.Header().Set("Retry-After", "5")
			return protocol.NewError(protocol.ErrRateLimited, err.Error())
		}
		st.edge = es
	}
	st.requestedEffort = protocol.LogEffort(st.dialect, body)
	info, err := protocol.ParseInfo(st.dialect, body)
	if err != nil {
		return convertError(err)
	}
	if st.dialect == protocol.OpenAIEmbeddings {
		// Embeddings never stream; drop the field so strict upstreams don't reject it.
		info.Stream = false
		var m map[string]json.RawMessage
		if json.Unmarshal(body, &m) == nil {
			if _, ok := m["stream"]; ok {
				delete(m, "stream")
				if b, err := json.Marshal(m); err == nil {
					body, st.body = b, b
				}
			}
		}
	}
	if st.edge != nil {
		st.requestedEffort = st.edge.meta.Effort
		info.BodyBytes = st.edge.meta.Size
	}
	st.info = info
	if st.edge != nil && st.edge.meta.BodyFollows {
		if _, err := st.receiveBody(); err != nil {
			return edgeFailure()
		}
	}
	return nil
}

// route tries the candidate channels (own → shared → platform, route rule
// fallback models) until one serves the request.
func (g *Gateway) route(w http.ResponseWriter, r *http.Request, st *reqState) *protocol.GatewayError {
	a, info := st.auth, st.info
	maxAttempts := g.maxAttempts(r.Context())
	retryOn := g.retryOn(r.Context())
	rule := g.match(info.Model, a.UserRole, st.start)
	// The rule's retry policy governs the platform tier; own and shared
	// channels are each tried at most once and follow the general retry classes.
	retry := routing.Retry{MaxAttempts: maxAttempts, RetryOn: retryOn}
	free := routing.Retry{MaxAttempts: routing.HardAttemptCap, RetryOn: retryOn}
	models := []string{info.Model}
	if rule != nil {
		retry = rule.Retry
		// Personal routes opt into specific models and prices. Keep channel
		// retries but never append unrelated cross-model fallbacks.
		if st.choice == nil && (st.raw == nil || st.raw.entry.Route.FixedModel() == "") {
			models = append(models, rule.FallbackModels...)
		}
	}
	var anchor *string
	if st.edge != nil {
		anchor = &st.edge.meta.Anchor
	}
	// Carry the same conversation into the anchor-based channel policy
	// without passing a client session id upstream or re-hashing a large prompt.
	if st.choice != nil && st.choice.pinned {
		v := fmt.Sprintf("model-route-%x", st.choice.key)
		anchor = &v
	}
	affinityReq := affinity.Request{PrecomputedAnchor: anchor, UserID: a.UserID, GroupID: a.GroupID, Model: info.Model,
		Path: r.URL.Path, Dialect: st.dialect, UserAgent: r.UserAgent(), Client: st.client.ID, Header: r.Header, Body: st.body}
	if st.edge != nil && g.opts.Affinity.NeedsFullBody(r.Context(), affinityReq) {
		body, err := st.fullBody()
		if err != nil {
			return edgeFailure()
		}
		affinityReq.Body = body
	}
	st.affinity = g.opts.Affinity.Begin(r.Context(), affinityReq)

	var lastErr *protocol.GatewayError
	var allBlocked []channel.Target
	attempts := 0
	for i, model := range models {
		if attempts >= routing.HardAttemptCap {
			break
		}
		mrule := rule
		if i > 0 {
			// Check the fallback model against the same key policy.
			if model == info.Model || !a.Key.Policy.AllowsModel(model) {
				continue
			}
			mrule = g.fallbackRule(rule, model, a.UserRole, st.start)
			if _, err := st.fullBody(); err != nil {
				return edgeFailure()
			}
			if err := st.switchModel(model); err != nil {
				continue
			}
		}
		routeStart := time.Now()
		var cands []routeCand
		if st.raw != nil {
			cands, _ = tagCandidates(g.reg.RouteCandidates(st.raw.entry, a.UserID, model, a.Key.Policy.AllowedChannels), a.UserID, model, dialectRaw, mrule)
		} else {
			cands, _ = g.candidates(a.UserID, a.Key.Policy.AllowedChannels, model, st.dialect, mrule)
		}
		if len(cands) == 0 {
			if i == 0 {
				st.affinity.Broken() // a bound channel cannot be a candidate
				msg := fmt.Sprintf("model %q is not available for this API key", model)
				switch {
				case st.dialect == protocol.OpenAIEmbeddings:
					msg += " (embeddings are served by OpenAI-compatible channels only)"
				case st.dialect == protocol.Rerank:
					msg += " (rerank is served by OpenAI-compatible channels only)"
				case st.dialect == protocol.OpenAICompletions:
					msg += " (completions are served by OpenAI-compatible channels with Completions support enabled only)"
				case protocol.IsImages(st.dialect):
					msg += " (image endpoints are served by OpenAI-compatible channels only)"
				case protocol.IsAudio(st.dialect):
					msg += " (audio endpoints are served by OpenAI-compatible channels only)"
				}
				lastErr = protocol.NewError(protocol.ErrModelNotFound, msg)
				if len(models) == 1 {
					return lastErr
				}
			}
			continue
		}
		platformAttempts, admitted := 0, false
		ordered := g.arrange(r.Context(), cands, mrule, st.start, true)
		if st.edge != nil {
			st.endStage(stageRoute, routeStart)
		}
		if i == 0 {
			ordered = g.pin(st, ordered) // fallback models are never pinned
		}
		// Candidates whose circuit is open (or paused) are skipped. When that
		// leaves the model without a single attempt, the blocked candidates
		// are tried once more as a last resort, soonest to recover first
		// (Breaker.ForceAllow): an upstream that is already back then serves
		// the request instead of the client getting an error.
		var blocked []routeCand
		queue, modelAttempts, lastResort := ordered, 0, false
	attemptLoop:
		for qi := 0; ; qi++ {
			if qi == len(queue) {
				if lastResort || modelAttempts > 0 || len(blocked) == 0 {
					break
				}
				lastResort = true
				queue = append(queue, g.byRecovery(blocked)...)
			}
			c := queue[qi]
			forced := qi >= len(ordered)
			if attempts >= routing.HardAttemptCap {
				break
			}
			if c.tier == channel.TierPlatform && platformAttempts >= retry.MaxAttempts {
				break
			}
			if !st.limited {
				// The group's rpm / rpd apply to every tier: checked once,
				// after tiering and before the first attempt (and before the
				// platform tier's quota / wallet / spend checks).
				st.limited = true
				if gerr := g.checkRequestLimits(r, st); gerr != nil {
					return gerr
				}
			}
			policy := free
			target := channel.Target{Channel: c.rt.ID, Model: model}
			if forced {
				if !g.reg.Breaker.ForceAllow(target) {
					continue
				}
			} else if !g.reg.Breaker.Allow(target) {
				blocked = append(blocked, c)
				allBlocked = append(allBlocked, target)
				continue
			}
			attemptStart := st.timing.now()
			if g.opts.Control != nil && (st.raw == nil || r.Method == http.MethodPost) {
				if st.controlChecked == nil {
					st.controlChecked = map[string]bool{}
				}
				body, controlDialect := st.body, st.dialect
				if st.multipart != nil {
					body = st.controlBody
				}
				if st.raw != nil {
					gerr := g.rawUnscreened(r, st, c.rt)
					if gerr == nil {
						body, gerr = st.rawControlBody()
						controlDialect = protocol.OpenAIChat
					}
					if gerr != nil {
						g.reg.Breaker.Release(target)
						st.entry.ChannelID, st.entry.ChannelName = &c.rt.ID, &c.rt.Name
						return gerr
					}
				}
				var loadBody func() ([]byte, error)
				if st.edge != nil {
					loadBody = st.fullBody
				}
				st.controlResponse = nil
				stop, err := g.opts.Control.Check(r.Context(), control.Input{Capture: func(sample *control.ResponseSample) { st.controlResponse = sample }, LoadBody: loadBody, ObserveJev: func(elapsed time.Duration) { st.timing.add(stageJev, elapsed) }, RequestID: st.entry.RequestID, UserID: a.UserID, KeyID: a.Key.ID, ChannelID: c.rt.ID, Model: model, Dialect: controlDialect, Body: body}, st.controlChecked)
				if err != nil {
					g.reg.Breaker.Release(target)
					g.log.ErrorContext(r.Context(), "request control failed", "err", err)
					return protocol.NewError(protocol.ErrInternal, "request control could not be recorded")
				}
				if stop {
					g.reg.Breaker.Release(target)
					st.entry.ChannelID, st.entry.ChannelName = &c.rt.ID, &c.rt.Name
					return protocol.NewError(protocol.ErrPermission, "请求触发平台管控规则，请联系管理员并提供请求 ID")
				}
			}
			if c.tier == channel.TierPlatform {
				if !admitted {
					// Lazy billing: quotas and the wallet are only consulted
					// right before the first platform channel is tried.
					if gerr := g.admit(r, st, model, c.rt.HostingFor(st.info.Model) != nil); gerr != nil {
						g.reg.Breaker.Release(target)
						if i == 0 {
							return gerr
						}
						break attemptLoop // the fallback model is not covered (quota / balance)
					}
					admitted = true
				}
				policy = retry
			}
			// A transient failure (connection error, 5xx) is retried on the
			// same channel after a short backoff when nothing else is left —
			// no other candidate and no fallback model: a quick upstream
			// restart then only delays the request. Retries count against the
			// tier's maxAttempts like any other attempt.
			alone := i == len(models)-1 && !g.hasAlternative(queue[qi+1:])
			if st.raw != nil && st.raw.entry.Provider(c.rt.ID).Retry != plugin.RetryAlways {
				alone = false // repeating the request may create or charge twice
			}
			// An effort rejection is local to this channel and model.
			st.retryEffort = ""
			var waited time.Duration
			for retries := 0; ; retries++ {
				if c.tier == channel.TierPlatform {
					platformAttempts++
				}
				attempts++
				modelAttempts++
				st.affinity.Attempted()
				canRetry := alone && retries < len(sameChannelBackoff) && attempts < routing.HardAttemptCap &&
					(c.tier != channel.TierPlatform || platformAttempts < policy.MaxAttempts)
				st.deferHealth, st.retryAfter = canRetry, 0
				st.upstreamTTFB = 0
				var gerr *protocol.GatewayError
				var class string
				if st.raw != nil {
					gerr, class = g.attemptRaw(w, r, st, c.rt, c.tier)
				} else {
					gerr, class = g.attempt(w, r, st, c.rt, c.tier)
				}
				end := st.firstByte
				if gerr != nil || end.at.IsZero() {
					end = st.timing.now()
					st.firstByte = timingPoint{}
				}
				st.entry.Attempts[len(st.entry.Attempts)-1].Timing = end.since(attemptStart)
				st.deferHealth = false
				if r.Context().Err() == nil {
					switch {
					case gerr == nil && st.entry.ErrorClass == nil && st.upstreamTTFB > 0:
						g.performance.Observe(c.rt.ID, model, true, st.upstreamTTFB, time.Now())
					case class == routing.RetryServerError || class == routing.RetryTimeout || class == routing.RetryNetwork || class == routing.RetryRateLimit || class == routing.RetryAuthError || class == routing.RetryNotFound:
						g.performance.Observe(c.rt.ID, model, false, 0, time.Now())
					case gerr == nil && st.entry.ErrorClass != nil && *st.entry.ErrorClass != protocol.ErrClientClosed && *st.entry.ErrorClass != protocol.ErrContextLengthExceeded:
						g.performance.Observe(c.rt.ID, model, false, 0, time.Now())
					}
				}
				if gerr == nil {
					st.pending = nil // recovered within the request
					st.affinity.Served(c.rt.ID, i == 0)
					if st.choice != nil && st.entry.ErrorClass == nil && st.entry.StatusCode >= 200 && st.entry.StatusCode < 300 {
						g.commitModelChoice(st.choice)
					}
					return nil
				}
				if !canRetry {
					st.pending = nil // this attempt's failure was recorded directly
				}
				lastErr = gerr
				if class == retryEffort && st.retryEffort == "" && st.nextEffort != "" && !st.written && r.Context().Err() == nil &&
					attempts < routing.HardAttemptCap && (g.reg.Breaker.Allow(target) || g.reg.Breaker.ForceAllow(target)) {
					st.retryEffort = st.nextEffort
					retries--
					attemptStart = st.timing.now()
					continue
				}
				if class == retryReasoning && !st.stripReasoning && !st.written && r.Context().Err() == nil &&
					attempts < routing.HardAttemptCap && (g.reg.Breaker.Allow(target) || g.reg.Breaker.ForceAllow(target)) {
					st.stripReasoning = true
					retries-- // not a transient-failure retry: keeps its backoff schedule
					attemptStart = st.timing.now()
					continue
				}
				// Strict session affinity: the bound channel's error is returned
				// without trying another channel.
				if st.affinity.StopAfter(c.rt.ID) || !policy.Allows(class) || st.written || st.raw != nil && st.raw.final || r.Context().Err() != nil {
					g.flushPending(st)
					return gerr
				}
				if !canRetry || (class != routing.RetryNetwork && class != routing.RetryServerError) {
					g.flushPending(st)
					break
				}
				wait := jitter(sameChannelBackoff[retries])
				if st.retryAfter > wait {
					wait = st.retryAfter
				}
				if waited+wait > sameChannelBudget {
					g.flushPending(st)
					break
				}
				select {
				case <-r.Context().Done():
					g.flushPending(st)
					return gerr
				case <-time.After(wait):
				}
				waited += wait
				if !g.reg.Breaker.Allow(target) && !g.reg.Breaker.ForceAllow(target) {
					g.flushPending(st)
					break
				}
				attemptStart = st.timing.now()
			}
		}
	}
	if lastErr == nil {
		// Nothing could be attempted: every circuit is open and the last-resort
		// slots are taken. 503 + Retry-After lets clients back off and retry.
		retry := time.Second
		now := time.Now()
		for i, t := range allBlocked {
			if at := g.reg.Breaker.RetryAt(t); !at.IsZero() && (i == 0 || at.Sub(now) < retry) {
				retry = max(at.Sub(now), time.Second)
			}
		}
		e := protocol.NewError(protocol.ErrUpstreamUnavailable,
			fmt.Sprintf("all channels for this model are temporarily unavailable; retry after %ds", int(math.Ceil(retry.Seconds()))))
		e.Status, e.RetryAfter = http.StatusServiceUnavailable, retry
		return e
	}
	return lastErr
}

// retryReasoning is the retry class of an upstream rejecting the reasoning
// in the history: the same channel is retried once without it.
const retryReasoning = "reasoning_rejected"

const retryEffort = "effort_rejected"

func (st *reqState) effortRejection(raw []byte) bool {
	if st.written || st.retryEffort != "" || st.sentEffort == "" {
		return false
	}
	st.nextEffort = protocol.RejectedEffort(raw, st.sentEffort)
	return st.nextEffort != ""
}

// Same-channel retry of a transient failure (see route): backoff per retry
// and the total time a request may wait.
var (
	sameChannelBackoff = []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond, 3 * time.Second}
	sameChannelBudget  = 6 * time.Second
)

// jitter spreads d by ±20% so retries of concurrent requests do not align.
func jitter(d time.Duration) time.Duration {
	return d + time.Duration((rand.Float64()*0.4-0.2)*float64(d))
}

type pendingFailure struct {
	target  channel.Target
	kind    channel.FailKind
	message string
}

// flushPending records a failure held back for a same-channel retry.
func (g *Gateway) flushPending(st *reqState) {
	if p := st.pending; p != nil {
		st.pending = nil
		g.reg.Breaker.Failure(p.target, p.kind, p.message, 0)
	}
}

// hasAlternative reports whether a remaining candidate would accept the
// request for model.
func (g *Gateway) hasAlternative(rest []routeCand) bool {
	for _, c := range rest {
		if !g.reg.Breaker.Blocked(channel.Target{Channel: c.rt.ID, Model: c.model}) {
			return true
		}
	}
	return false
}

// byRecovery orders blocked candidates soonest to recover first.
func (g *Gateway) byRecovery(cands []routeCand) []routeCand {
	out := slices.Clone(cands)
	at := make(map[uuid.UUID]time.Time, len(out))
	for _, c := range out {
		at[c.rt.ID] = g.reg.Breaker.RetryAt(channel.Target{Channel: c.rt.ID, Model: c.model})
	}
	slices.SortStableFunc(out, func(a, b routeCand) int { return at[a.rt.ID].Compare(at[b.rt.ID]) })
	return out
}

// healthFailure records an attempt's health-relevant failure on its channel
// and model (or holds it back while a same-channel retry is possible).
func (g *Gateway) healthFailure(st *reqState, rt *channel.Runtime, e *protocol.GatewayError, status int) {
	t := channel.Target{Channel: rt.ID, Model: st.info.Model}
	kind := failKind(e, status)
	if st.deferHealth && (kind == channel.FailTransient || kind == channel.FailTimeout) {
		g.reg.Breaker.Release(t)
		if st.pending == nil {
			st.pending = &pendingFailure{target: t, kind: kind, message: e.Message}
		}
		return
	}
	g.reg.Breaker.Failure(t, kind, e.Message, st.retryAfter)
}

// failKind classifies a health-relevant failure for the breaker: rate limits
// and exhausted quotas pause the model, 403 is model-specific, 401 concerns
// the channel's credentials, timeouts count half.
func failKind(e *protocol.GatewayError, status int) channel.FailKind {
	switch e.Class {
	case protocol.ErrUpstreamTimeout:
		return channel.FailTimeout
	case protocol.ErrUpstreamRateLimited:
		return channel.FailRateLimit
	case protocol.ErrUpstreamAuth:
		if status == http.StatusForbidden {
			return channel.FailModel
		}
		return channel.FailAuth
	}
	if quotaMessage(e.Message) {
		return channel.FailRateLimit
	}
	return channel.FailTransient
}

// quotaMessage reports whether an upstream error says a quota or usage limit
// is exhausted (pool gateways answer that with 5xx as well as 429).
func quotaMessage(msg string) bool {
	m := strings.ToLower(msg)
	for _, s := range []string{"quota", "usage limit", "rate limit", "exhausted", "too many requests"} {
		if strings.Contains(m, s) {
			return true
		}
	}
	return false
}

// parseRetryAfter reads a Retry-After header (seconds or HTTP date).
func parseRetryAfter(v string) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		return max(time.Until(t), 0)
	}
	return 0
}

// pin puts the session's bound channel first within its tier (session
// affinity, phase12-api.md §2). The tier order own → shared → platform is a
// billing boundary and never changes. A bound channel that is not a candidate
// — disabled, no longer usable by the key, not serving the model, or with an
// open circuit — breaks the binding and the request is routed normally.
func (g *Gateway) pin(st *reqState, ordered []routeCand) []routeCand {
	id, ok := st.affinity.Bound()
	if !ok {
		return ordered
	}
	idx := slices.IndexFunc(ordered, func(c routeCand) bool { return c.rt.ID == id })
	if idx < 0 || g.reg.Breaker.State(id) == "open" {
		st.affinity.Broken()
		return ordered
	}
	if !ordered[idx].preferred && slices.ContainsFunc(ordered[:idx], func(c routeCand) bool { return c.tier == ordered[idx].tier && c.preferred }) {
		st.affinity.Broken()
		return ordered
	}
	start := idx
	for start > 0 && ordered[start-1].tier == ordered[idx].tier {
		start--
	}
	c := ordered[idx]
	copy(ordered[start+1:idx+1], ordered[start:idx])
	ordered[start] = c
	st.affinity.Routed()
	return ordered
}

// admit applies plan quotas (docs/contracts/phase3-api.md §3) and, for a
// request the wallet pays for (priced model, no plan), the spend limits and
// the prepaid balance check (phase4-api.md §3): admitted only while the
// available balance is > 0, independent of the estimate. The hold is the
// sell-price cost of the estimated input plus max_tokens when the request sets
// it (clamped to protocol.MaxTokensLimit; no output is assumed otherwise),
// at the context-length tier of the estimated prompt tokens (phase10-api.md §1),
// capped at the available balance and the remaining spend limit. A request
// that cannot be priced is rejected. Request state changes only when the
// model is admitted.
func (g *Gateway) admit(r *http.Request, st *reqState, model string, hosted bool) *protocol.GatewayError {
	if st.edge != nil {
		defer st.endStage(stageAdmission, time.Now())
	}
	ctx := r.Context()
	a := st.auth
	var sub *uuid.UUID
	if g.quota != nil {
		d, err := g.quota.Decide(ctx, a.UserID, model, a.Key.Policy.QuotaOverflow, st.start)
		if err != nil {
			g.log.ErrorContext(ctx, "quota decide failed", "err", err)
			return protocol.NewError(protocol.ErrInternal, "internal error")
		}
		if d.Blocked != nil {
			class := protocol.ErrQuotaExceeded
			if d.Blocked.Code == subscription.CodeQuotaExhausted {
				class = protocol.ErrQuotaExhausted
			}
			e := protocol.NewError(class, d.Blocked.Message)
			e.RetryAfter = d.Blocked.RetryAfter
			return e
		}
		sub = d.SubscriptionID
	}
	var sellID *uuid.UUID
	if sub == nil {
		sell, err := g.prices.Lookup(ctx, pricing.KindSell, model, nil, st.start)
		if err != nil {
			g.log.ErrorContext(ctx, "price lookup failed", "err", err)
			return protocol.NewError(protocol.ErrInternal, "internal error")
		}
		if sell != nil {
			// Spend limits (group daily / monthly, key) only constrain
			// requests the wallet pays for (phase8-api.md §2.2).
			remaining, gerr := g.checkSpend(r, st)
			if gerr != nil {
				return gerr
			}
			size := len(st.body)
			if st.edge != nil {
				size = st.edge.meta.Size
			}
			est := protocol.Usage{Input: protocol.EstimateTokens(size), Output: st.info.MaxTokens}
			if protocol.IsImages(st.dialect) {
				// perRequest + n × perImage + estimated text input (phase7-api.md §1.1).
				est = protocol.Usage{Input: protocol.EstimateTokens(st.info.PromptBytes), Images: st.info.Images}
			} else if protocol.IsAudio(st.dialect) {
				est = audioEstimate(st.info) // phase9-api.md §1.1
			} else if st.raw != nil {
				est = st.raw.estimate(est)
			}
			// On fallback st.subscription and st.hosting can still refer to
			// the previous model. Estimate using this wallet candidate.
			rate, err := g.admissionRate(ctx, st, hosted)
			if err != nil {
				g.log.ErrorContext(ctx, "membership lookup failed", "err", err)
				return protocol.NewError(protocol.ErrInternal, "membership pricing unavailable")
			}
			priced, group := memberPrice(sell, st.start, st.groupMultiplier(), rate)
			estimate, err := priced.Compute(est, st.start, group)
			if err != nil {
				// The request cannot be priced (it would overflow): never
				// admitted, whatever the balance.
				g.log.WarnContext(ctx, "balance estimate failed", "model", model, "err", err)
				return protocol.NewError(protocol.ErrInvalidRequest, "the requested usage is too large to be priced; lower max_tokens or the request size")
			}
			if chatHold(st.dialect) {
				var text, media int64
				if st.edge != nil {
					text, media = st.edge.meta.Text, st.edge.meta.Media
				} else {
					text, media = protocol.ReservationInput(st.body, st.dialect)
				}
				usage := g.holds.estimate(st.holdKey(model), st.start, text, media, est.Output)
				var capAmount money.Amount
				if g.opts.Limits != nil {
					capAmount = g.opts.Limits.ReservationCap(ctx)
				}
				estimate = adjustedHold(priced, st.start, group, usage, estimate, capAmount)
			}
			if remaining != nil {
				// Like the wallet, the hold never exceeds what the limit has left.
				estimate = min(estimate, *remaining)
			}
			// Prepaid (billing.enforce): the wallet pays for this request, so it
			// is admitted only while the available balance is > 0 — whatever
			// the estimate (an estimate of 0, e.g. a per-minute audio price or
			// an output-only price without max_tokens, still needs a balance).
			// Reserve holds min(estimate, available); not enforced, it is a no-op.
			if err := g.billing.ReserveModel(ctx, a.UserID, st.entry.RequestID, model, max(estimate, 0)); err != nil {
				if apperr.As(err).Code == "insufficient_balance" {
					return protocol.NewError(protocol.ErrInsufficientBalance, "insufficient balance; please top up or redeem a code")
				}
				g.log.ErrorContext(ctx, "reserve failed", "err", err)
				return protocol.NewError(protocol.ErrInternal, "internal error")
			}
			if estimate > 0 {
				st.reserved = true
			}
			sellID = &sell.ID
		}
	}
	st.subscription, st.entry.SubscriptionID, st.entry.SellPriceID = sub, sub, sellID
	return nil
}

func convertError(err error) *protocol.GatewayError {
	var ce *protocol.ConvertError
	if errors.As(err, &ce) {
		return protocol.NewError(ce.Class, ce.Message)
	}
	return protocol.NewError(protocol.ErrInvalidRequest, err.Error())
}

// buildBody produces the upstream request body for rt.
func (st *reqState) buildBody(rt *channel.Runtime, upDialect, upstreamModel string) ([]byte, []string, error) {
	in, adapted, err := st.adaptTools(rt, upDialect)
	if err != nil {
		return nil, nil, err
	}
	if upDialect == st.dialect {
		b, err := protocol.RewriteForPassthrough(st.dialect, in, upstreamModel, st.info.Stream)
		return b, adapted, err
	}
	b, warnings, err := protocol.ConvertRequest(st.dialect, upDialect, in, upstreamModel, rt.MaxTokensField(), st.compat)
	if err == nil && st.autoCache(rt, upDialect) {
		b = protocol.AddCacheControl(b)
	}
	return b, append(adapted, warnings...), err
}

// toolPolicy is the agent tool policy of rt for this request.
func (st *reqState) toolPolicy(rt *channel.Runtime) protocol.ToolPolicy {
	if st.job != nil {
		if st.job.Tools != nil {
			return *st.job.Tools
		}
		return protocol.ToolPolicy{}
	}
	return rt.ToolPolicy(st.info.Model)
}

// adaptTools rewrites the client's agent tools for an upstream speaking
// upDialect and remembers how to restore them in the response.
func (st *reqState) adaptTools(rt *channel.Runtime, upDialect string) (body []byte, warnings []string, err error) {
	body, st.tools, warnings, err = protocol.AdaptTools(st.dialect, upDialect, st.body, st.toolPolicy(rt), st.compat)
	return body, warnings, err
}

// setWarnings records what the conversion changed, for the response header
// and the request log.
func (st *reqState) setWarnings(warnings []string) {
	st.warnings, st.entry.CompatWarnings = warnings, nil
	if len(warnings) > 0 {
		w := strings.Join(warnings, ",")
		st.entry.CompatWarnings = &w
	}
}

// autoCache reports whether the channel wants prompt cache breakpoints added
// to this conversion (clients of other protocols cannot set them).
func (st *reqState) autoCache(rt *channel.Runtime, upDialect string) bool {
	return rt.Config.AutoCacheControl && upDialect == protocol.Anthropic && st.dialect != protocol.Anthropic
}

// attempt tries one channel. It returns (nil, _) on success, or the error and
// its retry class (routing.Retry*; "" = another channel must not be tried).
func (g *Gateway) attempt(w http.ResponseWriter, r *http.Request, st *reqState, rt *channel.Runtime, tier channel.Tier) (*protocol.GatewayError, string) {
	st.sentEffort, st.nextEffort = "", ""
	st.tools = nil
	st.hosting = rt.HostingFor(st.info.Model)
	delegate := st.edge != nil && st.info.Model == st.entry.Model && st.edge.local(rt, tier)
	// A transform runs once on Master with the full client body. Older
	// workers cannot accept prepared requests, so execute those turns here.
	transform := rt.Plugin != nil && rt.Plugin.HasHooks()
	// Workers do not know autoCacheControl: Master prepares those bodies too,
	// including the hooks that run after it.
	autoCache := st.job == nil && st.autoCache(rt, rt.Dialect(st.dialect, st.info.Model))
	if delegate && transform && !autoCache && st.edge.meta.ProfilesV1 && rt.Plugin.EdgeBundle() != "" {
		transform = false
	}
	prepare := transform || autoCache
	if delegate && prepare && !st.edge.meta.AcceptPrepared {
		delegate = false
	}
	// Older workers cannot restore converted tools. Only the full body tells
	// whether this request has any.
	inspect := delegate && !st.edge.meta.ToolsV1 && protocol.MayAdaptTools(st.dialect, rt.Dialect(st.dialect, st.info.Model), st.toolPolicy(rt))
	if st.edge != nil && (!delegate || prepare || inspect) {
		if _, err := st.fullBody(); err != nil {
			g.reg.Breaker.Release(channel.Target{Channel: rt.ID, Model: st.info.Model})
			st.entry.Attempts = append(st.entry.Attempts, requestlog.Attempt{ChannelID: rt.ID, ChannelName: rt.Name, StatusCode: 502})
			return edgeFailure(), ""
		}
	}
	if inspect && protocol.NeedsToolCompat(st.dialect, rt.Dialect(st.dialect, st.info.Model), st.body, st.toolPolicy(rt)) {
		delegate = false
	}
	if rt.Plugin != nil && rt.Plugin.CustomProtocol() {
		return g.attemptCustom(w, r, st, rt, tier) // custom.go
	}
	upDialect := rt.Dialect(st.dialect, st.info.Model)
	upstreamModel, _ := rt.UpstreamModel(st.info.Model)
	if st.job != nil {
		upDialect, upstreamModel = st.job.Dialect, st.job.Model
	}
	att := requestlog.Attempt{ChannelID: rt.ID, ChannelName: rt.Name, RequestedEffort: st.requestedEffort}
	target := channel.Target{Channel: rt.ID, Model: st.info.Model}
	attStart := time.Now()
	st.entry.ChannelID, st.entry.ChannelName, st.entry.UpstreamModel = &rt.ID, &rt.Name, &upstreamModel
	st.entry.ChannelTier = string(tier)
	st.entry.ServedModel = st.info.Model
	defer func() {
		if st.edge != nil {
			att.EntryNode = st.edge.node.ID
			if att.ExecutionNode == "" {
				att.ExecutionNode = "master"
			}
		}
		att.DurationMs = time.Since(attStart).Milliseconds()
		st.entry.Attempts = append(st.entry.Attempts, att)
	}()
	fail := func(e *protocol.GatewayError, class string, health bool) (*protocol.GatewayError, string) {
		att.EffortRejected = class == retryEffort
		c := e.Class
		att.ErrorClass = &c
		if att.StatusCode == 0 {
			att.StatusCode = e.Status
		}
		if health {
			g.healthFailure(st, rt, e, att.StatusCode)
		} else {
			g.reg.Breaker.Release(target)
		}
		return e, class
	}

	var body []byte
	if st.job != nil && st.job.Prepared {
		// Already converted, adjusted for retry and transformed by Master.
		body = st.job.Body
		if _, _, err := st.adaptTools(rt, upDialect); err != nil {
			g.reg.Breaker.Release(target)
			return convertError(err), ""
		}
	} else if st.multipart == nil && (!delegate || prepare) {
		var warnings []string
		var err error
		convertStart := time.Now()
		body, warnings, err = st.buildBody(rt, upDialect, upstreamModel)
		if st.edge != nil || st.job != nil {
			st.endStage(stageConvert, convertStart)
		}
		if err != nil {
			g.reg.Breaker.Release(target)
			return convertError(err), ""
		}
		if st.stripReasoning {
			body = protocol.StripReasoning(upDialect, body)
		}
		if st.retryEffort != "" {
			original := protocol.LogEffort(upDialect, body)
			body, err = protocol.WithEffort(upDialect, body, st.retryEffort)
			if err != nil {
				g.reg.Breaker.Release(target)
				return convertError(err), ""
			}
			warnings = append(warnings, "upstream_rejected_effort("+original+"->"+st.retryEffort+")")
		}
		st.setWarnings(warnings)
		k := st.affinity.PromptCacheKey()
		if st.job != nil {
			k = st.job.CacheKey
		}
		if k != "" && openAIText(upDialect) {
			// Session affinity's per-conversation prompt_cache_key (every
			// attempt, before plugin hooks so they see and sign the final body).
			if body, err = protocol.SetPromptCacheKey(body, k); err != nil {
				g.reg.Breaker.Release(target)
				return convertError(err), ""
			}
		}
	}

	base, stopBase := g.upstreamContext(r, st)
	defer stopBase()
	ctx, cancel := context.WithCancelCause(base)
	defer cancel(nil)
	var ov *channel.RequestOverride
	if transform {
		headers := map[string]string{}
		for k, v := range rt.Config.Headers {
			headers[k] = v
		}
		env := rt.PluginEnv(g.reg.HTTPFor(rt), g.opts.UserAgent)
		hreq := plugin.UpstreamRequest{Dialect: upDialect, Path: rt.DefaultPath(upDialect), Headers: headers, Body: body}
		var out *plugin.UpstreamRequest
		var err error
		hookStart := time.Now()
		if st.multipart != nil {
			// transformRequest only applies to JSON bodies (phase7-api.md §1).
			out, err = rt.Plugin.RunSignHook(ctx, env, hreq)
		} else {
			out, err = rt.Plugin.RunHooks(ctx, env, hreq)
		}
		if st.multipart == nil || rt.Plugin.SignsRequests() {
			st.endStage(stagePlugin, hookStart)
		}
		if err != nil {
			msg := err.Error()
			var pe *engine.Error
			if errors.As(err, &pe) {
				msg = pe.Message
			}
			return fail(protocol.NewError(protocol.ErrPluginError, "channel plugin hook failed: "+protocol.Redact(msg)), routing.RetryServerError, true)
		}
		if st.multipart == nil {
			body = out.Body
		}
		ov = &channel.RequestOverride{Path: out.Path, Headers: out.Headers, SkipAuth: rt.Plugin.SignsRequests()}
	}
	if p := st.affinity.PassHeaders(); p != nil {
		// Session headers of the applying affinity rule (every attempt).
		if ov == nil {
			ov = &channel.RequestOverride{}
		}
		ov.Pass = p
	}
	if name, v := st.affinity.SessionHeader(); name != "" && openAIText(upDialect) {
		// Session header of the applying affinity rule, unless the request
		// already carries it (channel config, plugin hook, passed client header).
		if ov == nil {
			ov = &channel.RequestOverride{}
		}
		ov.Fill = map[string]string{name: v}
	}
	if delegate {
		return g.delegate(r, st, rt, upDialect, upstreamModel, ov, body, &att, fail)
	}
	var req *http.Request
	var err error
	if st.multipart != nil {
		// A fresh streamed encoding per attempt (retries replay the spooled body).
		mbody, length, stop, perr := st.multipart.stream(upstreamModel)
		if perr != nil {
			g.log.ErrorContext(r.Context(), "encode image request failed", "err", perr)
			return fail(protocol.NewError(protocol.ErrInternal, "failed to build upstream request"), "", false)
		}
		defer stop()
		req, err = rt.NewRequestBody(ctx, upDialect, mbody, st.multipart.contentType(), length, r.Header, g.opts.UserAgent, ov)
	} else {
		if st.job != nil {
			req, err = http.NewRequestWithContext(ctx, http.MethodPost, st.job.URL, bytes.NewReader(body))
			if err == nil {
				req.Header = st.job.Header
			}
		} else {
			req, err = rt.NewRequest(ctx, upDialect, body, r.Header, g.opts.UserAgent, ov)
		}
	}
	if err != nil {
		return fail(protocol.NewError(protocol.ErrInternal, "failed to build upstream request"), "", false)
	}
	if rt.Config.GzipRequests && st.multipart == nil && (rt.Plugin == nil || !rt.Plugin.SignsRequests()) && (st.dialect == protocol.OpenAIChat || st.dialect == protocol.OpenAIResponses || st.dialect == protocol.Anthropic) {
		gzipUpstream(req, body, st.compression)
	}
	// Record the final JSON after conversion and plugin hooks, per attempt.
	att.UpstreamEffort = protocol.LogEffort(upDialect, body)
	st.sentEffort = att.UpstreamEffort
	if st.retryEffort != "" && st.sentEffort != st.retryEffort {
		att.UpstreamEffort = ""
		return fail(protocol.NewError(protocol.ErrUpstreamBadRequest, "plugin changed retry effort"), "", false)
	}
	errHeaderTimeout := errors.New("upstream header timeout")
	stopTimer := rt.HeaderTimer(func() { cancel(errHeaderTimeout) })
	headerStart := time.Now()
	var connectionTime atomic.Pointer[time.Time]
	if st.job != nil {
		trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { now := time.Now(); connectionTime.Store(&now) }}
		req = req.WithContext(httptrace.WithClientTrace(req.Context(), trace))
	}
	resp, err := g.reg.Do(rt, req)
	if connected := connectionTime.Load(); connected != nil {
		st.timing.add(stageConnect, connected.Sub(headerStart))
		headerStart = *connected
	}
	st.endStage(stageHeaders, headerStart)
	stopTimer()
	if err != nil {
		switch {
		case r.Context().Err() != nil:
			return fail(protocol.NewError(protocol.ErrClientClosed, "client closed request"), "", false)
		case errors.Is(context.Cause(ctx), errHeaderTimeout):
			return fail(protocol.NewError(protocol.ErrUpstreamTimeout, fmt.Sprintf("upstream did not respond within %s", rt.Timeout())), routing.RetryTimeout, true)
		case errors.Is(err, netguard.ErrBlocked):
			return fail(protocol.NewError(protocol.ErrUpstreamUnavailable, "upstream address blocked by network policy"), routing.RetryNetwork, true)
		default:
			return fail(protocol.NewError(protocol.ErrUpstreamUnavailable, "upstream connection failed"), routing.RetryNetwork, true)
		}
	}
	defer resp.Body.Close()
	att.StatusCode = resp.StatusCode
	ttft := st.markFirstByte()
	firstByte := time.Since(attStart) // upstream time to first byte (headers)

	if resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			g.reg.ReportAuthFailure(rt.ID, resp.StatusCode)
		}
		st.retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		e, class, health := classifyUpstream(resp.StatusCode, raw)
		if (resp.StatusCode == 400 || resp.StatusCode == 422) && class == routing.RetryClientError && st.effortRejection(raw) {
			class = retryEffort
		}
		return fail(e, class, health)
	}

	var gerr *protocol.GatewayError
	var class string
	if protocol.IsAudio(st.dialect) {
		// Passthrough by response type: SSE, binary audio or JSON / text.
		gerr, class = g.audioResponse(w, r, st, rt, resp, upDialect, upstreamModel, ttft, fail)
	} else if st.info.Stream && (!protocol.IsImages(st.dialect) || strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream")) {
		// Image models without streaming support (dall-e-*) may answer a
		// stream request with plain JSON: that is served as a unary response.
		// The upstream accepted the request: that is the channel's success
		// (a long stream must not hold a half-open probe slot until it ends);
		// a later mid-stream error is recorded as a failure on top.
		g.reg.Breaker.Success(target)
		gerr, class = g.stream(w, r, st, rt, resp, upDialect, upstreamModel, ttft, fail)
	} else {
		gerr, class = g.unary(w, st, rt, resp, upDialect, upstreamModel, ttft, fail)
	}
	if gerr == nil {
		if openAIText(upDialect) || upDialect == protocol.Anthropic {
			reported := st.entry.Usage.ReasoningReported
			att.ReasoningReported = &reported
		}
		st.upstreamTTFB = firstByte
		g.latency.Observe(rt.ID, st.info.Model, firstByte)
	}
	return gerr, class
}

// openAIText reports whether an upstream dialect is OpenAI Chat or Responses:
// the requests session affinity's inject options apply to. Completions are
// excluded on purpose (phase14-api.md §5): FIM upstreams know neither
// prompt_cache_key nor session headers, and a strict upstream may reject the
// unknown field.
func openAIText(dialect string) bool {
	return dialect == protocol.OpenAIChat || dialect == protocol.OpenAIResponses
}

// classifyUpstream classifies an upstream error response by status and body.
// A context-window error is the client's input, whatever status the upstream
// (or a proxy in front of it) used: it is returned as 400
// context_length_exceeded, never retried on another channel and never counted
// against the channel's health. Rate limits and credential errors keep their
// status-based class.
func classifyUpstream(status int, raw []byte) (*protocol.GatewayError, string, bool) {
	msg := "upstream: " + protocol.UpstreamErrorMessage(raw)
	if protocol.IsReasoningVerificationError(raw) {
		// Reasoning in the history the upstream cannot verify (made by another
		// pool account, …): the request is retried without it; never a
		// channel failure, whatever status the upstream used.
		e := protocol.NewError(protocol.ErrUpstreamBadRequest, msg)
		e.Status = http.StatusBadRequest
		return e, retryReasoning, false
	}
	if status != http.StatusTooManyRequests && status != http.StatusUnauthorized && status != http.StatusForbidden &&
		protocol.IsContextLengthError(raw) {
		return protocol.NewError(protocol.ErrContextLengthExceeded, msg), "", false
	}
	return classifyStatus(status, msg)
}

// classifyStatus maps an upstream error status to the gateway error, its retry
// class ("" = do not try another channel) and whether it counts against the
// channel's health.
func classifyStatus(status int, msg string) (*protocol.GatewayError, string, bool) {
	switch {
	case status == 401 || status == 403:
		return protocol.NewError(protocol.ErrUpstreamAuth, "upstream rejected the channel credentials"), routing.RetryAuthError, true
	case status == 429:
		return protocol.NewError(protocol.ErrUpstreamRateLimited, msg), routing.RetryRateLimit, true
	case status == 408:
		return protocol.NewError(protocol.ErrUpstreamTimeout, msg), routing.RetryTimeout, true
	case status >= 500:
		return protocol.NewError(protocol.ErrUpstreamUnavailable, msg), routing.RetryServerError, true
	case status == 404:
		// Often a channel-specific model mapping problem: try another channel.
		return protocol.NewError(protocol.ErrModelNotFound, msg), routing.RetryNotFound, false
	case status < 400:
		return protocol.NewError(protocol.ErrUpstreamInvalid, "unexpected upstream redirect"), routing.RetryServerError, true
	default:
		// Other 4xx: retried only when client_error is enabled (not by default),
		// and never counted against the channel's health.
		e := protocol.NewError(protocol.ErrUpstreamBadRequest, msg)
		e.Status = status
		if status == 422 {
			e.Status = http.StatusBadRequest
		}
		return e, routing.RetryClientError, false
	}
}

type failFunc func(*protocol.GatewayError, string, bool) (*protocol.GatewayError, string)

func (g *Gateway) writeHeaders(w http.ResponseWriter, st *reqState, contentType string) {
	h := w.Header()
	h.Set("Content-Type", contentType)
	if len(st.warnings) > 0 {
		h.Set("X-OmniGate-Compat-Warnings", strings.Join(st.warnings, ","))
	}
	if strings.HasPrefix(contentType, "text/event-stream") {
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
	}
	w.WriteHeader(http.StatusOK)
	st.written = true
}

func (g *Gateway) unary(w http.ResponseWriter, st *reqState, rt *channel.Runtime, resp *http.Response, upDialect, upstreamModel string, ttft int64, fail failFunc) (*protocol.GatewayError, string) {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, g.opts.MaxRespBytes+1))
	if err != nil {
		return fail(protocol.NewError(protocol.ErrUpstreamUnavailable, "failed to read upstream response"), routing.RetryNetwork, true)
	}
	if int64(len(raw)) > g.opts.MaxRespBytes {
		return fail(protocol.NewError(protocol.ErrUpstreamInvalid, "upstream response too large"), "", false)
	}
	// A 2xx body that is only an error object (some proxies send upstream
	// errors with status 200) is that error, not a response.
	if _, isErr := protocol.UpstreamError(raw); isErr && !protocol.HasResponsePayload(raw) {
		if st.effortRejection(raw) {
			return fail(protocol.NewError(protocol.ErrUpstreamBadRequest, protocol.UpstreamErrorMessage(raw)), retryEffort, false)
		}
		e, class, health := classifyUpstream(http.StatusBadGateway, raw)
		return fail(e, class, health)
	}
	var out []byte
	var usage protocol.Usage
	var ok bool
	switch {
	case protocol.IsImages(st.dialect):
		// Token usage when reported (gpt-image-*), otherwise only the image
		// count is billed (never estimated).
		out = raw
		usage, _, err = protocol.UsageFromImagesResponse(raw)
	case upDialect == st.dialect:
		out = raw
		switch upDialect {
		case protocol.OpenAIChat, protocol.OpenAIEmbeddings:
			usage, ok = protocol.UsageFromChatResponse(raw)
		case protocol.Rerank:
			usage, ok, err = protocol.UsageFromRerankResponse(raw)
		case protocol.Anthropic:
			usage, ok = protocol.UsageFromAnthropicResponse(raw)
		case protocol.OpenAIResponses:
			usage, ok = protocol.UsageFromResponsesResponse(raw)
		case protocol.OpenAICompletions:
			usage, ok = protocol.UsageFromCompletionResponse(raw)
		}
		if !ok {
			// Billing uses reported usage only (ADR-0006): no estimate.
			g.log.Warn("upstream response without usage: not billed by tokens", "request_id", st.entry.RequestID, "channel", rt.Name, "model", st.info.Model)
		}
	default:
		out, usage, err = protocol.ConvertResponse(st.dialect, upDialect, raw, st.info.Model)
	}
	if err != nil {
		return fail(protocol.NewError(protocol.ErrUpstreamInvalid, "upstream returned a malformed response"), routing.RetryServerError, true)
	}
	out = st.tools.Restore(out)
	st.noteRouteResponse(out, false)
	g.reg.Breaker.Success(channel.Target{Channel: rt.ID, Model: st.info.Model})
	g.writeHeaders(w, st, "application/json")
	if _, writeErr := w.Write(out); writeErr == nil && st.controlResponse != nil {
		st.controlResponse.Observe(out)
		st.controlResponse.Finish()
	}
	st.entry.StatusCode = http.StatusOK
	st.entry.TTFTMs = &ttft
	st.entry.Usage = usage
	return nil, ""
}

func (g *Gateway) stream(w http.ResponseWriter, r *http.Request, st *reqState, rt *channel.Runtime, resp *http.Response, upDialect, upstreamModel string, ttft int64, fail failFunc) (*protocol.GatewayError, string) {
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		// Some proxies answer a stream request whose upstream failed before the
		// first event with 200 and a JSON error body (seen with Responses
		// WebSocket transports): classify it like the error it carries.
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		if _, ok := protocol.UpstreamError(raw); ok {
			if st.effortRejection(raw) {
				return fail(protocol.NewError(protocol.ErrUpstreamBadRequest, protocol.UpstreamErrorMessage(raw)), retryEffort, false)
			}
			e, class, health := classifyUpstream(http.StatusBadGateway, raw)
			return fail(e, class, health)
		}
		return fail(protocol.NewError(protocol.ErrUpstreamInvalid, "upstream did not return an event stream (content-type "+ct+")"), routing.RetryServerError, true)
	}
	var proc protocol.StreamProcessor
	var err error
	if protocol.IsImages(st.dialect) {
		proc = protocol.NewImageStreamProcessor()
	} else if protocol.IsAudio(st.dialect) {
		proc = protocol.NewAudioStreamProcessor(st.dialect, st.info.Characters)
	} else {
		proc, err = protocol.NewStreamProcessor(st.dialect, upDialect, st.info.Model, st.info.IncludeUsage)
	}
	if err != nil {
		return fail(protocol.NewError(protocol.ErrInternal, err.Error()), "", false)
	}
	proc = st.tools.Stream(proc)
	flusher, _ := w.(http.Flusher)

	// Abort if the upstream goes silent for StreamIdle.
	idle := time.AfterFunc(g.opts.StreamIdle, func() { resp.Body.Close() })
	defer idle.Stop()

	reader := protocol.NewSSEReader(resp.Body)
	var firstByte *int64
	// gone: the client hung up and the stream is only read for its usage.
	var dirty, gone bool
	emit := func(b []byte) bool {
		if len(b) == 0 || gone {
			return true
		}
		st.noteRouteResponse(b, true)
		if !st.written {
			g.writeHeaders(w, st, "text/event-stream; charset=utf-8")
			t := st.markFirstByte()
			firstByte = &t
			st.delivered.Store(true)
		}
		if _, err := w.Write(b); err != nil {
			return false
		}
		dirty = true
		return true
	}
	flush := func() {
		if dirty && !gone && flusher != nil {
			flusher.Flush()
		}
		dirty = false
	}

	var streamErr *protocol.GatewayError
	streamClass := routing.RetryServerError // malformed or incomplete stream
	for {
		// Events that arrived together leave together: flush only before
		// waiting for the network.
		if !reader.Pending() {
			flush()
		}
		waitStart := st.beforeOutput()
		ev, err := reader.Next()
		st.endStage(stageStream, waitStart)
		if err == io.EOF {
			break
		}
		if err != nil && proc.Done() {
			// The terminal event already reached the client; clients such as
			// Codex hang up right after it. That is a complete response.
			break
		}
		if err != nil {
			if r.Context().Err() != nil {
				streamErr = protocol.NewError(protocol.ErrClientClosed, "client closed stream")
			} else {
				streamErr = protocol.NewError(protocol.ErrUpstreamInvalid, "upstream stream interrupted")
				streamClass = routing.RetryNetwork
			}
			break
		}
		idle.Reset(g.opts.StreamIdle)
		if st.drain > 0 && st.written && r.Context().Err() != nil {
			gone = true
		}
		if ev.IsComment() && upDialect != st.dialect {
			continue
		}
		if !st.written && (ev.Name == "error" || ev.Name == "response.failed" || (ev.Name == "" && bytes.Contains(ev.Data, []byte(`"error"`)))) && st.effortRejection(ev.Data) {
			return fail(protocol.NewError(protocol.ErrUpstreamBadRequest, "upstream rejected reasoning effort"), retryEffort, false)
		}
		out, perr := proc.Process(ev)
		if perr != nil {
			if protocol.IsContextLengthMessage(perr.Error()) {
				// An in-stream context-window error is the client's input.
				streamErr, streamClass = protocol.NewError(protocol.ErrContextLengthExceeded, perr.Error()), ""
			} else {
				streamErr = protocol.NewError(protocol.ErrUpstreamInvalid, perr.Error())
			}
			break
		}
		if !emit(out) {
			if !proc.Done() {
				if st.drain > 0 {
					gone = true
					continue
				}
				streamErr = protocol.NewError(protocol.ErrClientClosed, "client closed stream")
			}
			break
		}
		if st.controlResponse != nil && !gone {
			st.controlResponse.Observe(ev.Data)
		}
		if proc.Done() && !protocol.IsImages(st.dialect) && !protocol.IsAudio(st.dialect) {
			// A text protocol's terminal event already contains its final usage.
			// Responses-compatible proxies may append a Chat [DONE] sentinel;
			// parsing that as JSON would revoke a completed answer's billing.
			// Media streams retain their own lifecycle (e.g. multiple images
			// can each emit a completed event in a single request).
			break
		}
	}
	if streamErr == nil {
		emit(proc.Finish())
		if !proc.Done() {
			streamErr = protocol.NewError(protocol.ErrUpstreamInvalid, "upstream stream ended without a terminal event")
		}
	}
	if gone {
		streamErr = protocol.NewError(protocol.ErrClientClosed, "client closed stream")
	}
	if streamErr == nil && st.controlResponse != nil {
		st.controlResponse.Finish()
	}

	// Only the usage the upstream reported is billed (ADR-0006): an estimate
	// from the request size ignores prompt caching and overcharged by orders
	// of magnitude.
	usage, ok := proc.Usage()
	if !ok && streamErr == nil && !protocol.IsImages(st.dialect) && !protocol.IsAudio(st.dialect) {
		g.log.Warn("upstream stream without usage: not billed by tokens", "request_id", st.entry.RequestID, "channel", rt.Name, "model", st.info.Model)
	}

	if streamErr != nil && !st.written {
		// Nothing reached the client: safe to try another channel.
		if streamErr.Class == protocol.ErrClientClosed || streamErr.Class == protocol.ErrContextLengthExceeded {
			return fail(streamErr, "", false)
		}
		return fail(streamErr, streamClass, true)
	}
	if streamErr != nil && streamErr.Class != protocol.ErrClientClosed {
		emit(protocol.EncodeStreamError(st.dialect, streamErr))
		if streamErr.Class != protocol.ErrContextLengthExceeded {
			g.reg.Breaker.Failure(channel.Target{Channel: rt.ID, Model: st.info.Model}, channel.FailTransient, streamErr.Message, 0)
		}
	}
	flush()
	st.entry.StatusCode = http.StatusOK
	if streamErr != nil {
		c, m := streamErr.Class, streamErr.Message
		st.entry.ErrorClass, st.entry.ErrorMessage = &c, &m
		if c == protocol.ErrClientClosed {
			st.entry.StatusCode = 499
		}
	}
	if firstByte != nil {
		st.entry.TTFTMs = firstByte
	} else {
		st.entry.TTFTMs = &ttft
	}
	st.entry.Usage = usage
	// The response is committed: report success to the caller even on a
	// mid-stream error (it was delivered in-band and logged above).
	return nil, ""
}

// finish prices the request, settles billing and writes the log entry.
func (g *Gateway) finish(st *reqState, gerr *protocol.GatewayError) {
	e := st.entry
	end := st.timing.now()
	e.DurationMs = end.at.Sub(st.start).Milliseconds()
	if st.edge != nil {
		// Include ingress upload and handshake time without changing pricing timestamps.
		extra := st.edge.meta.Elapsed.Milliseconds()
		e.DurationMs += extra
		if e.TTFTMs != nil {
			*e.TTFTMs += extra
		}
	}
	if e.TTFTMs != nil && !st.firstByte.at.IsZero() {
		end = st.firstByte
	}
	e.Timing = end.since(timingPoint{at: st.start})
	if st.edge != nil {
		m := st.edge.meta
		if m.ProfilesV1 && m.Upload >= 0 && m.Upload <= m.Elapsed && m.Parse >= 0 && m.Parse <= m.Elapsed-m.Upload {
			upload, parse := m.Upload.Milliseconds(), m.Parse.Milliseconds()
			acquire := m.Elapsed.Milliseconds() - upload - parse
			e.Timing.UploadMs, e.Timing.ParseMs, e.Timing.AcquireMs = &upload, &parse, &acquire
		} else {
			e.Timing.GatewayMs += m.Elapsed.Milliseconds()
		}
	}
	if gerr != nil {
		c, m := gerr.Class, gerr.Message
		e.ErrorClass, e.ErrorMessage, e.StatusCode = &c, &m, gerr.Status
	}
	if o := st.affinity.Outcome(); o != "" {
		// The rule name and outcome only; never the session value.
		rule := st.affinity.Rule
		e.Affinity, e.AffinityRule = &o, &rule
	}
	if e.ChannelTier == string(channel.TierOwn) || e.ChannelTier == string(channel.TierShared) || st.raw != nil && st.raw.task != nil {
		// Own and shared channels are never billed (phase5-api.md §1): no
		// charge, no quota usage, no cost; a hold taken for a platform attempt
		// of this request is released. Task lookups are not billed either.
		e.Charge, e.QuotaCharge, e.Cost = 0, 0, 0
		e.SellPriceID, e.CostPriceID, e.SubscriptionID = nil, nil, nil
		g.settle(st, 0, st.reserved, nil, nil)
		g.logs.Add(e)
		return
	}
	// A stream that failed on the upstream side after the response was
	// committed (interrupted, malformed, no terminal event, in-band error) is
	// not billed: the client did not get a complete answer. A client hang-up
	// is billed by the usage the upstream reported.
	streamFailed := gerr == nil && e.ErrorClass != nil && *e.ErrorClass != protocol.ErrClientClosed
	succeeded := !streamFailed && (gerr == nil && e.StatusCode > 0 && e.StatusCode < 500 || (e.StatusCode == 499 && (!e.Usage.IsZero() || st.raw != nil && st.written)))
	ctx := context.Background()
	// Billing and quotas follow the model that actually served the request.
	served := e.Model
	if e.ServedModel != "" {
		served = e.ServedModel
	}
	var hostingBase *money.Amount
	if succeeded && e.ChannelID != nil {
		if sell, err := g.prices.Lookup(ctx, pricing.KindSell, served, nil, st.start); err == nil && sell != nil {
			// Sell price × schedule multiplier at the request start × the
			// user group's multiplier (phase8-api.md §1.1, §3).
			sell, group := memberPrice(sell, st.start, st.groupMultiplier(), st.walletRate())
			e.SellPriceID = &sell.ID
			var err error
			if e.Charge, err = sell.Compute(e.Usage, st.start, group); err != nil {
				g.log.Error("charge computation failed: request not charged", "request_id", e.RequestID, "model", served, "err", err)
			}
			if st.hosting != nil && st.hosting.ShareBPS > 0 {
				base, err := sell.ListAmount(e.Usage)
				if err != nil {
					g.log.Error("hosting base computation failed", "request_id", e.RequestID, "err", err)
				} else if base > 0 {
					hostingBase = &base
				}
			}
			m := pricing.Product(sell.ScheduleMultiplier(st.start), group)
			e.PriceMultiplier = &m
			// The context-length tier selected by the actual usage
			// (phase10-api.md §1).
			e.PriceTier = sell.AppliedTier(e.Usage)
		}
		if e.UpstreamModel != nil {
			if cost, err := g.prices.Lookup(ctx, pricing.KindCost, *e.UpstreamModel, e.ChannelID, st.start); err == nil && cost != nil {
				// Cost prices follow their own schedule but never the group.
				e.CostPriceID = &cost.ID
				e.Cost, _ = cost.Compute(e.Usage, st.start, pricing.One)
			}
		}
	} else {
		// ADR-0006: failed requests (including failed retries) are never charged.
		e.Charge = 0
	}
	if st.subscription != nil {
		// Covered by a plan: count against its quotas instead of the wallet.
		e.QuotaCharge, e.Charge = e.Charge, 0
		var quota *subscription.RecordInput
		if succeeded && st.auth != nil && g.quota != nil {
			quota = &subscription.RecordInput{SubscriptionID: *st.subscription, RequestID: e.RequestID, Model: served, Usage: e.Usage,
				Charge: e.QuotaCharge, At: st.start, Billing: st.billingCtx(served)} // custom.go
		}
		// A fallback may have moved the request from the wallet to a plan:
		// the hold is released.
		g.settle(st, 0, st.reserved, quota, hostingBase)
		g.logs.Add(e)
		return
	}
	if succeeded && e.StatusCode >= 200 && e.StatusCode < 300 && e.Charge > 0 && st.auth != nil && chatHold(st.dialect) {
		g.holds.observe(st.holdKey(served), time.Now(), e.Usage)
	}
	g.settle(st, e.Charge, e.SellPriceID != nil || st.reserved, nil, hostingBase)
	g.logs.Add(e)
}

// settle finalizes a request in the background: the wallet (when wallet is
// set: a charge or a hold to release) and the usage counters of the request
// limits in one transaction (phase8-api.md §2.2), then the plan quota usage
// (quota, when set). Failures are retried and finally journaled for replay
// (settlement.go, ADR-0010).
func (g *Gateway) settle(st *reqState, charge money.Amount, wallet bool, quota *subscription.RecordInput, hostingBase *money.Amount) {
	if st.auth == nil {
		return
	}
	var rec *limits.Recorder
	if g.opts.Usage != nil && st.group != nil && (st.edge == nil || !st.edge.ambiguous) {
		// rpd counts requests that passed the request limits and reached an
		// upstream channel.
		rec = g.opts.Usage.Recorder(limits.Usage{UserID: st.auth.UserID, Key: st.auth.Key, Group: st.group, At: st.start,
			Counted: st.counted && len(st.entry.Attempts) > 0, Charge: charge})
	}
	if !wallet && rec == nil && quota == nil && hostingBase == nil {
		return
	}
	s := &Settlement{RequestID: st.entry.RequestID, UserID: st.auth.UserID, Wallet: wallet, Charge: charge, Quota: quota}
	if h := st.hosting; h != nil && h.ShareBPS > 0 && st.entry.ChannelID != nil &&
		hostingBase != nil {
		s.Hosting = &hostingCredit{ChannelID: *st.entry.ChannelID, UserID: h.UserID, ShareBPS: h.ShareBPS, Quota: quota != nil, Base: hostingBase}
	}
	if rec != nil {
		s.Increments = rec.Increments()
	}
	if st.classifier || st.edge != nil && st.edge.receipt {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := g.applySettlement(ctx, s, rec); err == nil {
			if st.edge != nil {
				st.edge.acked = true
			}
			return
		} else {
			st.settlementPending = true
			g.log.Warn("synchronous settlement pending", "request_id", s.RequestID, "err", err)
		}
	}
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		g.runSettlement(s, rec)
	}()
}

// checkRequestLimits applies the user group's rpm and rpd (every tier).
func (g *Gateway) checkRequestLimits(r *http.Request, st *reqState) *protocol.GatewayError {
	if g.opts.Usage == nil || st.group == nil {
		return nil
	}
	d, err := g.opts.Usage.CheckRequest(r.Context(), st.auth.UserID, st.group, st.start)
	if err != nil {
		g.log.ErrorContext(r.Context(), "request limit check failed", "err", err)
		return protocol.NewError(protocol.ErrInternal, "internal error")
	}
	if d != nil {
		return denial(d)
	}
	st.counted = true
	return nil
}

// checkSpend applies the spend limits before the first platform attempt of a
// wallet-paid request and returns the smallest remaining amount (nil = none).
func (g *Gateway) checkSpend(r *http.Request, st *reqState) (*money.Amount, *protocol.GatewayError) {
	if g.opts.Usage == nil || st.group == nil {
		return nil, nil
	}
	remaining, d, err := g.opts.Usage.CheckSpend(r.Context(), st.auth.UserID, st.auth.Key, st.group, st.start)
	if err != nil {
		g.log.ErrorContext(r.Context(), "spend limit check failed", "err", err)
		return nil, protocol.NewError(protocol.ErrInternal, "internal error")
	}
	if d != nil {
		return nil, denial(d)
	}
	return remaining, nil
}

func denial(d *limits.Denial) *protocol.GatewayError {
	class := protocol.ErrRateLimited
	switch d.Code {
	case limits.CodeRequestLimit:
		class = protocol.ErrUserRequestLimit
	case limits.CodeSpendLimit:
		class = protocol.ErrSpendLimit
	}
	e := protocol.NewError(class, d.Message)
	e.RetryAfter = d.RetryAfter
	return e
}

// CollapseDuplicateV1 rewrites "/v1/v1/…" to "/v1/…". Anthropic SDK clients
// append "/v1/messages" to their base URL, so users who configure the OpenAI
// style base URL ("…/v1") end up requesting "/v1/v1/messages"; accept both.
func CollapseDuplicateV1(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/v1/") {
			r.URL.Path = strings.TrimPrefix(r.URL.Path, "/v1")
			if r.URL.RawPath != "" {
				r.URL.RawPath = strings.TrimPrefix(r.URL.RawPath, "/v1")
			}
		}
		next.ServeHTTP(w, r)
	})
}

// classifyMessage is classifyUpstream for errors known only by their message
// (custom-protocol plugins report status and message).
func classifyMessage(status int, msg string) (*protocol.GatewayError, string, bool) {
	if status != http.StatusTooManyRequests && status != http.StatusUnauthorized && status != http.StatusForbidden &&
		protocol.IsContextLengthMessage(msg) {
		return protocol.NewError(protocol.ErrContextLengthExceeded, msg), "", false
	}
	return classifyStatus(status, msg)
}
