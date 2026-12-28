// Package permission is the contract between the slow loop (the LLM, every
// M15/H1 or before news) and the fast loop (plain code on ticks/S15/M1).
//
// The slow loop writes a Permission: which regime it sees, which playbooks
// from the approved Menu may open trades, in which direction, at what size
// and until when. The fast loop opens a trade only when Allows says yes.
// An expired or missing permission means no new entries, so a crashed slow
// loop stops the fast loop instead of leaving it trading on old views.
//
// The Menu (regime -> allowed playbooks, per track) is approved by a human
// and loaded from a file; the agent can read it but has no way to change it.
package permission

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Tracks.
const (
	TrackScalp = "scalp" // M1, a fixed evening session
	TrackM15   = "m15"   // M15/H1 playbooks
)

// Biases.
const (
	BiasLong  = "long"
	BiasShort = "short"
	BiasBoth  = "both"
)

// Sides of a trade the fast loop wants to open.
const (
	SideLong  = "long"
	SideShort = "short"
)

// Sources of a permission.
const (
	SourceLLM    = "llm"
	SourceManual = "manual"
	SourceTest   = "test"
)

// RegimeUnclear is the regime every menu must have: the "unclear /
// transition" state, which means smaller size or no trade.
const RegimeUnclear = "unclear"

// DefaultMaxValidity is the longest a permission may stay valid when the
// menu does not set max_validity.
const DefaultMaxValidity = 4 * time.Hour

// Permission is what the slow loop allows the fast loop to do.
type Permission struct {
	Track      string    `json:"track"`       // "scalp" | "m15"
	Regime     string    `json:"regime"`      // a label from the menu's regime list
	Allowed    []string  `json:"allowed"`     // playbook names from the menu; empty = NO TRADE
	Bias       string    `json:"bias"`        // "long" | "short" | "both"
	SizeMult   float64   `json:"size_mult"`   // 0..1, scales the risk engine's size
	ValidUntil time.Time `json:"valid_until"` // after this the fast loop stops opening trades
	Why        string    `json:"why"`         // short reason or a story-card reference
	CreatedAt  time.Time `json:"created_at"`
	Source     string    `json:"source"` // "llm" | "manual" | "test"
}

// Errors from Validate and Allows. Test them with errors.Is.
var (
	ErrNoPermission = errors.New("permission: none")
	ErrExpired      = errors.New("permission: expired")
	ErrNoTrade      = errors.New("permission: no trade")
	ErrNotAllowed   = errors.New("permission: playbook not allowed")
	ErrBias         = errors.New("permission: side against bias")
	ErrInvalid      = errors.New("permission: invalid")
)

// Validate checks a permission against the approved menu at time now. The
// fast loop only takes permissions that pass.
func Validate(p *Permission, m *Menu, now time.Time) error {
	if p == nil {
		return ErrNoPermission
	}
	if m == nil {
		return fmt.Errorf("%w: no menu", ErrInvalid)
	}
	table, ok := m.Tracks[p.Track]
	if !ok {
		return fmt.Errorf("%w: track %q is not on the menu", ErrInvalid, p.Track)
	}
	if !slices.Contains(m.Regimes, p.Regime) {
		return fmt.Errorf("%w: regime %q is not one of %s", ErrInvalid, p.Regime, strings.Join(m.Regimes, ", "))
	}
	menu := table[p.Regime]
	seen := map[string]bool{}
	for _, a := range p.Allowed {
		if seen[a] {
			return fmt.Errorf("%w: playbook %q listed twice", ErrInvalid, a)
		}
		seen[a] = true
		if !slices.Contains(menu, a) {
			return fmt.Errorf("%w: playbook %q is not on the menu for %s/%s", ErrNotAllowed, a, p.Track, p.Regime)
		}
	}
	if err := checkBias(p.Bias); err != nil {
		return err
	}
	if err := checkSize(p.SizeMult); err != nil {
		return err
	}
	switch p.Source {
	case SourceLLM, SourceManual, SourceTest:
	default:
		return fmt.Errorf("%w: source %q", ErrInvalid, p.Source)
	}
	if p.CreatedAt.IsZero() || p.ValidUntil.IsZero() {
		return fmt.Errorf("%w: created_at and valid_until are required", ErrInvalid)
	}
	if !p.ValidUntil.After(p.CreatedAt) {
		return fmt.Errorf("%w: valid_until is not after created_at", ErrInvalid)
	}
	if p.CreatedAt.After(now.Add(time.Minute)) {
		return fmt.Errorf("%w: created_at is in the future", ErrInvalid)
	}
	if lim := m.maxValidity(); p.ValidUntil.Sub(p.CreatedAt) > lim {
		return fmt.Errorf("%w: valid for %s, the menu allows at most %s", ErrInvalid, p.ValidUntil.Sub(p.CreatedAt), lim)
	}
	if !now.Before(p.ValidUntil) {
		return fmt.Errorf("%w: at %s", ErrExpired, p.ValidUntil.UTC().Format(time.RFC3339))
	}
	return nil
}

// Allows reports whether the fast loop may open a trade with playbook on
// side at time now: nil means yes, otherwise the reason (ErrNoPermission,
// ErrExpired, ErrNoTrade, ErrNotAllowed, ErrBias, ErrInvalid). It takes a
// permission that already passed Validate; it re-checks only what changes
// with time and the per-trade inputs.
func Allows(p *Permission, playbook, side string, now time.Time) error {
	if p == nil {
		return ErrNoPermission
	}
	if !now.Before(p.ValidUntil) {
		return fmt.Errorf("%w: at %s", ErrExpired, p.ValidUntil.UTC().Format(time.RFC3339))
	}
	if err := checkSize(p.SizeMult); err != nil {
		return err
	}
	if len(p.Allowed) == 0 || p.SizeMult == 0 {
		return ErrNoTrade
	}
	if !slices.Contains(p.Allowed, playbook) {
		return fmt.Errorf("%w: %q", ErrNotAllowed, playbook)
	}
	if side != SideLong && side != SideShort {
		return fmt.Errorf("%w: side %q", ErrInvalid, side)
	}
	if err := checkBias(p.Bias); err != nil {
		return err
	}
	if p.Bias != BiasBoth && p.Bias != side {
		return fmt.Errorf("%w: %s while bias is %s", ErrBias, side, p.Bias)
	}
	return nil
}

func checkBias(b string) error {
	switch b {
	case BiasLong, BiasShort, BiasBoth:
		return nil
	}
	return fmt.Errorf("%w: bias %q", ErrInvalid, b)
}

func checkSize(s float64) error {
	if !(s >= 0 && s <= 1) { // also catches NaN
		return fmt.Errorf("%w: size_mult %v is outside 0..1", ErrInvalid, s)
	}
	return nil
}

// Menu is the approved regime -> playbooks table, per track. A human
// approves it; the agent only reads it.
type Menu struct {
	// Regimes are the labels the slow loop may use (2-5, "unclear"
	// included).
	Regimes []string `json:"regimes"`
	// Tracks maps track -> regime -> playbook names. A regime missing
	// from a track, or with an empty list, allows no trade there.
	Tracks map[string]map[string][]string `json:"tracks"`
	// MaxValidity caps ValidUntil - CreatedAt, e.g. "2h" (default 4h).
	MaxValidity string `json:"max_validity,omitempty"`
}

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

// Check validates the menu itself.
func (m *Menu) Check() error {
	if len(m.Regimes) < 2 || len(m.Regimes) > 5 {
		return fmt.Errorf("%w: menu needs 2-5 regimes, has %d", ErrInvalid, len(m.Regimes))
	}
	if !slices.Contains(m.Regimes, RegimeUnclear) {
		return fmt.Errorf("%w: menu regimes must include %q", ErrInvalid, RegimeUnclear)
	}
	seen := map[string]bool{}
	for _, r := range m.Regimes {
		if !nameRE.MatchString(r) || seen[r] {
			return fmt.Errorf("%w: bad or repeated regime %q", ErrInvalid, r)
		}
		seen[r] = true
	}
	if len(m.Tracks) == 0 {
		return fmt.Errorf("%w: menu has no tracks", ErrInvalid)
	}
	for track, table := range m.Tracks {
		if !nameRE.MatchString(track) {
			return fmt.Errorf("%w: bad track %q", ErrInvalid, track)
		}
		for regime, books := range table {
			if !seen[regime] {
				return fmt.Errorf("%w: track %s names unknown regime %q", ErrInvalid, track, regime)
			}
			for _, b := range books {
				if !nameRE.MatchString(b) {
					return fmt.Errorf("%w: bad playbook name %q", ErrInvalid, b)
				}
			}
		}
	}
	if m.MaxValidity != "" {
		d, err := time.ParseDuration(m.MaxValidity)
		if err != nil || d <= 0 {
			return fmt.Errorf("%w: max_validity %q", ErrInvalid, m.MaxValidity)
		}
	}
	return nil
}

func (m *Menu) maxValidity() time.Duration {
	if d, err := time.ParseDuration(m.MaxValidity); err == nil && d > 0 {
		return d
	}
	return DefaultMaxValidity
}

// Playbooks lists the playbooks of one track and regime (a copy).
func (m *Menu) Playbooks(track, regime string) []string {
	return slices.Clone(m.Tracks[track][regime])
}

// LoadMenu reads and checks a menu JSON file.
func LoadMenu(path string) (*Menu, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseMenu(b)
}

// ParseMenu parses and checks menu JSON. Unknown fields are refused so a
// typo cannot silently drop a rule.
func ParseMenu(b []byte) (*Menu, error) {
	var m Menu
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("permission: menu: %w", err)
	}
	if err := m.Check(); err != nil {
		return nil, err
	}
	return &m, nil
}
