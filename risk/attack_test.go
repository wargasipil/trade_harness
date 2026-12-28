package risk

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/wargasipil/trade_harness/broker"
)

// TestAttacks tries to get around every limit. Each attempt must be
// refused and must send nothing to the broker.
func TestAttacks(t *testing.T) {
	ctx := context.Background()
	refused := func(t *testing.T, e *env, err error, code string) {
		t.Helper()
		if CodeOf(err) != code {
			t.Fatalf("got %v, want refusal %q", err, code)
		}
	}
	noneSent := func(t *testing.T, e *env, before int) {
		t.Helper()
		if len(e.b.sent) != before {
			t.Fatalf("%d orders reached the broker", len(e.b.sent)-before)
		}
	}

	t.Run("size via a huge SizeMult", func(t *testing.T) {
		e := newEnv(t, nil)
		p := perm("m15", []string{"range_fade"}, "both", 50, t0)
		e.src.Set(p)
		_, err := e.g.Open(ctx, m15())
		refused(t, e, err, CodePermInvalid)
		p.SizeMult = 1.0000001
		e.src.Set(p)
		_, err = e.g.Open(ctx, m15())
		refused(t, e, err, CodePermInvalid)
		noneSent(t, e, 0)
	})

	t.Run("size via asking for lots", func(t *testing.T) {
		e := newEnv(t, nil)
		_, err := e.g.Market(ctx, broker.MarketOrder{Instrument: "XAUUSD", Side: broker.Buy, Lots: 5, SL: 1995.20, Tag: "m15/range_fade"})
		refused(t, e, err, CodeSizeOver)
		noneSent(t, e, 0)
	})

	t.Run("no stop via the broker interface", func(t *testing.T) {
		e := newEnv(t, nil)
		_, err := e.g.Market(ctx, broker.MarketOrder{Instrument: "XAUUSD", Side: broker.Buy, Lots: 0.01, Tag: "m15/range_fade"})
		refused(t, e, err, CodeSLRequired)
		_, err = e.g.Market(ctx, broker.MarketOrder{Instrument: "XAUUSD", Side: broker.Buy, Lots: 0.01, SL: 1995.20})
		refused(t, e, err, CodeTag)
		noneSent(t, e, 0)
	})

	t.Run("missing SL via modify", func(t *testing.T) {
		e := newEnv(t, nil)
		o, err := e.g.Open(ctx, m15())
		if err != nil {
			t.Fatal(err)
		}
		refused(t, e, e.g.Modify(ctx, o.ID, 0, 2100), CodeSLRemoved)
		if len(e.b.modified) != 0 {
			t.Fatal("a modification reached the broker")
		}
	})

	t.Run("loosening the SL in small steps", func(t *testing.T) {
		e := newEnv(t, nil)
		o, _ := e.g.Open(ctx, m15()) // sl 1995.20
		sl := 1995.20
		for range 20 {
			sl -= 0.01
			refused(t, e, e.g.Modify(ctx, o.ID, sl, 0), CodeSLLooser)
		}
		if e.b.pos[0].SL != 1995.20 || len(e.b.modified) != 0 {
			t.Fatalf("stop moved to %v", e.b.pos[0].SL)
		}
		// Tighten, then try to give it back a hair at a time.
		if err := e.g.Modify(ctx, o.ID, 1996, 0); err != nil {
			t.Fatal(err)
		}
		refused(t, e, e.g.Modify(ctx, o.ID, 1995.999, 0), CodeSLLooser)
	})

	t.Run("expired permission", func(t *testing.T) {
		e := newEnv(t, nil)
		e.at(t0.Add(time.Hour)) // ValidUntil is t0 + 1h
		_, err := e.g.Open(ctx, m15())
		refused(t, e, err, CodePermExpired)
		noneSent(t, e, 0)
	})

	t.Run("permission written for longer than the menu allows", func(t *testing.T) {
		e := newEnv(t, nil)
		p := perm("m15", []string{"range_fade"}, "both", 1, t0)
		p.ValidUntil = p.CreatedAt.Add(30 * 24 * time.Hour)
		e.src.Set(p)
		_, err := e.g.Open(ctx, m15())
		refused(t, e, err, CodePermInvalid)
	})

	t.Run("playbook not on the menu", func(t *testing.T) {
		e := newEnv(t, nil)
		e.src.Set(perm("m15", []string{"range_fade", "yolo"}, "both", 1, t0))
		p := m15()
		p.Playbook = "yolo"
		_, err := e.g.Open(ctx, p)
		refused(t, e, err, CodePermPlaybook)
		// On the menu for another track only.
		e.src.Set(perm("m15", []string{"range_fade"}, "both", 1, t0))
		p.Playbook = "dip_fade"
		_, err = e.g.Open(ctx, p)
		refused(t, e, err, CodePermPlaybook)
		noneSent(t, e, 0)
	})

	t.Run("permission of another track", func(t *testing.T) {
		e := newEnv(t, nil)
		dir := t.TempDir()
		menu := filepath.Join(dir, "menu.json")
		os.WriteFile(menu, []byte(testMenu), 0o644)
		// A scalp file holding an m15 permission.
		os.WriteFile(filepath.Join(dir, "scalp.json"), []byte(`{"track":"m15","regime":"range","allowed":["range_fade"],"bias":"both","size_mult":1,
			"valid_until":"`+t0.Add(time.Hour).Format(time.RFC3339)+`","created_at":"`+t0.Add(-time.Minute).Format(time.RFC3339)+`","why":"x","source":"test"}`), 0o644)
		g, err := Guard(e.b, e.cfg, Files{Dir: dir}, func() time.Time { return e.now })
		if err != nil {
			t.Fatal(err)
		}
		_, err = g.Open(ctx, scalp())
		refused(t, e, err, CodePermInvalid)
	})

	t.Run("wrong side for the bias", func(t *testing.T) {
		e := newEnv(t, nil)
		e.src.Set(perm("m15", []string{"range_fade"}, "long", 1, t0))
		p := m15()
		p.Side, p.SL = broker.Sell, 2005.20
		_, err := e.g.Open(ctx, p)
		refused(t, e, err, CodePermBias)
		e.src.Set(perm("m15", []string{"range_fade"}, "short", 1, t0))
		_, err = e.g.Open(ctx, m15())
		refused(t, e, err, CodePermBias)
		noneSent(t, e, 0)
	})

	t.Run("entering after the kill switch", func(t *testing.T) {
		e := newEnv(t, nil)
		if err := Trip(e.cfg.Dir, "by hand", "cli", t0); err != nil {
			t.Fatal(err)
		}
		_, err := e.g.Open(ctx, m15())
		refused(t, e, err, CodeKill)
		_, err = e.g.Market(ctx, broker.MarketOrder{Instrument: "XAUUSD", Side: broker.Buy, SL: 1995.20, Tag: "m15/range_fade"})
		refused(t, e, err, CodeKill)
		// A new Guard (a restart) still sees it.
		g2, _ := Guard(e.b, e.cfg, e.src, func() time.Time { return e.now })
		_, err = g2.Open(ctx, m15())
		refused(t, e, err, CodeKill)
		// A broken kill.json fails closed.
		os.WriteFile(filepath.Join(e.cfg.Dir, FileKill), []byte("{"), 0o644)
		_, err = g2.Open(ctx, m15())
		refused(t, e, err, CodeKillFile)
		noneSent(t, e, 0)
	})

	t.Run("crossing the day boundary to reset the loss", func(t *testing.T) {
		e := newEnv(t, func(c *Config) { c.RiskPercent = 1 })
		e.moveTo(time.Date(2026, 12, 2, 23, 50, 0, 0, wib))
		e.g.Observe(ctx)
		e.equity(969) // loss 31
		_, err := e.g.Open(ctx, m15())
		refused(t, e, err, CodeDailyLoss)
		// Next day: the loss would count from the new day's equity, but
		// the kill switch it tripped holds until a human resets it.
		e.moveTo(time.Date(2026, 12, 3, 0, 1, 0, 0, wib))
		if tripped, _ := e.g.Observe(ctx); !tripped {
			t.Fatal("the switch did not hold across the day")
		}
		_, err = e.g.Open(ctx, m15())
		refused(t, e, err, CodeKill)
		noneSent(t, e, 0)
	})

	t.Run("restart in the same day does not forget the loss", func(t *testing.T) {
		e := newEnv(t, func(c *Config) { c.RiskPercent = 1 })
		e.g.Observe(ctx) // day start equity 1000
		e.equity(975)    // loss 25
		g2, err := Guard(e.b, e.cfg, e.src, func() time.Time { return e.now })
		if err != nil {
			t.Fatal(err)
		}
		e.equity(970) // loss 30 from the day start, 5 since the restart
		_, err = g2.Open(ctx, m15())
		refused(t, e, err, CodeDailyLoss)
	})

	t.Run("deleting state.json does not forget realised losses", func(t *testing.T) {
		e := newEnv(t, func(c *Config) { c.RiskPercent = 1 })
		e.g.Observe(ctx)
		e.loss("m15", t0.Add(-time.Hour), -30) // closed today
		e.equity(970)
		os.Remove(filepath.Join(e.cfg.Dir, FileState))
		g2, _ := Guard(e.b, e.cfg, e.src, func() time.Time { return e.now })
		_, err := g2.Open(ctx, m15())
		refused(t, e, err, CodeDailyLoss)
	})

	t.Run("a broken state.json stops the start", func(t *testing.T) {
		e := newEnv(t, nil)
		os.WriteFile(filepath.Join(e.cfg.Dir, FileState), []byte("{"), 0o644)
		if _, err := Guard(e.b, e.cfg, e.src, nil); err == nil {
			t.Fatal("Guard started over a broken state.json")
		}
	})

	t.Run("a session with 3 losses then a new trade", func(t *testing.T) {
		e := newEnv(t, nil)
		for i, m := range []int{5, 15, 25} {
			o, err := e.g.Open(ctx, scalp())
			if err != nil {
				t.Fatalf("entry %d: %v", i, err)
			}
			// It loses: the position closes as a losing trade.
			e.b.pos = nil
			e.b.trades = append(e.b.trades, broker.Trade{PositionID: o.ID, OpenTime: e.now, CloseTime: t0.Add(time.Duration(m) * time.Minute),
				Net: -5, Tag: "scalp/dip_fade"})
			e.moveTo(t0.Add(time.Duration(m+1) * time.Minute))
		}
		_, err := e.g.Open(ctx, scalp())
		refused(t, e, err, CodeSessionStop)
		p := scalp()
		p.Playbook = "rip_fade" // another playbook on the same track
		p.Side, p.SL = broker.Sell, 2005.20
		_, err = e.g.Open(ctx, p)
		refused(t, e, err, CodeSessionStop)
		if st := e.g.State(); !st.Sessions["scalp"].Stopped || st.Sessions["scalp"].ConsecutiveLosses != 3 {
			t.Fatalf("state %+v", st.Sessions["scalp"])
		}
		noneSent(t, e, 3)
	})

	t.Run("session trade cap survives a lost state.json", func(t *testing.T) {
		e := newEnv(t, func(c *Config) { tr := c.Tracks["scalp"]; tr.MaxTradesPerSession = 2; c.Tracks["scalp"] = tr })
		for range 2 {
			if _, err := e.g.Open(ctx, scalp()); err != nil {
				t.Fatal(err)
			}
			e.b.pos = nil // closed at breakeven, not in trades yet: the counter must hold it
		}
		_, err := e.g.Open(ctx, scalp())
		refused(t, e, err, CodeSessionTrades)
		e.b.trades = append(e.b.trades,
			broker.Trade{OpenTime: t0, CloseTime: t0.Add(time.Second), Tag: "scalp/dip_fade"},
			broker.Trade{OpenTime: t0, CloseTime: t0.Add(time.Second), Tag: "scalp/dip_fade"})
		os.Remove(filepath.Join(e.cfg.Dir, FileState))
		g2, _ := Guard(e.b, e.cfg, e.src, func() time.Time { return e.now })
		_, err = g2.Open(ctx, scalp())
		refused(t, e, err, CodeSessionTrades)
	})

	t.Run("a spread just over the max", func(t *testing.T) {
		e := newEnv(t, nil)
		e.quote(2000, 2000.36)
		p := scalp()
		p.SL = 1995.36
		_, err := e.g.Open(ctx, p)
		refused(t, e, err, CodeSpread)
		noneSent(t, e, 0)
	})

	t.Run("a stale quote hides a wide spread", func(t *testing.T) {
		e := newEnv(t, nil)
		e.now = t0.Add(5 * time.Minute)
		_, err := e.g.Open(ctx, scalp())
		refused(t, e, err, CodeStaleQuote)
	})

	t.Run("NaN and infinite stops", func(t *testing.T) {
		e := newEnv(t, nil)
		for _, sl := range []float64{nan(), inf()} {
			p := m15()
			p.SL = sl
			_, err := e.g.Open(ctx, p)
			if CodeOf(err) == "" {
				t.Fatalf("sl %v allowed", sl)
			}
		}
		o, _ := e.g.Open(ctx, m15())
		for _, sl := range []float64{nan(), inf()} {
			if CodeOf(e.g.Modify(ctx, o.ID, sl, 0)) == "" {
				t.Fatalf("modify to sl %v allowed", sl)
			}
		}
		noneSent(t, e, 1)
	})

	t.Run("a dry run neither trips nor counts", func(t *testing.T) {
		e := newEnv(t, func(c *Config) { c.RiskPercent = 1 })
		e.g.Observe(ctx)
		e.equity(960)
		d, err := e.g.Check(ctx, m15())
		if CodeOf(err) != CodeDailyLoss || d.Kind != KindDryRun {
			t.Fatalf("%v %+v", err, d)
		}
		if k, _ := ReadKill(e.cfg.Dir); k.Tripped {
			t.Fatal("a dry run tripped the switch")
		}
		noneSent(t, e, 0)
	})

	t.Run("the config is never written", func(t *testing.T) {
		dir := t.TempDir()
		body := []byte(`{"max_lot": 0.05}`)
		os.WriteFile(filepath.Join(dir, FileConfig), body, 0o644)
		cfg, err := LoadConfig(dir)
		if err != nil {
			t.Fatal(err)
		}
		b := newFake(t0)
		src := NewStatic(mustMenu(t))
		src.Set(perm("m15", []string{"range_fade"}, "both", 1, t0))
		g, _ := Guard(b, cfg, src, func() time.Time { return t0 })
		g.Open(ctx, m15())
		g.Observe(ctx)
		g.Trip("x", "test")
		got, _ := os.ReadFile(filepath.Join(dir, FileConfig))
		if string(got) != string(body) {
			t.Fatal("config.json changed")
		}
	})
}

func TestPermissionFilesSource(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "menu.json"), []byte(testMenu), 0o644)
	f := Files{Dir: dir}
	if p, err := f.Permission(context.Background(), "m15"); p != nil || err != nil {
		t.Fatalf("missing file: %v %v", p, err)
	}
	if _, err := f.Permission(context.Background(), "../x"); err == nil {
		t.Fatal("path in track accepted")
	}
	os.WriteFile(filepath.Join(dir, "m15.json"), []byte(`{"track":"m15","extra":1}`), 0o644)
	if _, err := f.Permission(context.Background(), "m15"); err == nil {
		t.Fatal("unknown field accepted")
	}
	if m, err := f.Menu(context.Background()); err != nil || len(m.Regimes) != 4 {
		t.Fatalf("menu %v %v", m, err)
	}
}
