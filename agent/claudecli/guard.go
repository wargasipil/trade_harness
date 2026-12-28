package claudecli

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

// usageFile is <DataDir>/claude/usage.json.
type usageFile struct {
	Day           string    `json:"day"` // local calendar day, 2006-01-02
	Calls         int       `json:"calls"`
	CooldownUntil time.Time `json:"cooldown_until,omitzero"`
	Backoff       int64     `json:"backoff_ns,omitempty"` // the last cooldown length
	LastLimit     string    `json:"last_limit,omitempty"` // the text of the last limit error
}

// guard counts calls per day and holds the backoff after a rate limit. It
// re-reads the file on every call, so two processes on one data dir share
// the count (best effort: the last writer wins on a race).
type guard struct {
	mu   sync.Mutex
	path string
	cfg  Config
}

func newGuard(path string, cfg Config) *guard { return &guard{path: path, cfg: cfg} }

func (g *guard) load() usageFile {
	var u usageFile
	if b, err := os.ReadFile(g.path); err == nil {
		_ = json.Unmarshal(b, &u)
	}
	day := g.cfg.Now().Local().Format("2006-01-02")
	if u.Day != day {
		u.Day, u.Calls = day, 0
	}
	return u
}

func (g *guard) save(u usageFile) {
	b, _ := json.MarshalIndent(u, "", "  ")
	tmp := g.path + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, g.path)
	}
}

// before refuses a call during a cooldown or past the daily cap.
func (g *guard) before() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	u := g.load()
	now := g.cfg.Now()
	if now.Before(u.CooldownUntil) {
		return fmt.Errorf("%w: backing off until %s (last: %s)", ErrRateLimited, u.CooldownUntil.Local().Format(time.RFC3339), u.LastLimit)
	}
	if g.cfg.MaxCallsPerDay > 0 && u.Calls >= g.cfg.MaxCallsPerDay {
		return fmt.Errorf("%w: %d calls on %s", ErrDailyCap, u.Calls, u.Day)
	}
	return nil
}

func (g *guard) count() {
	g.mu.Lock()
	defer g.mu.Unlock()
	u := g.load()
	u.Calls++
	g.save(u)
}

func (g *guard) today() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.load().Calls
}

// limited starts or doubles the cooldown and returns the typed error.
func (g *guard) limited(text string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	u := g.load()
	d := g.cfg.Backoff
	if u.Backoff > 0 {
		d = 2 * time.Duration(u.Backoff)
	}
	if d > g.cfg.MaxBackoff {
		d = g.cfg.MaxBackoff
	}
	u.Backoff = int64(d)
	u.CooldownUntil = g.cfg.Now().Add(d)
	u.LastLimit = snippet(text)
	g.save(u)
	return fmt.Errorf("%w: %s (backing off %s)", ErrRateLimited, u.LastLimit, d)
}

// success clears the backoff.
func (g *guard) success() {
	g.mu.Lock()
	defer g.mu.Unlock()
	u := g.load()
	if u.Backoff == 0 && u.CooldownUntil.IsZero() {
		return
	}
	u.Backoff, u.CooldownUntil, u.LastLimit = 0, time.Time{}, ""
	g.save(u)
}
