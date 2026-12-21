package daemon

import (
	"fmt"
	"strconv"
	"time"

	"github.com/justmiles/epd/lib/render"
)

// historySize is how many rendered screens history keeps.
const historySize = 20

// Content kinds recorded in history.
const (
	contentMarkdown = "markdown"
	contentImage    = "image"
)

// historyEntry is one rendered screen. Frame is the stored frame id; reshow
// displays it unchanged. Template is the original source, kept for
// reference only.
type historyEntry struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Source   string    `json:"source,omitempty"`
	Title    string    `json:"title,omitempty"`
	Time     time.Time `json:"time"`
	Template string    `json:"template,omitempty"`
	Frame    string    `json:"frame"`
}

// historyRecord is history.json. Entries are oldest first.
type historyRecord struct {
	NextID  int            `json:"next_id"`
	Entries []historyEntry `json:"entries"`
}

// historySummary is a list_history row.
type historySummary struct {
	ID     string    `json:"id"`
	Kind   string    `json:"kind"`
	Source string    `json:"source,omitempty"`
	Title  string    `json:"title,omitempty"`
	Time   time.Time `json:"time"`
}

// historyList is the list_history result, newest first.
type historyList struct {
	Entries []historySummary `json:"entries"`
}

// rendered describes freshly rendered content to push: the screen manager
// records it in history and shows it. show_markdown and show_image build one.
type rendered struct {
	kind     string // contentMarkdown, ...
	title    string
	source   string
	template string
}

// pushLocked records a freshly rendered screen in history and shows it as
// a push. Caller holds c.mu.
func (c *core) pushLocked(r rendered, s *screen, ttl time.Duration) error {
	s.kind = kindPush
	s.title, s.source = r.title, r.source
	id, err := c.store.putFrame(s.frame)
	if err != nil {
		return fmt.Errorf("store frame: %w", err)
	}
	prev := c.history
	c.history.NextID++
	e := historyEntry{
		ID: strconv.Itoa(c.history.NextID), Kind: r.kind, Source: r.source, Title: r.title,
		Time: s.pushedAt, Template: r.template, Frame: id,
	}
	c.history.Entries = append(c.history.Entries, e)
	if n := len(c.history.Entries); n > historySize {
		c.history.Entries = append([]historyEntry(nil), c.history.Entries[n-historySize:]...)
	}
	s.historyID = e.ID
	if err := c.showLocked(s, ttl); err != nil {
		c.history = prev
		return err
	}
	return nil
}

func (c *core) listHistory() historyList {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := historyList{Entries: []historySummary{}}
	for i := len(c.history.Entries) - 1; i >= 0; i-- {
		e := c.history.Entries[i]
		out.Entries = append(out.Entries, historySummary{ID: e.ID, Kind: e.Kind, Source: e.Source, Title: e.Title, Time: e.Time})
	}
	return out
}

// reshowInput is the reshow argument set.
type reshowInput struct {
	ID  string `json:"id"`
	TTL any    `json:"ttl"`
}

// notFoundError is a reference to something that does not exist.
type notFoundError struct{ msg string }

func (e *notFoundError) Error() string { return e.msg }

// reshow redisplays a history entry's stored frame unchanged.
func (c *core) reshow(in reshowInput) (*shown, error) {
	ttl, err := c.resolveTTL(in.TTL)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var entry *historyEntry
	for i := range c.history.Entries {
		if c.history.Entries[i].ID == in.ID {
			entry = &c.history.Entries[i]
		}
	}
	if entry == nil {
		return nil, &notFoundError{fmt.Sprintf("no history entry %q; call list_history for valid ids", in.ID)}
	}
	f, err := c.store.frame(entry.Frame)
	if err != nil {
		return nil, err
	}
	pngData, err := render.EncodePNG(f)
	if err != nil {
		return nil, err
	}
	if err := c.showLocked(&screen{
		kind: kindPush, title: entry.Title, source: entry.Source,
		pushedAt: c.clock.Now(), frame: f, historyID: entry.ID,
	}, ttl); err != nil {
		return nil, err
	}
	return &shown{Status: c.statusLocked(), PNG: pngData}, nil
}
