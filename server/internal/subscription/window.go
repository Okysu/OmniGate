package subscription

import (
	"slices"
	"time"
)

// usageRow is one quota_usage row of a (subscription, rule).
type usageRow struct {
	updated time.Time
	start   time.Time
	used    Dec
	resetAt *time.Time // only this window, nil uses the configured duration
}

func (r usageRow) expires(d time.Duration) time.Time {
	if r.resetAt != nil {
		return r.resetAt.UTC()
	}
	return r.start.Add(d).UTC()
}

// ruleState is the current window of one rule of one subscription.
type ruleState struct {
	limit       Dec // effective limit, including this window’s transfer
	flexMode    string
	used        Dec
	windowStart *time.Time // nil: session window not started
	resetsAt    *time.Time // nil: never resets (lifetime) or nothing to reset
	exceeded    bool       // used >= limit
	// retryAt is when the rule admits requests again (only set when exceeded);
	// nil means never (lifetime).
	retryAt *time.Time
}

func ptr[T any](v T) *T { return &v }

// calendarWindow returns the calendar day/week/month containing now in loc.
// Weeks start on Monday.
func calendarWindow(unit string, loc *time.Location, now time.Time) (start, end time.Time) {
	t := now.In(loc)
	y, m, d := t.Date()
	switch unit {
	case "week":
		off := (int(t.Weekday()) + 6) % 7 // Monday = 0
		start = time.Date(y, m, d-off, 0, 0, 0, 0, loc)
		end = time.Date(y, m, d-off+7, 0, 0, 0, 0, loc)
	case "month":
		start = time.Date(y, m, 1, 0, 0, 0, 0, loc)
		end = time.Date(y, m+1, 1, 0, 0, 0, 0, loc)
	default: // day
		start = time.Date(y, m, d, 0, 0, 0, 0, loc)
		end = time.Date(y, m, d+1, 0, 0, 0, 0, loc)
	}
	return start.UTC(), end.UTC()
}

// periodWindow returns the k-th period of length every, aligned to startsAt,
// that contains now (the first period when now precedes startsAt).
func periodWindow(startsAt time.Time, every time.Duration, now time.Time) (start, end time.Time) {
	k := time.Duration(0)
	if now.After(startsAt) {
		k = now.Sub(startsAt) / every
	}
	start = startsAt.Add(k * every)
	return start.UTC(), start.Add(every).UTC()
}

// bucketStart is the rolling-window bucket of t.
func bucketStart(t time.Time) time.Time { return t.UTC().Truncate(rollingBucket) }

// usageSince is the normal lookback. loadUsage also fetches overrides.
func (c *compiledRule) usageSince(startsAt, now time.Time) time.Time {
	switch c.Window.Kind {
	case WindowCalendar:
		s, _ := calendarWindow(c.Window.Unit, c.loc, now)
		return s
	case WindowPeriod, WindowFlow:
		s, _ := periodWindow(startsAt, c.dur, now)
		return s
	case WindowRolling, WindowSession:
		return now.Add(-c.dur)
	default: // lifetime
		return startsAt.UTC()
	}
}

// state computes the rule's current window from its usage rows (any order).
func (c *compiledRule) state(startsAt, now time.Time, rows []usageRow) ruleState {
	st := ruleState{limit: c.limit}
	switch c.Window.Kind {
	case WindowFlow:
		return c.flowState(startsAt, now, rows)
	case WindowCalendar, WindowPeriod, WindowLifetime:
		var start time.Time
		var end *time.Time
		switch c.Window.Kind {
		case WindowCalendar:
			s, e := calendarWindow(c.Window.Unit, c.loc, now)
			start, end = s, &e
		case WindowPeriod:
			s, e := periodWindow(startsAt, c.dur, now)
			start, end = s, &e
		default:
			start = startsAt.UTC()
		}
		for _, r := range rows {
			if r.start.Equal(start) {
				st.used = st.used.Add(r.used)
			}
		}
		st.windowStart, st.resetsAt, st.retryAt = ptr(start), end, end
	case WindowRolling:
		since := now.Add(-c.dur)
		live := make([]usageRow, 0, len(rows))
		for _, r := range rows {
			if r.start.After(since) {
				live = append(live, r)
				st.used = st.used.Add(r.used)
			}
		}
		st.windowStart = ptr(since.UTC())
		if len(live) > 0 {
			slices.SortFunc(live, func(a, b usageRow) int { return a.start.Compare(b.start) })
			st.resetsAt = ptr(live[0].start.Add(c.dur).UTC())
			// Admitted again once enough of the oldest buckets have expired to
			// bring the total below the limit.
			rest := st.used
			for _, r := range live {
				rest = rest.Sub(r.used)
				if rest.Cmp(c.limit) < 0 {
					st.retryAt = ptr(r.start.Add(c.dur).UTC())
					break
				}
			}
		}
	case WindowSession:
		if r, ok := c.activeSession(now, rows); ok {
			st.used = r.used
			st.windowStart = ptr(r.start.UTC())
			st.resetsAt = ptr(r.expires(c.dur))
			st.retryAt = st.resetsAt
		}
		if c.flex != nil {
			c.flex.apply(&st, now)
		}
	}
	st.exceeded = st.used.Cmp(st.limit) >= 0
	if !st.exceeded {
		st.retryAt = nil
	}
	return st
}

// activeSession uses the effective end both for admission and settlement.
// If a request settles after a new window opened, prefer its original
// window. Concurrent first requests can still join a just-opened session.
func (c *compiledRule) activeSession(at time.Time, rows []usageRow) (usageRow, bool) {
	var best usageRow
	found := false
	for _, r := range rows {
		if !r.expires(c.dur).After(at) {
			continue
		}
		if !found || (best.start.After(at) && r.start.Before(best.start)) ||
			(!r.start.After(at) && r.start.After(best.start)) {
			best, found = r, true
		}
	}
	return best, found
}

// recordWindow is the window_start that usage at `at` is added to. rows are the
// rule's rows from loadUsage, including extended sessions.
func (c *compiledRule) recordWindow(startsAt, at time.Time, rows []usageRow) time.Time {
	switch c.Window.Kind {
	case WindowCalendar:
		s, _ := calendarWindow(c.Window.Unit, c.loc, at)
		return s
	case WindowPeriod, WindowFlow:
		s, _ := periodWindow(startsAt, c.dur, at)
		return s
	case WindowRolling:
		return bucketStart(at)
	case WindowSession:
		if r, ok := c.activeSession(at, rows); ok {
			return r.start.UTC()
		}
		// No live session: this request opens one.
		return at.UTC().Truncate(time.Second)
	default:
		return startsAt.UTC()
	}
}
