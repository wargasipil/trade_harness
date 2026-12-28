package risk

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/wargasipil/trade_harness/broker"
)

// moveTo moves the clock and gives both tracks a fresh permission there.
func (e *env) moveTo(now time.Time) {
	e.at(now)
	e.src.Set(perm("scalp", []string{"dip_fade", "rip_fade"}, "both", 1, now))
	e.src.Set(perm("m15", []string{"range_fade"}, "both", 1, now))
}

func (e *env) addPos(tag string) {
	e.b.mu.Lock()
	defer e.b.mu.Unlock()
	e.b.next++
	e.b.pos = append(e.b.pos, broker.Position{ID: e.b.next, Instrument: "XAUUSD", Side: broker.Buy, Lots: 0.01, Entry: 2000, SL: 1990, OpenTime: e.now, Tag: tag})
}

func writeNews(t *testing.T, dir string, f NewsFile) {
	t.Helper()
	b, _ := json.Marshal(f)
	if err := os.WriteFile(filepath.Join(dir, FileNews), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestRules: every rule at its limit and just past it.
func TestRules(t *testing.T) {
	day := func(h, m, s int) time.Time { return time.Date(2026, 12, 2, h, m, s, 0, wib) }
	cases := []struct {
		name  string
		mod   func(*Config)
		setup func(*env)
		p     func() Proposal
		want  string // "" = allowed
	}{
		{"valid scalp", nil, nil, scalp, ""},
		{"valid m15", nil, nil, m15, ""},

		{"sl set", nil, nil, scalp, ""},
		{"sl missing", nil, nil, func() Proposal { p := scalp(); p.SL = 0; return p }, CodeSLRequired},
		{"sl negative", nil, nil, func() Proposal { p := scalp(); p.SL = -1; return p }, CodeSLRequired},
		{"buy sl just below bid", nil, nil, func() Proposal { p := scalp(); p.SL = 1999.99; return p }, ""},
		{"buy sl at bid", nil, nil, func() Proposal { p := scalp(); p.SL = 2000; return p }, CodeSLSide},
		{"sell sl at ask", nil, nil, func() Proposal { p := scalp(); p.Side, p.SL = broker.Sell, 2000.20; return p }, CodeSLSide},

		{"size at min lot (stop 5.00)", nil, nil, scalp, ""},
		{"size just under min lot (stop 5.01)", nil, nil, func() Proposal { p := scalp(); p.SL = 1995.19; return p }, CodeSizeTooSmall},
		{"lots asked = risk size", nil, nil, func() Proposal { p := scalp(); p.Lots = 0.01; return p }, ""},
		{"lots asked just over risk size", nil, nil, func() Proposal { p := scalp(); p.Lots = 0.02; return p }, CodeSizeOver},
		{"max lot: asked = max_lot", func(c *Config) { c.RiskPercent, c.MaxLot = 5, 0.05 }, nil,
			func() Proposal { p := m15(); p.Lots = 0.05; return p }, ""},
		{"max lot: asked just over max_lot", func(c *Config) { c.RiskPercent, c.MaxLot = 5, 0.05 }, nil,
			func() Proposal { p := m15(); p.Lots = 0.06; return p }, CodeSizeOver},

		{"max_open_total: 1 open of 2", nil, func(e *env) { e.addPos("") }, m15, ""},
		{"max_open_total: 2 open of 2", nil, func(e *env) { e.addPos(""); e.addPos("") }, m15, CodeMaxOpenTotal},
		{"max_open_total: order on its way counts", nil, func(e *env) {
			e.addPos("")
			e.b.ords = append(e.b.ords, broker.Order{ID: 99, Kind: broker.OrderOpen, Tag: "m15/range_fade"})
		}, scalp, CodeMaxOpenTotal},
		{"max_open track: other track open", nil, func(e *env) { e.addPos("m15/range_fade") }, scalp, ""},
		{"max_open track: 1 of 1 open", nil, func(e *env) { e.addPos("scalp/dip_fade") }, scalp, CodeMaxOpenTrack},

		{"daily loss just under", func(c *Config) { c.RiskPercent = 1 }, func(e *env) { e.g.Observe(context.Background()); e.equity(970.01) }, m15, ""},
		{"daily loss at the limit", func(c *Config) { c.RiskPercent = 1 }, func(e *env) { e.g.Observe(context.Background()); e.equity(970) }, m15, CodeDailyLoss},

		{"news: just before the window", nil, func(e *env) {
			writeNews(e.t, e.cfg.Dir, NewsFile{Events: []NewsEvent{{Time: t0.Add(15*time.Minute + time.Second), Title: "NFP"}}})
		}, m15, ""},
		{"news: at the window start", nil, func(e *env) {
			writeNews(e.t, e.cfg.Dir, NewsFile{Events: []NewsEvent{{Time: t0.Add(15 * time.Minute), Title: "NFP"}}})
		}, m15, CodeNews},
		{"news: at the window end", nil, func(e *env) {
			writeNews(e.t, e.cfg.Dir, NewsFile{Events: []NewsEvent{{Time: t0.Add(-15 * time.Minute), Title: "CPI"}}})
		}, m15, CodeNews},
		{"news: just after the window", nil, func(e *env) {
			writeNews(e.t, e.cfg.Dir, NewsFile{Events: []NewsEvent{{Time: t0.Add(-15*time.Minute - time.Second), Title: "CPI"}}})
		}, m15, ""},
		{"news: own window", nil, func(e *env) {
			writeNews(e.t, e.cfg.Dir, NewsFile{Events: []NewsEvent{{Time: t0.Add(50 * time.Minute), Title: "FOMC", BeforeMin: 60}}})
		}, m15, CodeNews},
		{"news: other instrument", nil, func(e *env) {
			writeNews(e.t, e.cfg.Dir, NewsFile{Events: []NewsEvent{{Time: t0, Title: "x", Instruments: []string{"EURUSD"}}}})
		}, m15, ""},
		{"news: broken file", nil, func(e *env) {
			os.WriteFile(filepath.Join(e.cfg.Dir, FileNews), []byte("{oops"), 0o644)
		}, m15, CodeNewsFile},

		{"session: at start 20:00", nil, func(e *env) { e.moveTo(day(20, 0, 0)) }, scalp, ""},
		{"session: 19:59:59", nil, func(e *env) { e.moveTo(day(19, 59, 59)) }, scalp, CodeSession},
		{"session: 23:59:59", nil, func(e *env) { e.moveTo(day(23, 59, 59)) }, scalp, ""},
		{"session: 24:00", nil, func(e *env) { e.moveTo(day(24, 0, 0)) }, scalp, CodeSession},
		{"session: m15 has none", nil, func(e *env) { e.moveTo(day(10, 0, 0)) }, m15, ""},

		{"spread at max 0.35", nil, func(e *env) { e.quote(2000, 2000.35) }, func() Proposal { p := scalp(); p.SL = 1995.35; return p }, ""},
		{"spread just over max", nil, func(e *env) { e.quote(2000, 2000.351) }, func() Proposal { p := scalp(); p.SL = 1995.35; return p }, CodeSpread},
		{"spread: m15 has no filter", nil, func(e *env) { e.quote(2000, 2002) }, func() Proposal { p := m15(); p.SL = 1997; return p }, ""},

		{"session stop: 2 losses", nil, func(e *env) {
			e.loss("scalp", day(20, 10, 0), -5)
			e.loss("scalp", day(20, 20, 0), -5)
		}, scalp, ""},
		{"session stop: 3 losses", nil, func(e *env) {
			for _, m := range []int{10, 20, 30} {
				e.loss("scalp", day(20, m, 0), -5)
			}
		}, scalp, CodeSessionStop},
		{"session stop: a win breaks the run", nil, func(e *env) {
			e.loss("scalp", day(20, 10, 0), -5)
			e.loss("scalp", day(20, 20, 0), -5)
			e.loss("scalp", day(20, 25, 0), 3)
			e.loss("scalp", day(20, 30, 0), -5)
		}, scalp, ""},
		{"session stop: losses of the last session", nil, func(e *env) {
			for _, m := range []int{10, 20, 30} {
				e.loss("scalp", day(20, m, 0).AddDate(0, 0, -1), -5)
			}
		}, scalp, ""},
		{"session stop: losses on m15 do not count", nil, func(e *env) {
			for _, m := range []int{10, 20, 30} {
				e.loss("m15", day(20, m, 0), -5)
			}
		}, scalp, ""},

		{"session trades: 9 of 10", nil, func(e *env) {
			for i := range 9 {
				e.loss("scalp", day(20, i+1, 0), 1)
			}
		}, scalp, ""},
		{"session trades: 10 of 10", nil, func(e *env) {
			for i := range 10 {
				e.loss("scalp", day(20, i+1, 0), 1)
			}
		}, scalp, CodeSessionTrades},

		{"quote 60s old", nil, func(e *env) { e.now = t0.Add(60 * time.Second) }, m15, ""},
		{"quote 61s old", nil, func(e *env) { e.now = t0.Add(61 * time.Second) }, m15, CodeStaleQuote},
		{"no quote", nil, nil, func() Proposal { p := m15(); p.Instrument = "XAUUSDm"; return p }, CodeNoQuote},
		{"unknown instrument", nil, nil, func() Proposal { p := m15(); p.Instrument = "BTCUSD"; return p }, CodeInstrument},
		{"unknown track", nil, nil, func() Proposal { p := m15(); p.Track = "swing"; return p }, CodeTrack},
		{"bad side", nil, nil, func() Proposal { p := m15(); p.Side = "long"; return p }, CodeSide},
		{"account currency", nil, func(e *env) { e.b.acct.Currency = "EUR" }, m15, CodeCurrency},

		{"permission valid until just after now", nil, func(e *env) {
			p := perm("m15", []string{"range_fade"}, "both", 1, t0)
			p.ValidUntil = t0.Add(time.Nanosecond)
			e.src.Set(p)
		}, m15, ""},
		{"permission expired at now", nil, func(e *env) {
			p := perm("m15", []string{"range_fade"}, "both", 1, t0)
			p.ValidUntil = t0
			e.src.Set(p)
		}, m15, CodePermExpired},
		{"permission missing", nil, func(e *env) { e.src.Clear("m15") }, m15, CodePermMissing},
		{"permission no trade", nil, func(e *env) { e.src.Set(perm("m15", nil, "both", 1, t0)) }, m15, CodePermNoTrade},
		{"permission size 0", nil, func(e *env) { e.src.Set(perm("m15", []string{"range_fade"}, "both", 0, t0)) }, m15, CodePermNoTrade},
		{"size_mult 0.5 halves the size", nil, func(e *env) { e.src.Set(perm("m15", []string{"range_fade"}, "both", 0.5, t0)) },
			func() Proposal { p := m15(); p.SL = 1997.70; return p }, ""}, // stop 2.50: 0.02 lot at 1, 0.01 at 0.5
		{"size_mult 0.5: asking the full size", nil, func(e *env) { e.src.Set(perm("m15", []string{"range_fade"}, "both", 0.5, t0)) },
			func() Proposal { p := m15(); p.SL, p.Lots = 1997.70, 0.02; return p }, CodeSizeOver},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, c.mod)
			if c.setup != nil {
				c.setup(e)
			}
			got := e.open(c.p())
			if got != c.want {
				t.Fatalf("code %q, want %q", got, c.want)
			}
			ds, _ := ReadDecisions(e.cfg.Dir)
			last := ds[len(ds)-1]
			if last.Allowed != (c.want == "") || (c.want != "" && last.Rule != c.want) || (c.want == "" && last.Rule != "ok") {
				t.Fatalf("audit line %+v", last)
			}
			if c.want == "" && len(e.b.sent) != 1 || c.want != "" && len(e.b.sent) != 0 {
				t.Fatalf("sent %d orders", len(e.b.sent))
			}
		})
	}
}

func TestSizing(t *testing.T) {
	gold := Instrument{Name: "XAUUSD", ContractSize: 100, LotStep: 0.01, LotMin: 0.01}
	cases := []struct {
		equity, risk, mult, maxLot, entry, sl, want float64
	}{
		{1000, 0.5, 1, 0.1, 2000.20, 1995.20, 0.01},  // 5 / (5 x 100)
		{1000, 1, 1, 0.1, 2000.20, 1995.20, 0.02},    // 10 / 500
		{1000, 1, 0.5, 0.1, 2000.20, 1995.20, 0.01},  // halved
		{1000, 1, 0.49, 0.1, 2000.20, 1995.20, 0},    // 0.0098: below the min lot
		{10000, 1, 1, 0.1, 2000.20, 1995.20, 0.1},    // 0.2 capped by max lot
		{10000, 1, 1, 0.155, 2000.20, 1995.20, 0.15}, // max lot floored to the step
		{1000, 0.5, 1, 0.1, 2000.20, 2005.20, 0.01},  // a sell's stop above
		{1000, 0.5, 1, 0.1, 2000.20, 2000.20, 0},     // no distance
		{0, 0.5, 1, 0.1, 2000.20, 1995.20, 0},        // no equity
		{1000, 0.7, 1, 0.1, 2000.20, 1995.20, 0.01},  // 0.014 floors to 0.01
		{1000, 0.6, 1, 0.1, 2000.20, 1997.20, 0.02},  // 6 / 300 = 0.02 exactly
	}
	for _, c := range cases {
		if got := Size(gold, c.equity, c.risk, c.mult, c.maxLot, c.entry, c.sl); got != c.want {
			t.Errorf("Size(%+v) = %v, want %v", c, got, c.want)
		}
	}
}

func TestModifyRules(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t, nil)
	o, err := e.g.Open(ctx, m15()) // buy, sl 1995.20
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		id       int64
		sl, tp   float64
		wantCode string
	}{
		{o.ID, 1995.20, 2010, ""},               // same stop, new target
		{o.ID, 1995.19, 2010, CodeSLLooser},     // just looser
		{o.ID, 1996, 0, ""},                     // tighter, target removed
		{o.ID, 0, 2010, CodeSLRemoved},          // removed
		{o.ID, 1995.99, 0, CodeSLLooser},        // back down
		{o.ID, 2001, 0, ""},                     // past the entry (locks profit)
		{4242, 1999, 0, CodeUnknownPos},         // not open
		{o.ID, -1, 0, CodeSLRemoved},            // negative
		{o.ID, 2001.5, 2002, ""},                // tighter
		{o.ID, 2001.499999, 2002, CodeSLLooser}, // a hair looser
	}
	for i, c := range cases {
		err := e.g.Modify(ctx, c.id, c.sl, c.tp)
		if CodeOf(err) != c.wantCode {
			t.Fatalf("case %d (sl %v): code %q (%v), want %q", i, c.sl, CodeOf(err), err, c.wantCode)
		}
	}
	// A sell: up is looser.
	e.b.pos = append(e.b.pos, broker.Position{ID: 77, Instrument: "XAUUSD", Side: broker.Sell, Lots: 0.01, Entry: 2000, SL: 2005, Tag: "m15/range_fade"})
	if c := CodeOf(e.g.Modify(ctx, 77, 2005.01, 0)); c != CodeSLLooser {
		t.Fatalf("sell looser: %q", c)
	}
	if err := e.g.Modify(ctx, 77, 2004, 0); err != nil {
		t.Fatalf("sell tighter: %v", err)
	}
	ds, _ := ReadDecisions(e.cfg.Dir)
	n := 0
	for _, d := range ds {
		if d.Kind == KindModify {
			n++
		}
	}
	if n != len(cases)+2 {
		t.Fatalf("%d modify decisions logged, want %d", n, len(cases)+2)
	}
}

func TestCloseAlwaysAllowed(t *testing.T) {
	e := newEnv(t, nil)
	ctx := context.Background()
	o, _ := e.g.Open(ctx, m15())
	if err := e.g.Trip("test", "cli"); err != nil {
		t.Fatal(err)
	}
	if err := e.g.Close(ctx, o.ID, "manual"); err != nil {
		t.Fatalf("close with the kill switch tripped: %v", err)
	}
	// Tightening is allowed too while tripped.
	if err := e.g.Modify(ctx, o.ID, 1999, 0); err != nil {
		t.Fatalf("tighten while tripped: %v", err)
	}
	if len(e.b.closed) != 1 {
		t.Fatal("close not sent")
	}
}

// TestConcurrentEntries: checks run one at a time, so many entries at once
// cannot all slip under max_open.
func TestConcurrentEntries(t *testing.T) {
	e := newEnv(t, nil)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.g.Open(context.Background(), m15())
		}()
	}
	wg.Wait()
	if len(e.b.sent) != 1 {
		t.Fatalf("%d entries sent, max_open is 1", len(e.b.sent))
	}
}
