package risk

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// NewsEvent is a scheduled event no entry may open around.
type NewsEvent struct {
	Time  time.Time `json:"time"` // RFC 3339, e.g. "2026-12-04T13:30:00Z"
	Title string    `json:"title"`
	// BeforeMin and AfterMin are the window around Time; 0 (or missing)
	// takes the config's news.before_min / news.after_min.
	BeforeMin int `json:"before_min,omitempty"`
	AfterMin  int `json:"after_min,omitempty"`
	// Instruments limits the event to these instruments; empty = all.
	Instruments []string `json:"instruments,omitempty"`
}

// NewsFile is the news file: {"events": [...]}. A feed will write it
// later; for now a human (or a script) does.
type NewsFile struct {
	Events []NewsEvent `json:"events"`
}

// newsPath is the configured news file.
func (c Config) newsPath() string {
	if c.Dir == "" {
		return ""
	}
	if filepath.IsAbs(c.News.File) {
		return c.News.File
	}
	return filepath.Join(c.Dir, c.News.File)
}

// LoadNews reads and checks a news file. A missing file is no events.
func LoadNews(path string) ([]NewsEvent, error) {
	if path == "" {
		return nil, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f NewsFile
	if err := strictDecode(b, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	for i, e := range f.Events {
		if e.Time.IsZero() {
			return nil, fmt.Errorf("%s: events[%d] has no time", filepath.Base(path), i)
		}
		if e.BeforeMin < 0 || e.AfterMin < 0 {
			return nil, fmt.Errorf("%s: events[%d] has a negative window", filepath.Base(path), i)
		}
	}
	return f.Events, nil
}

// blackout returns the event whose window holds now for the instrument
// (window ends included), or nil.
func (c Config) blackout(events []NewsEvent, instrument string, now time.Time) *NewsEvent {
	for i, e := range events {
		if len(e.Instruments) > 0 && !containsFold(e.Instruments, instrument) {
			continue
		}
		before, after := e.BeforeMin, e.AfterMin
		if before == 0 {
			before = c.News.BeforeMin
		}
		if after == 0 {
			after = c.News.AfterMin
		}
		from := e.Time.Add(-time.Duration(before) * time.Minute)
		to := e.Time.Add(time.Duration(after) * time.Minute)
		if !now.Before(from) && !now.After(to) {
			return &events[i]
		}
	}
	return nil
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}
