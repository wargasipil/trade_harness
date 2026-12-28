package risk_test

import (
	"context"
	"testing"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
	"github.com/wargasipil/trade_harness/permission"
	"github.com/wargasipil/trade_harness/risk"
)

// TestGuardOnTickSim: the Guard wraps the simulator in tick mode. A
// falling market stops out entry after entry; the day's loss reaches
// max_daily_loss mid-run, the kill switch trips, and every later entry is
// refused while the open position still runs to its stop.
func TestGuardOnTickSim(t *testing.T) {
	ctx := context.Background()
	gold, _ := sim.DefaultInstrument("XAUUSD")
	acc, err := sim.NewTick(sim.TickConfig{Account: "A", Balance: 1000, Instruments: []bt.Instrument{gold},
		Slippage: sim.Slippage{Fixed: 0.02}})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC) // 10:00 WIB, Wednesday
	now := start
	menu, err := permission.ParseMenu([]byte(`{"regimes":["range","unclear"],"tracks":{"m15":{"range":["range_fade"],"unclear":[]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	src := risk.NewStatic(menu)
	src.Set(permission.Permission{Track: "m15", Regime: "range", Allowed: []string{"range_fade"}, Bias: "both", SizeMult: 1,
		CreatedAt: start, ValidUntil: start.Add(3 * time.Hour), Source: permission.SourceTest, Why: "integration"})
	cfg := risk.Defaults()
	cfg.Dir = t.TempDir()
	cfg.RiskPercent, cfg.MaxDailyLoss = 1, 25
	g, err := risk.Guard(acc, cfg, src, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}

	var trippedAt time.Time
	opened, refusedAfter := 0, 0
	px := 2000.0
	for s := 0; s < 1800; s++ { // 30 minutes, one tick a second, falling 0.02/s
		now = start.Add(time.Duration(s) * time.Second)
		px -= 0.02
		if _, err := acc.Feed(broker.Quote{Instrument: "XAUUSD", Time: now, Bid: px, Ask: px + 0.20}); err != nil {
			t.Fatal(err)
		}
		tripped, err := g.Observe(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if tripped && trippedAt.IsZero() {
			trippedAt = now
		}
		if s%30 != 0 { // the fast loop looks for an entry every 30 s
			continue
		}
		ps, _ := acc.Positions(ctx)
		os, _ := acc.Orders(ctx)
		if len(ps)+len(os) > 0 {
			continue
		}
		_, err = g.Open(ctx, risk.Proposal{Track: "m15", Playbook: "range_fade", Instrument: "XAUUSD", Side: broker.Buy, SL: px + 0.20 - 3})
		switch {
		case err == nil:
			if !trippedAt.IsZero() {
				t.Fatalf("entry allowed at %s after the kill switch tripped at %s", now, trippedAt)
			}
			opened++
		case risk.CodeOf(err) == risk.CodeKill || risk.CodeOf(err) == risk.CodeDailyLoss:
			refusedAfter++
		default:
			t.Fatalf("unexpected: %v", err)
		}
	}
	if trippedAt.IsZero() {
		t.Fatal("the kill switch never tripped")
	}
	if opened < 2 || refusedAfter < 10 {
		t.Fatalf("opened %d, refused after the trip %d", opened, refusedAfter)
	}
	k, _ := risk.ReadKill(cfg.Dir)
	if !k.Tripped || k.By != "auto:daily_loss" {
		t.Fatalf("kill %+v", k)
	}
	// No position opened after the trip.
	fills, _ := acc.Fills(ctx, trippedAt, time.Time{})
	for _, f := range fills {
		if f.Kind == broker.FillOpen {
			t.Fatalf("a position opened at %s, after the trip at %s", f.Time, trippedAt)
		}
	}
	// Every trade lost; the day's loss is at or past the limit.
	st := g.State()
	if st.DayLoss < 25 || !st.Kill.Tripped {
		t.Fatalf("state %+v", st)
	}
	trades, _ := acc.Trades(ctx, time.Time{}, time.Time{})
	for _, tr := range trades {
		if tr.Tag != "m15/range_fade" || tr.Lots != 0.03 {
			t.Fatalf("trade %+v", tr)
		}
	}
	ds, _ := risk.ReadDecisions(cfg.Dir)
	var allowed, refused, observe int
	for _, d := range ds {
		switch {
		case d.Kind == risk.KindObserve:
			observe++
		case d.Allowed:
			allowed++
			if d.Permission == nil || d.Quote == nil || d.Lots != 0.03 {
				t.Fatalf("allowed decision without its context: %+v", d)
			}
		default:
			refused++
		}
	}
	if allowed != opened || refused != refusedAfter || observe != 1 {
		t.Fatalf("audit: %d allowed, %d refused, %d observe; want %d, %d, 1", allowed, refused, observe, opened, refusedAfter)
	}
	t.Logf("%d entries, %d trades, tripped at %s (day loss %.2f), %d entries refused after", opened, len(trades),
		trippedAt.Format("15:04:05"), st.DayLoss, refusedAfter)
}
