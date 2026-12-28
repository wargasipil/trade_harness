package sim

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/recorder"
)

const inst = "XAUUSD"

// tickGold: contract 100, commission 3.5 per lot per side, swap long
// -400 points (= -40 money per lot per night), short +50 (= +5), triple
// on Wednesday, always open.
func tickGold() bt.Instrument {
	in := goldInstrument()
	in.Sessions = nil
	return in
}

// t0 is a Tuesday in June (New York on EDT: the 17:00 rollover is 21:00 UTC).
var t0 = time.Date(2026, 6, 2, 10, 0, 0, 0, time.UTC)

func at(ms int) time.Time { return t0.Add(time.Duration(ms) * time.Millisecond) }

type tsim struct {
	*TickSim
	t *testing.T
}

func newSim(t *testing.T, mod func(*TickConfig)) tsim {
	t.Helper()
	cfg := TickConfig{Account: "t", Balance: 10000, Leverage: 100, Instruments: []bt.Instrument{tickGold()}}
	if mod != nil {
		mod(&cfg)
	}
	s, err := NewTick(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return tsim{s, t}
}

func (s tsim) tick(when time.Time, bid, ask float64) TickUpdate {
	s.t.Helper()
	up, err := s.Feed(broker.Quote{Instrument: inst, Time: when, Bid: bid, Ask: ask})
	if err != nil {
		s.t.Fatal(err)
	}
	return up
}

func (s tsim) market(side broker.Side, lots, sl, tp float64) broker.Order {
	s.t.Helper()
	o, err := s.Market(context.Background(), broker.MarketOrder{Instrument: inst, Side: side, Lots: lots, SL: sl, TP: tp})
	if err != nil {
		s.t.Fatal(err)
	}
	return o
}

func (s tsim) positions() []broker.Position {
	ps, _ := s.Positions(context.Background())
	return ps
}

func (s tsim) account() broker.Account {
	a, _ := s.Account(context.Background())
	return a
}

func TestLatencyPicksTheFirstTickAfterIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		latency time.Duration
		fillAt  time.Time
		ask     float64
	}{
		{"default 300ms", 0, at(300), 2000.6},
		{"500ms", 500 * time.Millisecond, at(700), 2000.8},
		{"none", LatencyNone, at(0), 2000.2},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := newSim(t, func(cfg *TickConfig) { cfg.Latency = c.latency })
			s.tick(at(0), 2000, 2000.2)
			o := s.market(broker.Buy, 0.1, 1990, 0)
			var fills []broker.Fill
			for _, x := range []struct {
				ms       int
				bid, ask float64
			}{{100, 2000.1, 2000.3}, {299, 2000.3, 2000.5}, {300, 2000.4, 2000.6}, {450, 2000.5, 2000.7}, {700, 2000.6, 2000.8}} {
				fills = append(fills, s.tick(at(x.ms), x.bid, x.ask).Fills...)
			}
			all, _ := s.Fills(context.Background(), time.Time{}, time.Time{})
			if len(all) != 1 || all[0].Kind != broker.FillOpen || !all[0].Time.Equal(c.fillAt) || all[0].Price != c.ask || all[0].OrderID != o.ID {
				t.Fatalf("fills %+v, want one open at %s on the ask %v", all, c.fillAt.Format("15:04:05.000"), c.ask)
			}
			if !all[0].Requested.Equal(at(0)) {
				t.Errorf("requested %v", all[0].Requested)
			}
		})
	}
}

func TestSlippage(t *testing.T) {
	s := newSim(t, func(cfg *TickConfig) {
		cfg.Latency = LatencyNone
		cfg.Slippage = Slippage{Fixed: 0.05, VolFactor: 1, VolTicks: 4}
	})
	// Mid moves 0.1, 0.3, 0.2, 0.4: mean 0.25 over the last 4.
	mids := []float64{2000, 2000.1, 1999.8, 2000, 2000.4}
	for i, m := range mids {
		s.tick(at(i*10), m-0.1, m+0.1)
	}
	s.market(broker.Buy, 0.1, 1990, 2010)
	ps := s.positions()
	if len(ps) != 1 || !near(ps[0].Entry, 2000.5+0.05+0.25) {
		t.Fatalf("buy entry %+v, want ask 2000.5 + 0.30", ps)
	}
	f, _ := s.Fills(context.Background(), time.Time{}, time.Time{})
	if !near(f[0].Slippage, 0.30) {
		t.Errorf("fill slippage %v", f[0].Slippage)
	}
	// A take-profit fills at the tick's price, without slippage.
	up := s.tick(at(100), 2010.2, 2010.4)
	if len(up.Trades) != 1 || up.Trades[0].Reason != broker.FillTP || up.Trades[0].Exit != 2010.2 || up.Fills[0].Slippage != 0 {
		t.Fatalf("tp %+v", up)
	}
	// A sell's slippage takes from the bid; the window now holds moves
	// 0.2, 0.4, 9.8, 0... recompute from the ticks fed.
	s2 := newSim(t, func(cfg *TickConfig) { cfg.Latency = LatencyNone; cfg.Slippage = Slippage{Fixed: 0.05} })
	s2.tick(at(0), 2000, 2000.2)
	s2.market(broker.Sell, 0.1, 2010, 0)
	if p := s2.positions(); !near(p[0].Entry, 1999.95) {
		t.Errorf("sell entry %v, want bid 2000 - 0.05", p[0].Entry)
	}
	// A stop-loss is a market exit: slippage against the trader.
	up = s2.tick(at(10), 2009.9, 2010.1)
	if len(up.Trades) != 1 || up.Trades[0].Reason != broker.FillSL || !near(up.Trades[0].Exit, 2010.15) {
		t.Errorf("short sl exit %+v, want ask 2010.1 + 0.05", up.Trades)
	}
}

func TestStopFirst(t *testing.T) {
	s := newSim(t, nil)
	s.tick(at(0), 2000, 2000.2)
	s.market(broker.Buy, 0.1, 1995, 0)
	s.tick(at(300), 2000, 2000.2)
	p := s.positions()[0]
	if err := s.Close(context.Background(), p.ID, "manual"); err != nil {
		t.Fatal(err)
	}
	if os, _ := s.Orders(context.Background()); len(os) != 1 || os[0].Kind != broker.OrderClose {
		t.Fatalf("orders %+v", os)
	}
	// The close request is due on the same tick the stop is hit: the stop wins.
	up := s.tick(at(600), 1994.9, 1995.1)
	if len(up.Trades) != 1 || up.Trades[0].Reason != broker.FillSL || len(up.Fills) != 1 {
		t.Fatalf("update %+v", up)
	}
	if os, _ := s.Orders(context.Background()); len(os) != 0 {
		t.Errorf("close request left over: %+v", os)
	}
	if all, _ := s.Trades(context.Background(), time.Time{}, time.Time{}); len(all) != 1 {
		t.Errorf("%d trades", len(all))
	}
}

func TestGapThroughTheStop(t *testing.T) {
	s := newSim(t, func(cfg *TickConfig) { cfg.Latency = LatencyNone })
	s.tick(at(0), 2000, 2000.2)
	s.market(broker.Buy, 1, 1990, 0)
	s.tick(at(10), 1995, 1995.2)
	up := s.tick(at(20), 1985, 1985.2) // jumped over 1990
	tr := up.Trades[0]
	if tr.Exit != 1985 || tr.Reason != broker.FillSL {
		t.Fatalf("exit %v (%s), want the gap price 1985, not the stop 1990", tr.Exit, tr.Reason)
	}
	// gross = (1985 - 2000.2) * 1 * 100 = -1520; commission 3.5 * 2.
	if !near(tr.Gross, -1520) || !near(tr.Commission, 7) || !near(tr.Net, -1527) || !near(s.account().Balance, 10000-1527) {
		t.Errorf("trade %+v balance %v", tr, s.account().Balance)
	}
	if !near(tr.Risk, 10.2*100) || !near(tr.R, -1527/1020.0) {
		t.Errorf("risk %v r %v", tr.Risk, tr.R)
	}
}

func TestSpreadWidening(t *testing.T) {
	s := newSim(t, func(cfg *TickConfig) { cfg.Latency = LatencyNone })
	s.tick(at(0), 2000, 2000.2)
	s.market(broker.Buy, 0.1, 1999.5, 0)
	s.market(broker.Sell, 0.1, 2000.8, 0)
	// Rollover-like widening: the mid goes up, yet the bid drops through
	// the long's stop and the ask rises through the short's.
	up := s.tick(at(10), 1999.4, 2001)
	if len(up.Trades) != 2 {
		t.Fatalf("trades %+v", up.Trades)
	}
	for _, tr := range up.Trades {
		if tr.Reason != broker.FillSL {
			t.Errorf("%s exit %v reason %s", tr.Side, tr.Exit, tr.Reason)
		}
	}
	if up.Trades[0].Exit != 1999.4 || up.Trades[1].Exit != 2001 {
		t.Errorf("exits %v %v", up.Trades[0].Exit, up.Trades[1].Exit)
	}
	// A buy sent into a wide spread fills at the wide ask.
	s.market(broker.Buy, 0.1, 1990, 0)
	if p := s.positions(); p[0].Entry != 2001 {
		t.Errorf("entry %v", p[0].Entry)
	}
}

func TestSwapAtRollover(t *testing.T) {
	s := newSim(t, func(cfg *TickConfig) { cfg.Latency = LatencyNone })
	tue := time.Date(2026, 6, 2, 20, 0, 0, 0, time.UTC) // 16:00 New York
	s.Feed(broker.Quote{Instrument: inst, Time: tue, Bid: 2000, Ask: 2000.2})
	s.market(broker.Buy, 1, 1900, 0)
	s.market(broker.Sell, 1, 2100, 0)
	s.tick(tue.Add(time.Hour-time.Second), 2000, 2000.2) // 20:59:59 UTC, before 17:00 NY
	if p := s.positions(); p[0].Swap != 0 || p[1].Swap != 0 {
		t.Fatalf("swap before rollover %+v", p)
	}
	s.tick(tue.Add(time.Hour+time.Second), 2000, 2000.2) // Tuesday's rollover: x1
	p := s.positions()
	if !near(p[0].Swap, -40) || !near(p[1].Swap, 5) {
		t.Fatalf("after Tuesday: long %v short %v, want -40 and +5", p[0].Swap, p[1].Swap)
	}
	s.tick(tue.Add(25*time.Hour+time.Second), 2000, 2000.2) // Wednesday's: x3
	p = s.positions()
	if !near(p[0].Swap, -160) || !near(p[1].Swap, 20) {
		t.Fatalf("after Wednesday: long %v short %v, want -160 and +20", p[0].Swap, p[1].Swap)
	}
	// Closing books the swap into the balance: commission 4 x 3.5,
	// prices back where they opened (long -0.2, short -0.2 spread).
	ctx := context.Background()
	for _, x := range p {
		if err := s.Close(ctx, x.ID, "end"); err != nil {
			t.Fatal(err)
		}
	}
	want := 10000 - 160 + 20 - 14 - 20 - 20
	if b := s.account().Balance; !near(b, float64(want)) {
		t.Errorf("balance %v, want %v", b, want)
	}
	trs, _ := s.Trades(ctx, time.Time{}, time.Time{})
	if !near(trs[0].Swap, -160) || !near(trs[0].Net, -20-7-160) {
		t.Errorf("long trade %+v", trs[0])
	}
}

func TestMarginRefusal(t *testing.T) {
	s := newSim(t, func(cfg *TickConfig) { cfg.Balance = 1000 })
	s.tick(at(0), 2000, 2000.2)
	// 1 lot at 2000.2 with 1:100 needs 2000.2 of margin.
	_, err := s.Market(context.Background(), broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 1})
	if !errors.Is(err, broker.ErrMargin) {
		t.Fatalf("err %v, want ErrMargin", err)
	}
	// Two 0.4 lots sent before either fills: both pass at sending, the
	// second is refused at its fill (800.08 + 800.08 > 1000 - commission).
	s.market(broker.Buy, 0.4, 0, 0)
	s.market(broker.Buy, 0.4, 0, 0)
	up := s.tick(at(300), 2000, 2000.2)
	if len(up.Fills) != 2 || up.Fills[0].Kind != broker.FillOpen || up.Fills[1].Kind != broker.FillRejected || up.Fills[1].Reason != "margin" {
		t.Fatalf("fills %+v", up.Fills)
	}
	if len(s.positions()) != 1 {
		t.Errorf("positions %d", len(s.positions()))
	}
}

func TestStopOut(t *testing.T) {
	s := newSim(t, func(cfg *TickConfig) { cfg.Balance, cfg.StopOut, cfg.Latency = 1000, 50, LatencyNone })
	s.tick(at(0), 2000, 2000.2)
	s.market(broker.Buy, 0.4, 0, 0) // margin 800.08, commission 1.4
	// Margin level 50% at equity 400.04: bid 2000.2 - (998.6-400.04)/40 = 1985.236.
	if up := s.tick(at(10), 1985.3, 1985.5); len(up.Trades) != 0 {
		t.Fatalf("stopped out too early: %+v", up.Trades)
	}
	a := s.account()
	if !near(a.MarginLevel, (998.6-(2000.2-1985.3)*40)*100/800.08) {
		t.Errorf("margin level %v", a.MarginLevel)
	}
	up := s.tick(at(20), 1985.2, 1985.4)
	if len(up.Trades) != 1 || up.Trades[0].Reason != broker.FillStopOut || up.Trades[0].Exit != 1985.2 {
		t.Fatalf("stop-out %+v", up)
	}
	if a := s.account(); !a.StoppedOut || a.Open != 0 {
		t.Errorf("account %+v", a)
	}
	// The biggest loser goes first, and a gap below zero leaves 0
	// (negative balance protection).
	s2 := newSim(t, func(cfg *TickConfig) { cfg.Balance, cfg.Latency = 1000, LatencyNone })
	s2.tick(at(0), 2000, 2000.2)
	s2.market(broker.Buy, 0.3, 0, 0)
	s2.market(broker.Sell, 0.01, 0, 0)
	up = s2.tick(at(10), 1950, 1950.2)
	if len(up.Trades) != 2 || up.Trades[0].Side != broker.Buy || up.Trades[0].Reason != broker.FillStopOut {
		t.Fatalf("order of stop-out %+v", up.Trades)
	}
	if b := s2.account().Balance; b != 0 {
		t.Errorf("balance %v, want 0 after negative balance protection", b)
	}
	if _, err := s2.Market(context.Background(), broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.01}); !errors.Is(err, broker.ErrStoppedOut) {
		t.Errorf("order after stop-out: %v", err)
	}
}

func TestRefusals(t *testing.T) {
	ctx := context.Background()
	s := newSim(t, nil)
	if _, err := s.Market(ctx, broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.1}); !errors.Is(err, broker.ErrNoQuote) {
		t.Errorf("no quote: %v", err)
	}
	s.tick(at(0), 2000, 2000.2)
	for _, c := range []struct {
		o    broker.MarketOrder
		want error
	}{
		{broker.MarketOrder{Instrument: "EURUSD", Side: broker.Buy, Lots: 0.1}, broker.ErrUnknownInstrument},
		{broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.015}, broker.ErrInvalidLots},
		{broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.001}, broker.ErrInvalidLots},
		{broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.1, SL: 2000.1}, broker.ErrInvalidLevels},
		{broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.1, TP: 1999}, broker.ErrInvalidLevels},
		{broker.MarketOrder{Instrument: inst, Side: broker.Sell, Lots: 0.1, SL: 2000.1}, broker.ErrInvalidLevels},
	} {
		if _, err := s.Market(ctx, c.o); !errors.Is(err, c.want) {
			t.Errorf("%+v: %v, want %v", c.o, err, c.want)
		}
	}
	if _, err := s.Feed(broker.Quote{Instrument: inst, Time: at(-1), Bid: 2000, Ask: 2000.2}); err == nil {
		t.Error("an older tick was taken")
	}
	if _, err := s.Feed(broker.Quote{Instrument: inst, Time: at(1), Bid: 2000, Ask: 1999}); err == nil {
		t.Error("ask under bid was taken")
	}
	if err := s.Modify(ctx, 99, 0, 0); !errors.Is(err, broker.ErrUnknownPosition) {
		t.Errorf("modify unknown: %v", err)
	}
	// Market closed by the sessions.
	c := newSim(t, func(cfg *TickConfig) { cfg.Instruments = []bt.Instrument{goldInstrument()} })
	sat := time.Date(2026, 6, 6, 12, 0, 0, 0, time.UTC)
	c.Feed(broker.Quote{Instrument: inst, Time: sat, Bid: 2000, Ask: 2000.2})
	if _, err := c.Market(ctx, broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.1}); !errors.Is(err, broker.ErrMarketClosed) {
		t.Errorf("weekend: %v", err)
	}
}

func TestModifyAndClose(t *testing.T) {
	ctx := context.Background()
	s := newSim(t, nil)
	s.tick(at(0), 2000, 2000.2)
	s.market(broker.Buy, 0.5, 1990, 2050)
	s.tick(at(300), 2001, 2001.2)
	p := s.positions()[0]
	if err := s.Modify(ctx, p.ID, 2001.5, 0); !errors.Is(err, broker.ErrInvalidLevels) {
		t.Errorf("stop above the bid: %v", err)
	}
	if err := s.Modify(ctx, p.ID, 1999, 0); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(ctx, p.ID, "done"); err != nil {
		t.Fatal(err)
	}
	s.tick(at(500), 2003, 2003.2) // not yet: 200 ms after the request
	if len(s.positions()) != 1 {
		t.Fatal("closed before the latency passed")
	}
	up := s.tick(at(600), 2004, 2004.2)
	tr := up.Trades[0]
	// (2004 - 2001.2) * 0.5 * 100 = 140, commission 0.5 * 3.5 * 2 = 3.5.
	if tr.Reason != broker.FillClose || tr.Exit != 2004 || !near(tr.Net, 136.5) || tr.FinalSL != 1999 || tr.SL != 1990 || tr.TP != 0 {
		t.Errorf("trade %+v", tr)
	}
	if up.Fills[0].Reason != "done" || up.Fills[0].Side != broker.Sell || !up.Fills[0].Requested.Equal(at(300)) {
		t.Errorf("close fill %+v", up.Fills[0])
	}
	if b := s.account().Balance; !near(b, 10136.5) {
		t.Errorf("balance %v", b)
	}
}

// TestRestore: an account saved mid-run and restored from its Store goes
// on exactly as one that never stopped.
func TestRestore(t *testing.T) {
	ticks := []broker.Quote{}
	for i := 0; i < 400; i++ {
		px := math.Round((2000+3*math.Sin(float64(i)/12)+0.1*math.Sin(float64(i)*1.7))*1000) / 1000
		ticks = append(ticks, broker.Quote{Instrument: inst, Time: at(i * 150), Bid: px, Ask: px + 0.2})
	}
	trade := func(s *TickSim, i int, q broker.Quote) {
		if i%25 == 0 {
			side := broker.Buy
			sl, tp := q.Bid-1.5, q.Bid+1.5
			if i%50 == 0 {
				side, sl, tp = broker.Sell, q.Ask+1.5, q.Ask-1.5
			}
			if _, err := s.Market(context.Background(), broker.MarketOrder{Instrument: inst, Side: side, Lots: 0.2, SL: sl, TP: tp}); err != nil {
				t.Fatal(err)
			}
		}
	}
	cfg := func() TickConfig {
		return TickConfig{Account: "r", Balance: 5000, Instruments: []bt.Instrument{tickGold()}, Slippage: Slippage{Fixed: 0.02, VolFactor: 0.5}}
	}
	one, _ := NewTick(cfg())
	for i, q := range ticks {
		if _, err := one.Feed(q); err != nil {
			t.Fatal(err)
		}
		trade(one, i, q)
	}

	st := NewStore(t.TempDir())
	if err := st.Create(State{ID: "r", Mode: ModeTick, Currency: "USD", Leverage: 200, Balance: 5000}, false); err != nil {
		t.Fatal(err)
	}
	c := cfg()
	c.Journal = st.Journal("r")
	a, _ := NewTick(c)
	for i, q := range ticks[:200] {
		a.Feed(q)
		trade(a, i, q)
	}
	s, _ := st.Load("r")
	ts := a.State()
	s.Tick = &ts
	if err := st.Save(s); err != nil {
		t.Fatal(err)
	}
	// Restore from disk only.
	s2, _ := st.Load("r")
	fills, _ := Read[broker.Fill](st, "r", FileFills)
	trades, _ := Read[broker.Trade](st, "r", FileTrades)
	c = cfg()
	c.Journal, c.State, c.History = st.Journal("r"), s2.Tick, History{Fills: fills, Trades: trades}
	b, err := NewTick(c)
	if err != nil {
		t.Fatal(err)
	}
	// The volatility window starts empty after a restore: feed the
	// slippage's window from the ticks before (a live restart would
	// lose it; Restore keeps the comparison exact).
	b.vols[inst] = a.vols[inst]
	for i, q := range ticks[200:] {
		b.Feed(q)
		trade(b, i+200, q)
	}
	ctx := context.Background()
	want, _ := one.Trades(ctx, time.Time{}, time.Time{})
	got, _ := b.Trades(ctx, time.Time{}, time.Time{})
	if len(want) < 5 || !reflect.DeepEqual(want, got) {
		t.Fatalf("restored run differs: %d vs %d trades", len(want), len(got))
	}
	onDisk, _ := Read[broker.Trade](st, "r", FileTrades)
	if !reflect.DeepEqual(onDisk, want) {
		t.Errorf("trades.jsonl differs from the run")
	}
	if one.account().Balance != b.account().Balance {
		t.Errorf("balance %v vs %v", one.account().Balance, b.account().Balance)
	}
}

func (t *TickSim) account() broker.Account {
	a, _ := t.Account(context.Background())
	return a
}

// TestFeedRecordedTicks feeds ticks the way the recorder stores them and
// fills on their arrival time, not the broker's stamp.
func TestFeedRecordedTicks(t *testing.T) {
	data := t.TempDir()
	dir := filepath.Join(data, "market", inst, "ticks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	var lines []byte
	for i := 0; i < 10; i++ {
		tk := recorder.Tick{Time: at(i * 100), Arrival: at(i*100 + 80), Bid: 2000 + float64(i)*0.1, Ask: 2000.2 + float64(i)*0.1}
		b, _ := json.Marshal(tk)
		lines = append(append(lines, b...), '\n')
	}
	if err := os.WriteFile(filepath.Join(dir, t0.Format("2006-01-02")+".jsonl"), lines, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newSim(t, nil)
	sent := false
	err := FeedTicks(s.TickSim, inst, recorder.Open(data).Ticks(inst, t0, t0.Add(time.Hour)), func(q broker.Quote, _ TickUpdate) error {
		if !sent {
			sent = true
			_, err := s.Market(context.Background(), broker.MarketOrder{Instrument: inst, Side: broker.Buy, Lots: 0.1})
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	f, _ := s.Fills(context.Background(), time.Time{}, time.Time{})
	// Sent at the first arrival (80 ms); the first tick at or after 380 ms arrives at 380 ms.
	if len(f) != 1 || !f[0].Time.Equal(at(380)) || !near(f[0].Price, 2000.5) {
		t.Fatalf("fills %+v", f)
	}
}
