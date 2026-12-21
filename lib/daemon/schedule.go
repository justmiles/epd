package daemon

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Scheduler: an ordered list of rules mapping days of week plus a time
// window to a baseline, and a default baseline. The first matching rule
// wins; with none matching the default applies. Rules are evaluated in the
// server timezone (settings).
//
// A boundary is any instant where the matching rule (or the default)
// changes. A timer fires at each boundary and switches the active baseline
// with setActiveLocked, which changes only what the baseline slot shows: a
// push on screen stays.
//
// A manual activate_baseline holds until the next boundary; then the
// schedule's choice takes over again. Setting a schedule drops any hold and
// applies immediately.
//
// State is c.sched (persisted as schedule.json).

const scheduleFile = "schedule.json"

// scheduleRule is one rule as agents write it.
type scheduleRule struct {
	Baseline string `json:"baseline"`
	// Days are weekday names ("mon".."sun", or full names); empty = every day.
	Days []string `json:"days,omitempty"`
	// Start and End are "HH:MM" in the server timezone; End may be "24:00".
	// An End at or before Start wraps past midnight (the window belongs to
	// the day it starts on).
	Start string `json:"start"`
	End   string `json:"end"`
}

// scheduleRecord is schedule.json.
type scheduleRecord struct {
	Rules   []scheduleRule `json:"rules"`
	Default string         `json:"default,omitempty"`
	// Hold is a manual activation overriding the schedule until HoldUntil
	// (nil: until the schedule changes, when there is no next boundary).
	Hold      bool       `json:"hold,omitempty"`
	HoldUntil *time.Time `json:"hold_until,omitempty"`
}

func (s scheduleRecord) enabled() bool { return len(s.Rules) > 0 || s.Default != "" }

// compiledRule is a validated scheduleRule.
type compiledRule struct {
	baseline   string
	days       [7]bool // indexed by time.Weekday
	start, end int     // minutes since midnight; end may be 1440
}

var dayNames = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

func parseDay(s string) (time.Weekday, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if len(s) < 3 {
		return 0, false
	}
	d, ok := dayNames[s[:3]]
	if !ok {
		return 0, false
	}
	// Accept "mon", "monday", but not "monxyz".
	full := strings.ToLower(d.String())
	if s != s[:3] && s != full {
		return 0, false
	}
	return d, true
}

// parseClock parses "HH:MM" into minutes since midnight; "24:00" is 1440.
func parseClock(s string) (int, bool) {
	var h, m int
	if n, err := fmt.Sscanf(strings.TrimSpace(s), "%d:%d", &h, &m); n != 2 || err != nil {
		return 0, false
	}
	if len(strings.TrimSpace(s)) != 5 || h < 0 || m < 0 || m > 59 || h > 24 || (h == 24 && m != 0) {
		return 0, false
	}
	return h*60 + m, true
}

func compileRule(i int, r scheduleRule) (compiledRule, error) {
	cr := compiledRule{baseline: r.Baseline}
	bad := func(format string, args ...any) (compiledRule, error) {
		return compiledRule{}, &argError{fmt.Sprintf("rule %d: ", i) + fmt.Sprintf(format, args...)}
	}
	if r.Baseline == "" {
		return bad("baseline is required")
	}
	if len(r.Days) == 0 {
		for d := range cr.days {
			cr.days[d] = true
		}
	}
	for _, s := range r.Days {
		d, ok := parseDay(s)
		if !ok {
			return bad("day %q: use mon, tue, wed, thu, fri, sat or sun", s)
		}
		cr.days[d] = true
	}
	var ok bool
	if cr.start, ok = parseClock(r.Start); !ok || cr.start == 1440 {
		return bad("start %q: use HH:MM (00:00-23:59)", r.Start)
	}
	if cr.end, ok = parseClock(r.End); !ok {
		return bad("end %q: use HH:MM (00:00-24:00)", r.End)
	}
	if cr.start == cr.end {
		return bad("start and end are equal; use 00:00-24:00 for a whole day")
	}
	return cr, nil
}

func compileRules(rules []scheduleRule) ([]compiledRule, error) {
	out := make([]compiledRule, 0, len(rules))
	for i, r := range rules {
		cr, err := compileRule(i, r)
		if err != nil {
			return nil, err
		}
		out = append(out, cr)
	}
	return out, nil
}

// matches reports whether the rule covers local time t.
func (r compiledRule) matches(t time.Time) bool {
	m := t.Hour()*60 + t.Minute()
	day := t.Weekday()
	if r.start < r.end {
		return r.days[day] && m >= r.start && m < r.end
	}
	// Wraps past midnight: the evening of a listed day, or the early
	// morning after one.
	prev := (day + 6) % 7
	return (r.days[day] && m >= r.start) || (r.days[prev] && m < r.end)
}

// evalSchedule returns the index of the first rule matching t (-1 for the
// default) and the baseline it selects.
func evalSchedule(rules []compiledRule, def string, t time.Time) (int, string) {
	for i, r := range rules {
		if r.matches(t) {
			return i, r.baseline
		}
	}
	return -1, def
}

// nextBoundary is the first instant after now where the matching rule
// changes, or nil if it never does (looking 8 days ahead covers a week).
func nextBoundary(rules []compiledRule, def string, now time.Time, loc *time.Location) *time.Time {
	if len(rules) == 0 {
		return nil
	}
	local := now.In(loc)
	y, mo, d := local.Date()
	var cands []time.Time
	for off := -1; off <= 8; off++ {
		for _, r := range rules {
			for _, m := range []int{r.start, r.end} {
				at := time.Date(y, mo, d+off, m/60, m%60, 0, 0, loc)
				if at.After(now) {
					cands = append(cands, at)
				}
			}
		}
	}
	sort.Slice(cands, func(i, j int) bool { return cands[i].Before(cands[j]) })
	cur, _ := evalSchedule(rules, def, local)
	for _, at := range cands {
		if i, _ := evalSchedule(rules, def, at); i != cur {
			at := at
			return &at
		}
	}
	return nil
}

// --- core integration ---

// scheduleState evaluates the schedule now. Caller holds c.mu.
func (c *core) scheduleStateLocked() (rule int, baseline string, next *time.Time) {
	rules, _ := compileRules(c.sched.Rules) // validated when set
	now := c.clock.Now()
	rule, baseline = evalSchedule(rules, c.sched.Default, now.In(c.loc))
	return rule, baseline, nextBoundary(rules, c.sched.Default, now, c.loc)
}

// scheduleStatus is the get_status view of the schedule.
type scheduleStatus struct {
	// CurrentRule is the index of the matching rule; null when the default
	// applies.
	CurrentRule *int       `json:"current_rule"`
	Baseline    string     `json:"baseline"` // what the schedule selects now
	NextChange  *time.Time `json:"next_change,omitempty"`
	ManualHold  bool       `json:"manual_hold"`
	HoldUntil   *time.Time `json:"hold_until,omitempty"`
	Error       string     `json:"error,omitempty"` // last failed scheduled switch
}

// scheduleStatusLocked reports schedule state, or nil without a schedule.
// Caller holds c.mu.
func (c *core) scheduleStatusLocked() *scheduleStatus {
	if !c.sched.enabled() {
		return nil
	}
	rule, baseline, next := c.scheduleStateLocked()
	st := &scheduleStatus{Baseline: baseline, NextChange: next, ManualHold: c.sched.Hold, HoldUntil: c.sched.HoldUntil, Error: c.schedErr}
	if rule >= 0 {
		st.CurrentRule = &rule
	}
	return st
}

// armScheduleLocked schedules the next boundary. Caller holds c.mu.
func (c *core) armScheduleLocked() {
	if c.schedTimer != nil {
		c.schedTimer.Stop()
		c.schedTimer = nil
	}
	if c.closed || !c.sched.enabled() {
		return
	}
	_, _, next := c.scheduleStateLocked()
	if next == nil {
		return
	}
	c.schedTimer = c.clock.AfterFunc(next.Sub(c.clock.Now()), c.onBoundary)
}

// onBoundary ends an expired manual hold and applies the schedule.
func (c *core) onBoundary() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.endExpiredHoldLocked()
	c.mu.Unlock()
	c.applySchedule()
}

// endExpiredHoldLocked drops a manual hold whose end has passed. Caller
// holds c.mu.
func (c *core) endExpiredHoldLocked() {
	if !c.sched.Hold || c.sched.HoldUntil == nil || c.clock.Now().Before(*c.sched.HoldUntil) {
		return
	}
	c.sched.Hold, c.sched.HoldUntil = false, nil
	if err := c.store.writeJSON(scheduleFile, c.sched); err != nil {
		logf("persist schedule: %v", err)
	}
}

// scheduledSwitchLocked returns the baseline the schedule wants active
// when that differs from the active one (and no manual hold applies).
// Caller holds c.mu.
func (c *core) scheduledSwitchLocked() string {
	if !c.sched.enabled() || c.sched.Hold {
		return ""
	}
	_, name, _ := c.scheduleStateLocked()
	if name == "" || name == c.baselines.Active {
		return ""
	}
	if _, ok := c.baselines.Baselines[name]; !ok {
		return ""
	}
	return name
}

// applySchedule re-arms the boundary timer and, unless a manual hold
// applies, switches to the scheduled baseline. A baseline that fails to
// render is not switched to; the error shows in get_status and the switch
// is retried on the next re-render tick. Call without c.mu held.
func (c *core) applySchedule() {
	c.mu.Lock()
	c.armScheduleLocked()
	name := c.scheduledSwitchLocked()
	if name == "" || c.closed {
		c.mu.Unlock()
		return
	}
	src := c.baselines.Baselines[name].Template
	gen, sgen := c.baselineGen, c.schedGen
	c.mu.Unlock()

	out, err := c.renderBaseline(src)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || gen != c.baselineGen || sgen != c.schedGen {
		return // something else changed the active baseline or the schedule meanwhile
	}
	if err != nil {
		c.schedErr = fmt.Sprintf("switching to %q: %v", name, err)
		logf("schedule: %s", c.schedErr)
		c.refreshSlotLocked() // show the current baseline (restore may have left the panel to us)
		return
	}
	c.schedErr = ""
	if err := c.setActiveLocked(name, out.Frame); err != nil {
		logf("schedule: switching to %q: %v", name, err)
	}
}

// holdLocked records a manual activation: it overrides the schedule until
// the next boundary. Caller holds c.mu.
func (c *core) holdLocked() {
	if !c.sched.enabled() {
		return
	}
	_, _, next := c.scheduleStateLocked()
	c.sched.Hold, c.sched.HoldUntil = true, next
	c.schedErr = ""
	if err := c.store.writeJSON(scheduleFile, c.sched); err != nil {
		logf("persist schedule: %v", err)
	}
}

// restoreSchedule loads schedule.json. Caller holds c.mu.
func (c *core) restoreScheduleLocked() {
	if _, err := c.store.readJSON(scheduleFile, &c.sched); err != nil {
		logf("restore schedule: %v", err)
		c.sched = scheduleRecord{}
	}
	c.endExpiredHoldLocked()
}

// --- operations ---

// scheduleInput is the set_schedule argument set.
type scheduleInput struct {
	Rules   []scheduleRule `json:"rules"`
	Default string         `json:"default"`
}

// scheduleView is the set_schedule / get_schedule result.
type scheduleView struct {
	Rules   []scheduleRule  `json:"rules"`
	Default string          `json:"default"`
	Status  *scheduleStatus `json:"status"`
}

func (c *core) scheduleViewLocked() scheduleView {
	rules := c.sched.Rules
	if rules == nil {
		rules = []scheduleRule{}
	}
	return scheduleView{Rules: rules, Default: c.sched.Default, Status: c.scheduleStatusLocked()}
}

func (c *core) getSchedule() scheduleView {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.scheduleViewLocked()
}

// setSchedule replaces the schedule and applies it now, ending any manual
// hold. Rules and default must name saved baselines. No rules and no
// default turns the schedule off (the active baseline stays).
func (c *core) setSchedule(in scheduleInput) (scheduleView, error) {
	if _, err := compileRules(in.Rules); err != nil {
		return scheduleView{}, err
	}
	c.mu.Lock()
	names := []string{in.Default}
	for _, r := range in.Rules {
		names = append(names, r.Baseline)
	}
	for _, n := range names {
		if _, ok := c.baselines.Baselines[n]; n != "" && !ok {
			c.mu.Unlock()
			return scheduleView{}, &argError{fmt.Sprintf("no baseline %q; save it first (list_baselines shows saved names)", n)}
		}
	}
	prev := c.sched
	c.sched = scheduleRecord{Rules: in.Rules, Default: in.Default}
	if err := c.store.writeJSON(scheduleFile, c.sched); err != nil {
		c.sched = prev
		c.mu.Unlock()
		return scheduleView{}, fmt.Errorf("persist schedule: %w", err)
	}
	c.schedGen++
	c.schedErr = ""
	c.mu.Unlock()

	c.applySchedule()
	return c.getSchedule(), nil
}

// scheduledBaselineLocked reports whether the schedule references name.
// Caller holds c.mu.
func (c *core) scheduleUsesLocked(name string) bool {
	if c.sched.Default == name {
		return true
	}
	for _, r := range c.sched.Rules {
		if r.Baseline == name {
			return true
		}
	}
	return false
}
