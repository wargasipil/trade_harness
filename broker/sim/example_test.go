package sim_test

import (
	"context"
	"fmt"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
)

// A tick account: a buy sent on one tick fills on the first tick 300 ms
// later, at the ask plus slippage, and its stop-loss closes it on the bid.
func ExampleTickSim() {
	gold, _ := sim.DefaultInstrument("XAUUSD")
	acc, _ := sim.NewTick(sim.TickConfig{Account: "A", Balance: 1000, Instruments: []bt.Instrument{gold},
		Slippage: sim.Slippage{Fixed: 0.05}})
	t0 := time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)
	tick := func(ms int, bid, ask float64) sim.TickUpdate {
		up, _ := acc.Feed(broker.Quote{Instrument: "XAUUSD", Time: t0.Add(time.Duration(ms) * time.Millisecond), Bid: bid, Ask: ask})
		return up
	}
	tick(0, 2000.00, 2000.20)
	acc.Market(context.Background(), broker.MarketOrder{Instrument: "XAUUSD", Side: broker.Buy, Lots: 0.1, SL: 1998})
	tick(120, 2000.10, 2000.30) // too early: the order is still on its way
	up := tick(310, 2000.20, 2000.40)
	fmt.Printf("%s at %.2f (+%.2f slippage)\n", up.Fills[0].Kind, up.Fills[0].Price, up.Fills[0].Slippage)
	up = tick(900, 1997.90, 1998.10) // through the stop
	t := up.Trades[0]
	fmt.Printf("%s at %.2f, net %.2f\n", t.Reason, t.Exit, t.Net)
	// Output:
	// open at 2000.45 (+0.05 slippage)
	// sl at 1997.85, net -26.00
}
