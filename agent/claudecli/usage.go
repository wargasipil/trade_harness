package claudecli

import (
	"path/filepath"
	"time"
)

// UsageState is what <DataDir>/claude/usage.json says for the day of now.
type UsageState struct {
	// Day is the local calendar day the count is for.
	Day   string
	Calls int
	// CooldownUntil is set while calls back off after a rate limit;
	// LastLimit is that limit's text.
	CooldownUntil time.Time
	LastLimit     string
}

// ReadUsage reads the call counter the provider keeps in
// <dataDir>/claude/usage.json, as the provider itself would see it at now
// (a count from an earlier day reads as 0). It writes nothing; a missing
// or unreadable file reads as no calls. The UI server uses it.
func ReadUsage(dataDir string, now time.Time) UsageState {
	g := newGuard(filepath.Join(dataDir, "claude", "usage.json"), Config{Now: func() time.Time { return now }})
	u := g.load()
	return UsageState{Day: u.Day, Calls: u.Calls, CooldownUntil: u.CooldownUntil, LastLimit: u.LastLimit}
}
