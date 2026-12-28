package risk_test

import (
	"context"
	"fmt"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
	"github.com/wargasipil/trade_harness/permission"
	"github.com/wargasipil/trade_harness/risk"
)

// The fast loop proposes; the Guard sizes the entry from the risk percent
// and refuses what breaks a limit.
func ExampleGuard() {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	gold, _ := sim.DefaultInstrument("XAUUSD")
	acc, _ := sim.NewTick(sim.TickConfig{Account: "A", Balance: 1000, Instruments: []bt.Instrument{gold}, Latency: sim.LatencyNone})
	acc.Feed(broker.Quote{Instrument: "XAUUSD", Time: now, Bid: 2000, Ask: 2000.20})

	menu, _ := permission.ParseMenu([]byte(`{"regimes":["range","unclear"],"tracks":{"m15":{"range":["range_fade"]}}}`))
	perms := risk.NewStatic(menu)
	perms.Set(permission.Permission{Track: "m15", Regime: "range", Allowed: []string{"range_fade"}, Bias: "long",
		SizeMult: 1, CreatedAt: now, ValidUntil: now.Add(time.Hour), Source: permission.SourceManual})

	cfg := risk.Defaults() // 0.5% a trade, max 0.10 lot; no Dir: in memory
	g, _ := risk.Guard(acc, cfg, perms, func() time.Time { return now })

	o, err := g.Open(ctx, risk.Proposal{Track: "m15", Playbook: "range_fade", Instrument: "XAUUSD", Side: broker.Buy, SL: 1997.70})
	fmt.Println(o.Lots, err)
	_, err = g.Open(ctx, risk.Proposal{Track: "m15", Playbook: "range_fade", Instrument: "XAUUSD", Side: broker.Sell, SL: 2003})
	fmt.Println(risk.CodeOf(err))
	_, err = g.Open(ctx, risk.Proposal{Track: "m15", Playbook: "range_fade", Instrument: "XAUUSD", Side: broker.Buy})
	fmt.Println(risk.CodeOf(err))
	// Output:
	// 0.02 <nil>
	// perm_bias
	// sl_required
}
