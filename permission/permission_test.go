package permission

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)

func menu(t *testing.T) *Menu {
	t.Helper()
	m, err := LoadMenu("testdata/menu.json")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func good() *Permission {
	return &Permission{
		Track: TrackScalp, Regime: "range", Allowed: []string{"dip_fade"}, Bias: BiasBoth,
		SizeMult: 0.5, CreatedAt: t0, ValidUntil: t0.Add(time.Hour), Why: "quiet Asia range", Source: SourceLLM,
	}
}

func TestValidate(t *testing.T) {
	m := menu(t)
	cases := []struct {
		name string
		edit func(p *Permission)
		now  time.Time
		want error
	}{
		{"ok", func(p *Permission) {}, t0.Add(time.Minute), nil},
		{"empty allowed is a valid NO TRADE", func(p *Permission) { p.Allowed = nil }, t0, nil},
		{"expired", func(p *Permission) {}, t0.Add(time.Hour), ErrExpired},
		{"playbook not on the menu", func(p *Permission) { p.Allowed = []string{"martingale"} }, t0, ErrNotAllowed},
		{"playbook of another regime", func(p *Permission) { p.Allowed = []string{"rip_fade"}; p.Regime = "trend_up" }, t0, ErrNotAllowed},
		{"playbook of another track", func(p *Permission) { p.Allowed = []string{"range_fade"} }, t0, ErrNotAllowed},
		{"unclear allows nothing", func(p *Permission) { p.Regime = RegimeUnclear }, t0, ErrNotAllowed},
		{"duplicate playbook", func(p *Permission) { p.Allowed = []string{"dip_fade", "dip_fade"} }, t0, ErrInvalid},
		{"unknown regime", func(p *Permission) { p.Regime = "fomc_panic" }, t0, ErrInvalid},
		{"unknown track", func(p *Permission) { p.Track = "h4" }, t0, ErrInvalid},
		{"bad bias", func(p *Permission) { p.Bias = "up" }, t0, ErrInvalid},
		{"size above 1", func(p *Permission) { p.SizeMult = 1.5 }, t0, ErrInvalid},
		{"size below 0", func(p *Permission) { p.SizeMult = -0.1 }, t0, ErrInvalid},
		{"size NaN", func(p *Permission) { p.SizeMult = math.NaN() }, t0, ErrInvalid},
		{"bad source", func(p *Permission) { p.Source = "agent" }, t0, ErrInvalid},
		{"no created_at", func(p *Permission) { p.CreatedAt = time.Time{} }, t0, ErrInvalid},
		{"valid_until before created_at", func(p *Permission) { p.ValidUntil = t0.Add(-time.Minute) }, t0, ErrInvalid},
		{"longer than max_validity", func(p *Permission) { p.ValidUntil = t0.Add(3 * time.Hour) }, t0, ErrInvalid},
		{"created in the future", func(p *Permission) { p.CreatedAt = t0.Add(10 * time.Minute); p.ValidUntil = t0.Add(time.Hour) }, t0, ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := good()
			c.edit(p)
			err := Validate(p, m, c.now)
			if c.want == nil && err != nil {
				t.Fatalf("want ok, got %v", err)
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("want %v, got %v", c.want, err)
			}
		})
	}
	if err := Validate(nil, m, t0); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("nil permission: %v", err)
	}
}

func TestAllows(t *testing.T) {
	cases := []struct {
		name     string
		edit     func(p *Permission)
		playbook string
		side     string
		now      time.Time
		want     error
	}{
		{"ok long", func(p *Permission) {}, "dip_fade", SideLong, t0, nil},
		{"ok short", func(p *Permission) {}, "dip_fade", SideShort, t0, nil},
		{"expired", func(p *Permission) {}, "dip_fade", SideLong, t0.Add(time.Hour), ErrExpired},
		{"expired a second later", func(p *Permission) {}, "dip_fade", SideLong, t0.Add(time.Hour + time.Second), ErrExpired},
		{"empty allowed = no trade", func(p *Permission) { p.Allowed = nil }, "dip_fade", SideLong, t0, ErrNoTrade},
		{"size 0 = no trade", func(p *Permission) { p.SizeMult = 0 }, "dip_fade", SideLong, t0, ErrNoTrade},
		{"size out of range", func(p *Permission) { p.SizeMult = 2 }, "dip_fade", SideLong, t0, ErrInvalid},
		{"playbook not allowed", func(p *Permission) {}, "rip_fade", SideLong, t0, ErrNotAllowed},
		{"bias long refuses short", func(p *Permission) { p.Bias = BiasLong }, "dip_fade", SideShort, t0, ErrBias},
		{"bias short refuses long", func(p *Permission) { p.Bias = BiasShort }, "dip_fade", SideLong, t0, ErrBias},
		{"bias long allows long", func(p *Permission) { p.Bias = BiasLong }, "dip_fade", SideLong, t0, nil},
		{"bad side", func(p *Permission) {}, "dip_fade", "buy", t0, ErrInvalid},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := good()
			c.edit(p)
			err := Allows(p, c.playbook, c.side, c.now)
			if c.want == nil && err != nil {
				t.Fatalf("want ok, got %v", err)
			}
			if c.want != nil && !errors.Is(err, c.want) {
				t.Fatalf("want %v, got %v", c.want, err)
			}
		})
	}
	if err := Allows(nil, "dip_fade", SideLong, t0); !errors.Is(err, ErrNoPermission) {
		t.Fatalf("nil permission: %v", err)
	}
}

func TestMenuCheck(t *testing.T) {
	bad := map[string]string{
		"no unclear":      `{"regimes":["a","b"],"tracks":{"m15":{"a":["x"]}}}`,
		"too many":        `{"regimes":["a","b","c","d","e","unclear"],"tracks":{"m15":{}}}`,
		"unknown regime":  `{"regimes":["a","unclear"],"tracks":{"m15":{"zzz":["x"]}}}`,
		"bad playbook":    `{"regimes":["a","unclear"],"tracks":{"m15":{"a":["Bad Name"]}}}`,
		"no tracks":       `{"regimes":["a","unclear"],"tracks":{}}`,
		"unknown field":   `{"regimes":["a","unclear"],"tracks":{"m15":{}},"limits":{}}`,
		"bad validity":    `{"regimes":["a","unclear"],"tracks":{"m15":{}},"max_validity":"soon"}`,
		"repeated regime": `{"regimes":["a","a","unclear"],"tracks":{"m15":{}}}`,
	}
	for name, js := range bad {
		if _, err := ParseMenu([]byte(js)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	m := menu(t)
	got := m.Playbooks(TrackScalp, "range")
	got[0] = "changed"
	if m.Playbooks(TrackScalp, "range")[0] != "dip_fade" {
		t.Fatal("Playbooks must return a copy")
	}
}

func ExampleAllows() {
	m, _ := LoadMenu("testdata/menu.json")
	now := time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)
	p := &Permission{
		Track: TrackScalp, Regime: "range", Allowed: []string{"dip_fade"}, Bias: BiasLong,
		SizeMult: 0.5, CreatedAt: now, ValidUntil: now.Add(time.Hour), Source: SourceManual,
	}
	fmt.Println(Validate(p, m, now))
	fmt.Println(Allows(p, "dip_fade", SideLong, now.Add(10*time.Minute)))
	fmt.Println(Allows(p, "dip_fade", SideShort, now.Add(10*time.Minute)))
	fmt.Println(Allows(p, "dip_fade", SideLong, now.Add(2*time.Hour)))
	// Output:
	// <nil>
	// <nil>
	// permission: side against bias: short while bias is long
	// permission: expired: at 2026-12-28T14:00:00Z
}
