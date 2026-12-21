package daemon

import (
	"bytes"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/justmiles/epd/lib/panel"
	"github.com/justmiles/epd/lib/render"
)

// Baselines: named templates, one of which is active. The active baseline
// is what the baseline slot (c.current == nil) shows.
//
// State is c.baselines (persisted as baselines.json) plus c.goodFrame, the
// last successful render of the active baseline. A render that fails
// (template error, provider error, overflow) never reaches the panel: the
// slot keeps goodFrame with an error marker overlaid and the error is
// reported in get_status until the next successful render.
//
// The active baseline is re-rendered every c.renderInterval (tick); the
// panel is written only when the frame the slot shows changed.
//
// Explicit activation (activate_baseline) takes the screen: it replaces a
// push. setActiveLocked is the lower-level switch that only changes what
// the slot shows, for callers such as a scheduler that must not drop a push.

// DefaultRenderInterval is how often the active baseline is re-rendered.
const DefaultRenderInterval = 15 * time.Minute

const baselinesFile = "baselines.json"

// baselineDef is one saved baseline.
type baselineDef struct {
	Template string    `json:"template"`
	SavedAt  time.Time `json:"saved_at"`
}

// baselineRecord is baselines.json.
type baselineRecord struct {
	Active     string                 `json:"active,omitempty"`
	Baselines  map[string]baselineDef `json:"baselines"`
	Frame      string                 `json:"frame,omitempty"` // last good frame of the active baseline
	RenderedAt *time.Time             `json:"rendered_at,omitempty"`
	Error      string                 `json:"error,omitempty"` // last render error; "" after a success
	ErrorAt    *time.Time             `json:"error_at,omitempty"`
}

// baselineStatus is the get_status view of the active baseline.
type baselineStatus struct {
	Name       string     `json:"name"`
	RenderedAt *time.Time `json:"rendered_at,omitempty"`
	Error      string     `json:"error,omitempty"`
	ErrorAt    *time.Time `json:"error_at,omitempty"`
}

var baselineName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func checkBaselineName(name string) error {
	if !baselineName.MatchString(name) {
		return &argError{fmt.Sprintf("baseline name %q: use 1-64 letters, digits, '-' or '_'", name)}
	}
	return nil
}

// baselineFrame is what the baseline slot shows: the active baseline's
// last good frame (with the error marker if its last render failed), or
// blank when no baseline is active. Caller holds c.mu.
func (c *core) baselineFrame() *panel.Frame {
	f := c.goodFrame
	if c.baselines.Active == "" || f == nil {
		f = panel.NewFrame(c.panel.Width(), c.panel.Height())
	}
	if c.baselines.Active != "" && c.baselines.Error != "" {
		f = render.ErrorMarker(f)
	}
	return f
}

// refreshSlotLocked writes the baseline slot's frame if the slot is
// showing and the frame differs from the newest one sent to the panel.
// Caller holds c.mu.
func (c *core) refreshSlotLocked() {
	if c.current != nil || c.closed {
		return
	}
	f := c.baselineFrame()
	if last := c.writer.latest(); last != nil && bytes.Equal(last.Bits, f.Bits) {
		return
	}
	if err := c.writePanelLocked(f, refreshAuto); err != nil {
		logf("show baseline: %v", err)
	}
}

// latest is the newest frame handed to the panel: pending, else on panel.
func (w *panelWriter) latest() *panel.Frame {
	if w.pending != nil {
		return w.pending
	}
	return w.onPanel
}

// renderBaseline renders a baseline template, treating overflow as an
// error. Call without c.mu held.
func (c *core) renderBaseline(src string) (*renderOutput, error) {
	out, err := c.renderTemplate(src)
	if err != nil {
		return nil, err
	}
	if out.OverflowPx > 0 {
		w, h := c.panel.Width(), c.panel.Height()
		return nil, &overflowError{OverflowPx: out.OverflowPx, Width: w, Height: h, Preview: out.Preview}
	}
	return out, nil
}

// recordRenderLocked records the outcome of rendering the active
// baseline and updates the slot. It reports whether persisted state
// changed. Caller holds c.mu.
func (c *core) recordRenderLocked(f *panel.Frame, renderErr error) (changed bool, err error) {
	now := c.clock.Now()
	b := &c.baselines
	if renderErr != nil {
		msg := renderErr.Error()
		var ovf *overflowError
		if errors.As(renderErr, &ovf) {
			msg = fmt.Sprintf("content is %dpx too tall for the %dx%d panel; bound list lengths in the template",
				ovf.OverflowPx, ovf.Width, ovf.Height)
		}
		changed = b.Error != msg
		b.Error, b.ErrorAt = msg, &now
		logf("baseline %q: render failed, keeping the last good frame: %v", b.Active, renderErr)
		return changed, nil
	}
	b.RenderedAt = &now
	if c.goodFrame != nil && bytes.Equal(c.goodFrame.Bits, f.Bits) && b.Error == "" {
		return false, nil
	}
	id, err := c.store.putFrame(f)
	if err != nil {
		return false, fmt.Errorf("store frame: %w", err)
	}
	c.goodFrame, b.Frame = f, id
	b.Error, b.ErrorAt = "", nil
	return true, nil
}

// setActiveLocked makes name the active baseline with f as its freshly
// rendered frame, persists, and refreshes the slot if it is showing.
// Caller holds c.mu.
func (c *core) setActiveLocked(name string, f *panel.Frame) error {
	prev, prevFrame := c.baselines, c.goodFrame
	c.baselines.Active = name
	c.baselines.Error, c.baselines.ErrorAt = "", nil
	c.goodFrame = nil
	c.baselineGen++
	if _, err := c.recordRenderLocked(f, nil); err != nil {
		c.baselines, c.goodFrame = prev, prevFrame
		return err
	}
	if err := c.persistLocked(); err != nil {
		c.baselines, c.goodFrame = prev, prevFrame
		return fmt.Errorf("persist baselines: %w", err)
	}
	c.refreshSlotLocked()
	return nil
}

// --- operations ---

// previewInput is the render_preview argument set.
type previewInput struct {
	Template string `json:"template"`
}

// previewResult is render_preview's result. PNG is the content at its
// natural height (taller than the panel when it overflows).
type previewResult struct {
	OverflowPx int      `json:"overflow_px"`
	Warnings   []string `json:"warnings"`
	PNG        []byte   `json:"-"`
}

// renderPreview renders a template with live data without showing or
// storing anything.
func (c *core) renderPreview(in previewInput) (*previewResult, error) {
	if strings.TrimSpace(in.Template) == "" {
		return nil, &argError{"template is required"}
	}
	out, err := c.renderTemplate(in.Template)
	if err != nil {
		return nil, err
	}
	warnings := out.Warnings
	if warnings == nil {
		warnings = []string{}
	}
	return &previewResult{OverflowPx: out.OverflowPx, Warnings: warnings, PNG: out.Preview}, nil
}

// saveBaselineInput is the save_baseline argument set.
type saveBaselineInput struct {
	Name     string `json:"name"`
	Template string `json:"template"`
}

// baselineSummary is a list_baselines row and the save_baseline result.
type baselineSummary struct {
	Name     string    `json:"name"`
	Active   bool      `json:"active"`
	SavedAt  time.Time `json:"saved_at"`
	Template string    `json:"template"`
}

// baselineSaved is the save_baseline result.
type baselineSaved struct {
	Baseline baselineSummary
	Warnings []string
	PNG      []byte
}

// saveBaseline validates and stores a baseline. Template errors and
// overflow reject it. Saving the active baseline updates the slot.
func (c *core) saveBaseline(in saveBaselineInput) (*baselineSaved, error) {
	if err := checkBaselineName(in.Name); err != nil {
		return nil, err
	}
	if strings.TrimSpace(in.Template) == "" {
		return nil, &argError{"template is required"}
	}
	out, err := c.renderBaseline(in.Template)
	if err != nil {
		return nil, err
	}
	pngData, err := render.EncodePNG(out.Frame)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.baselines
	prev.Baselines = cloneDefs(c.baselines.Baselines)
	def := baselineDef{Template: in.Template, SavedAt: c.clock.Now()}
	c.baselines.Baselines[in.Name] = def
	if c.baselines.Active == in.Name {
		err = c.setActiveLocked(in.Name, out.Frame)
	} else {
		err = c.persistLocked()
	}
	if err != nil {
		c.baselines = prev
		return nil, err
	}
	return &baselineSaved{
		Baseline: baselineSummary{Name: in.Name, Active: c.baselines.Active == in.Name, SavedAt: def.SavedAt, Template: def.Template},
		Warnings: nonNil(out.Warnings),
		PNG:      pngData,
	}, nil
}

// baselineNameInput names a baseline (activate_baseline, delete_baseline).
type baselineNameInput struct {
	Name string `json:"name"`
}

// activateBaseline renders a saved baseline and shows it, replacing any
// push. A baseline that fails to render is not activated.
func (c *core) activateBaseline(in baselineNameInput) (*shown, error) {
	c.mu.Lock()
	def, ok := c.baselines.Baselines[in.Name]
	c.mu.Unlock()
	if !ok {
		return nil, c.noBaseline(in.Name)
	}
	out, err := c.renderBaseline(def.Template)
	if err != nil {
		return nil, err
	}
	pngData, err := render.EncodePNG(out.Frame)
	if err != nil {
		return nil, err
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.baselines.Baselines[in.Name]; !ok {
		return nil, c.noBaseline(in.Name)
	}
	prevCurrent := c.current
	c.current = nil
	if err := c.setActiveLocked(in.Name, out.Frame); err != nil {
		c.current = prevCurrent
		return nil, err
	}
	c.armExpiryLocked() // cancels a replaced push's TTL
	c.holdLocked()      // overrides the schedule until its next boundary
	return &shown{Status: c.statusLocked(), PNG: pngData}, nil
}

func (c *core) noBaseline(name string) error {
	return &notFoundError{fmt.Sprintf("no baseline %q; call list_baselines for saved names", name)}
}

// baselineList is the list_baselines result.
type baselineList struct {
	Active    string            `json:"active"`
	Baselines []baselineSummary `json:"baselines"`
}

func (c *core) listBaselines() baselineList {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := baselineList{Active: c.baselines.Active, Baselines: []baselineSummary{}}
	for name, d := range c.baselines.Baselines {
		out.Baselines = append(out.Baselines, baselineSummary{
			Name: name, Active: name == c.baselines.Active, SavedAt: d.SavedAt, Template: d.Template,
		})
	}
	sort.Slice(out.Baselines, func(i, j int) bool { return out.Baselines[i].Name < out.Baselines[j].Name })
	return out
}

// deleteBaseline removes a saved baseline. Deleting the active baseline
// leaves no baseline active: the baseline slot goes blank (and the panel
// with it, if the slot is showing). A push on screen is unaffected.
func (c *core) deleteBaseline(in baselineNameInput) (baselineList, error) {
	c.mu.Lock()
	if _, ok := c.baselines.Baselines[in.Name]; !ok {
		c.mu.Unlock()
		return baselineList{}, c.noBaseline(in.Name)
	}
	if c.scheduleUsesLocked(in.Name) {
		c.mu.Unlock()
		return baselineList{}, &argError{fmt.Sprintf("baseline %q is in the schedule; change the schedule (set_schedule) first", in.Name)}
	}
	prev, prevFrame := c.baselines, c.goodFrame
	prev.Baselines = cloneDefs(c.baselines.Baselines)
	delete(c.baselines.Baselines, in.Name)
	if c.baselines.Active == in.Name {
		c.baselines = baselineRecord{Baselines: c.baselines.Baselines}
		c.goodFrame = nil
		c.baselineGen++
	}
	if err := c.persistLocked(); err != nil {
		c.baselines, c.goodFrame = prev, prevFrame
		c.mu.Unlock()
		return baselineList{}, fmt.Errorf("persist baselines: %w", err)
	}
	c.refreshSlotLocked()
	c.mu.Unlock()
	return c.listBaselines(), nil
}

// --- re-render tick ---

// startTicks starts the re-render loop.
func (c *core) startTicks() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.armTickLocked()
}

// armTickLocked schedules the next re-render of the active baseline.
// Caller holds c.mu.
func (c *core) armTickLocked() {
	if c.closed {
		return
	}
	c.tick = c.clock.AfterFunc(c.renderInterval, c.onTick)
}

func (c *core) onTick() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.armTickLocked()
	if c.scheduledSwitchLocked() != "" {
		// A scheduled switch failed earlier; retry it instead.
		c.mu.Unlock()
		c.applySchedule()
		return
	}
	name, gen := c.baselines.Active, c.baselineGen
	src := c.baselines.Baselines[name].Template
	c.mu.Unlock()
	if name == "" {
		return
	}
	c.rerender(gen, src)
}

// rerender renders the active baseline (identified by gen) and records
// the outcome, unless the active baseline changed meanwhile.
func (c *core) rerender(gen int, src string) {
	out, renderErr := c.renderBaseline(src)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || gen != c.baselineGen {
		return
	}
	var f *panel.Frame
	if out != nil {
		f = out.Frame
	}
	changed, err := c.recordRenderLocked(f, renderErr)
	if err != nil {
		logf("baseline %q: %v", c.baselines.Active, err)
		return
	}
	if changed {
		if err := c.persistLocked(); err != nil {
			logf("persist baselines: %v", err)
		}
	}
	c.refreshSlotLocked()
}

func cloneDefs(m map[string]baselineDef) map[string]baselineDef {
	out := make(map[string]baselineDef, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
