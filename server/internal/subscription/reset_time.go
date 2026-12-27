package subscription

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/audit"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

const ActionResetTimeAdjust = "subscription.reset_time_adjust"

// AdjustResetTimeInput selects the next session boundary, either at a
// specified instant or relative to each existing session's own boundary.
type AdjustResetTimeInput struct {
	Target           Target     `json:"-"`
	Kind             string     `json:"kind"`
	ResetAt          *time.Time `json:"resetAt,omitempty"`
	OffsetMinutes    *int       `json:"offsetMinutes,omitempty"`
	IncludeUnstarted bool       `json:"includeUnstarted,omitempty"`
	Note             string     `json:"note"`
	PreviewKey       string     `json:"previewKey,omitempty"`
}

type ResetTimeChange struct {
	SubscriptionID uuid.UUID  `json:"subscriptionId"`
	UserName       string     `json:"userName"`
	PlanName       string     `json:"planName"`
	RuleID         string     `json:"ruleId"`
	Label          string     `json:"label"`
	Used           string     `json:"used"`
	Before         *time.Time `json:"before"`
	After          time.Time  `json:"after"`
}

type ResetTimeResult struct {
	BulkResult
	ChangedRules   int               `json:"changedRules"`
	NoMatchingRule int               `json:"noMatchingRule"` // subscriptions
	Unstarted      int               `json:"unstarted"`      // skipped windows
	OutOfRange     int               `json:"outOfRange"`
	Unchanged      int               `json:"unchanged"`
	Changes        []ResetTimeChange `json:"changes"`
	PreviewKey     string            `json:"previewKey"`
}

func (h *Handler) adjustResetTime(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Target json.RawMessage `json:"target"`
		AdjustResetTimeInput
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	details := map[string]any{}
	in := body.AdjustResetTimeInput
	in.Target = parseTarget(body.Target, details)
	if len(details) != 0 {
		httpx.WriteError(w, r, invalid(details))
		return
	}
	res, err := h.svc.AdjustResetTime(r.Context(), actor(r), in, dryRun(r), meta(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func (in *AdjustResetTimeInput) validate(now time.Time) error {
	details := map[string]any{}
	validateTarget(in.Target, details)
	in.Note = validateNote(in.Note, details)
	if !ValidCardKind(in.Kind) {
		details["kind"] = "请选择 5h、weekly 或 both"
	}
	if (in.ResetAt == nil) == (in.OffsetMinutes == nil) {
		details["resetAt"] = "请在指定时间和相对调整中选择一种"
	} else if in.ResetAt != nil {
		// Session starts are stored at second precision. Don't allow two
		// successive windows to have the same key.
		t := in.ResetAt.UTC().Truncate(time.Second)
		if !t.After(now) {
			details["resetAt"] = "重置时间必须晚于当前时间"
		}
		in.ResetAt = &t
	} else {
		const maxMinutes = int(maxPeriod / time.Minute)
		if m := *in.OffsetMinutes; m == 0 || m < -maxMinutes || m > maxMinutes {
			details["offsetMinutes"] = "提前或延后的时间须在 1 分钟至 366 天之间"
		}
		if in.IncludeUnstarted {
			details["includeUnstarted"] = "尚未开始的窗口只能指定重置时间"
		}
	}
	if len(details) != 0 {
		return invalid(details)
	}
	return nil
}

// Only session windows have a single movable boundary. Match the compiled
// duration, including equivalent spellings such as 168h and custom rule IDs.
func (in AdjustResetTimeInput) matches(r *compiledRule) bool {
	return r.Window.Kind == WindowSession && cardMatches(in.Kind, r)
}

func (in AdjustResetTimeInput) next(st ruleState, now, end time.Time, res *ResetTimeResult) (time.Time, bool) {
	if st.resetsAt == nil && !in.IncludeUnstarted {
		res.Unstarted++
		return time.Time{}, false
	}
	var next time.Time
	if in.ResetAt != nil {
		next = *in.ResetAt
	} else {
		next = st.resetsAt.Add(time.Duration(*in.OffsetMinutes) * time.Minute)
	}
	switch {
	case !next.After(now) || !next.Before(end):
		res.OutOfRange++
	case st.resetsAt != nil && next.Equal(*st.resetsAt):
		res.Unchanged++
	default:
		return next, true
	}
	return time.Time{}, false
}

type resetTimeUpdate struct {
	sub   uuid.UUID
	rule  string
	start *time.Time
	next  time.Time
}

// AdjustResetTime changes only the current window. It takes the same
// subscription locks as RecordUsage and quota resets, so new usage cannot
// be overwritten by a stale preview or a concurrent edit.
func (s *Service) AdjustResetTime(ctx context.Context, actor Actor, in AdjustResetTimeInput, dry bool, meta RequestMeta) (*ResetTimeResult, error) {
	now := dbTime(s.now())
	if err := in.validate(now); err != nil {
		return nil, err
	}
	var res *ResetTimeResult
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		subs, err := s.targetSubs(ctx, tx, in.Target, now, !dry)
		if err != nil {
			return err
		}
		res = &ResetTimeResult{Changes: []ResetTimeChange{}}
		var keys []usageQuery
		var selected []*loadedSub
		for _, sub := range subs {
			ls, err := compileSub(sub)
			if err != nil {
				return err
			}
			matched := ls.rules[:0]
			for _, r := range ls.rules {
				if in.matches(r) {
					matched = append(matched, r)
					keys = append(keys, usageQuery{sub.ID, r.ID, r.usageSince(sub.StartsAt, now)})
				}
			}
			if len(matched) == 0 {
				res.NoMatchingRule++
				continue
			}
			ls.rules = matched
			selected = append(selected, ls)
		}
		usage, err := loadUsage(ctx, tx, keys)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		var updates []resetTimeUpdate
		// Hash every affected window, including those past the display cap.
		// Usage itself may change between preview and submission.
		digest := sha256.New()
		for _, sub := range selected {
			before := len(updates)
			for _, r := range sub.rules {
				st := r.state(sub.StartsAt, now, usage[usageKey{sub.ID, r.ID}])
				next, ok := in.next(st, now, sub.EndsAt, res)
				if !ok {
					continue
				}
				fmt.Fprintf(digest, "%s/%s/%v/%v/%v\n", sub.ID, r.ID, st.windowStart, st.resetsAt, next)
				updates = append(updates, resetTimeUpdate{sub.ID, r.ID, st.windowStart, next})
				// An administrator may open an unstarted carry window or move
				// its end. Bind the deduction even if no request is made.
				if !dry && st.flexMode == flexDeducted {
					start := st.windowStart
					if start == nil {
						start = ptr(now.Truncate(time.Second))
					}
					r.flex.Next, r.flex.NextEnd = start, &next
					if err := r.flex.save(ctx, tx, sub.ID); err != nil {
						return err
					}
				}
				if len(res.Changes) < maxBulkListed {
					res.Changes = append(res.Changes, ResetTimeChange{
						SubscriptionID: sub.ID, UserName: sub.UserName, PlanName: sub.PlanName,
						RuleID: r.ID, Label: r.DisplayName(), Used: st.used.String(), Before: st.resetsAt, After: next,
					})
				}
			}
			if len(updates) > before {
				ids = append(ids, sub.ID)
			}
		}
		res.BulkResult = *result(ids)
		res.ChangedRules = len(updates)
		res.PreviewKey = fmt.Sprintf("%x", digest.Sum(nil))
		if dry {
			return nil
		}
		if in.PreviewKey != "" && in.PreviewKey != res.PreviewKey {
			return apperr.New(apperr.KindConflict, "reset_preview_changed", "订阅或重置时间已变化，请重新预览")
		}
		if len(updates) == 0 {
			return nil
		}
		for _, u := range updates {
			if u.start == nil {
				// Explicit opt-in for an unopened session. No usage is charged.
				if _, err := tx.Exec(ctx, `INSERT INTO quota_usage
					(subscription_id, rule_id, window_start, used, updated_at, reset_at)
					VALUES ($1,$2,$3,'0',$4,$5)`, u.sub, u.rule, now.Truncate(time.Second), now, u.next); err != nil {
					return err
				}
			} else {
				tag, err := tx.Exec(ctx, `UPDATE quota_usage SET reset_at=$4, updated_at=$5
					WHERE subscription_id=$1 AND rule_id=$2 AND window_start=$3`, u.sub, u.rule, *u.start, u.next, now)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return apperr.VersionConflict()
				}
			}
		}
		return s.rec.Record(ctx, tx, audit.Entry{ActorID: &actor.ID, ActorName: &actor.Name,
			Action: ActionResetTimeAdjust, ResourceType: "subscription", IPPrefix: meta.IPPrefix, RequestID: meta.RequestID,
			Metadata: map[string]any{"target": in.Target.auditJSON(), "kind": in.Kind, "resetAt": in.ResetAt,
				"offsetMinutes": in.OffsetMinutes, "includeUnstarted": in.IncludeUnstarted, "note": in.Note,
				"affected": res.Affected, "changedRules": res.ChangedRules, "subscriptions": res.Subscriptions, "changes": res.Changes}})
	})
	if err != nil {
		return nil, err
	}
	return res, nil
}
