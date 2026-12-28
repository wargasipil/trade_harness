package sim

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
)

// scripted sends a given signal at given step-candle close times.
type scripted struct{ at map[time.Time]bt.Signal }

func (*scripted) Name() string         { return "scripted" }
func (*scripted) Timeframes() []string { return []string{"M15"} }
func (*scripted) Warmup() int          { return 1 }
func (s *scripted) OnCandle(c *bt.Context) bt.Signal {
	if sig, ok := s.at[c.Time()]; ok {
		return sig
	}
	return bt.Wait
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// TestCandleKnownAnswer: hand-made candles with answers worked out by
// hand, run by san_backtest.Run, by Replay (catch-up and stepwise) and
// read through the broker interface.
func TestCandleKnownAnswer(t *testing.T) {
	in := goldInstrument()
	in.Sessions, in.SwapLong, in.SwapShort = nil, 0, 0
	t0 := time.Date(2026, 6, 2, 0, 0, 0, 0, time.UTC) // a Tuesday, far from the 21:00 UTC rollover
	q := func(i int) time.Time { return t0.Add(time.Duration(i) * 15 * time.Minute) }
	type ohlc struct{ o, h, l, c float64 }
	rows := []ohlc{
		{100, 100.5, 99.5, 100},    // 0 warm-up
		{100, 101, 99.8, 100.5},    // 1 close 00:30: Buy(99, 102)
		{100.6, 101.2, 100.2, 101}, // 2 entry at its ask open 100.8
		{101, 102.5, 100.9, 102.2}, // 3 target 102 hit
		{102.2, 102.4, 101.8, 102}, // 4
		{102, 102.3, 101.7, 101.9}, // 5 close 01:30: Sell(103, 98)
		{101.9, 102.2, 101.6, 102}, // 6 entry at its bid open 101.9
		{104, 104.5, 103.8, 104.2}, // 7 gaps over the stop: out at the ask open 104.2
		{104.2, 104.4, 104, 104},   // 8
	}
	var cs []bt.Candle
	for i, r := range rows {
		cs = append(cs, bt.Candle{OpenTime: q(i), CloseTime: q(i + 1), Open: r.o, High: r.h, Low: r.l, Close: r.c,
			AskOpen: r.o + 0.2, AskHigh: r.h + 0.2, AskLow: r.l + 0.2, AskClose: r.c + 0.2})
	}
	dir := t.TempDir()
	writeCSV(t, dir, in.Name, "M15", cs)
	strat := func() bt.Strategy {
		return &scripted{at: map[time.Time]bt.Signal{q(2): bt.Buy(99, 102), q(6): bt.Sell(103, 98)}}
	}
	cfg := func() bt.Config {
		return bt.Config{Strategy: strat(), Instrument: in.Name, Data: &bt.CSV{Dir: dir, Instruments: map[string]bt.Instrument{in.Name: in}},
			From: q(1), To: q(9), Balance: 10000, Risk: 1, Leverage: 200, Cache: "off"}
	}
	ctx := context.Background()
	run, err := bt.Run(ctx, cfg())
	if err != nil {
		t.Fatal(err)
	}
	// The answers, by hand.
	l1 := 0.55                          // 100 / ((100.8-99) * 100) = 0.5555 -> 0.55
	n1 := (102-100.8)*l1*100 - 2*3.5*l1 // 66 - 3.85
	bal := 10000 + n1
	l2 := math.Floor(bal/100/((103-101.9)*100)/0.01+1e-9) * 0.01 // 0.91
	n2 := -(104.2-101.9)*l2*100 - 2*3.5*l2
	want := []struct {
		side             bt.Side
		entry, exit, lot float64
		net              float64
		reason           string
		closeAt          time.Time
	}{
		{bt.Long, 100.8, 102, l1, n1, "target", q(4)},
		{bt.Short, 101.9, 104.2, l2, n2, "stop", q(8)},
	}
	check := func(name string, res *bt.Result) {
		t.Helper()
		if len(res.Trades) != len(want) {
			t.Fatalf("%s: %d trades, want %d: %+v", name, len(res.Trades), len(want), res.Trades)
		}
		for i, w := range want {
			g := res.Trades[i]
			if g.Side != w.side || !near(g.Entry, w.entry) || !near(g.Exit, w.exit) || !near(g.Lots, w.lot) || !near(g.Net, w.net) ||
				g.Reason != w.reason || !g.CloseTime.Equal(w.closeAt) {
				t.Errorf("%s trade %d = %+v, want %+v", name, i, g, w)
			}
		}
		if end := res.Equity[len(res.Equity)-1].Balance; !near(end, 10000+n1+n2) {
			t.Errorf("%s: final balance %v, want %v", name, end, 10000+n1+n2)
		}
	}
	check("run", run)
	for _, step := range []bool{false, true} {
		rep, err := Replay(ctx, ReplayConfig{Config: cfg(), Stepwise: step})
		if err != nil {
			t.Fatal(err)
		}
		check(fmt.Sprintf("replay stepwise=%v", step), rep)
		if d := sameRun(run, rep); d != "" {
			t.Errorf("stepwise=%v: %s", step, d)
		}
	}

	// Through the broker interface.
	cfgL := bt.LiveConfig{Config: cfg(), Now: func() time.Time { return q(20) }}
	cs2, err := NewCandle(ctx, "known", cfgL)
	if err != nil {
		t.Fatal(err)
	}
	var b broker.Broker = cs2
	trs, _ := b.Trades(ctx, time.Time{}, time.Time{})
	if len(trs) != 2 || trs[0].Reason != "target" || trs[1].Reason != "stop" || !near(trs[1].Net, n2) {
		t.Fatalf("broker trades %+v", trs)
	}
	fills, _ := b.Fills(ctx, time.Time{}, time.Time{})
	kinds := ""
	for _, f := range fills {
		kinds += f.Kind + " "
	}
	if kinds != "open tp open sl " || fills[3].Side != broker.Buy || !near(fills[0].Commission+fills[1].Commission, 2*3.5*l1) {
		t.Errorf("fills %q %+v", kinds, fills)
	}
	acc, _ := b.Account(ctx)
	if !near(acc.Balance, 10000+n1+n2) || acc.Mode != ModeCandle || acc.Open != 0 {
		t.Errorf("account %+v", acc)
	}
	quote, err := b.Quote(ctx, in.Name)
	if err != nil || quote.Bid != 104 || !near(quote.Ask, 104.2) {
		t.Errorf("quote %+v %v", quote, err)
	}
	if _, err := b.Market(ctx, broker.MarketOrder{Instrument: in.Name, Side: broker.Buy, Lots: 0.01}); err != broker.ErrPlaybookDriven {
		t.Errorf("Market in candle mode: %v", err)
	}
}

// TestReplayEqualsRun: on a synthetic CSV market (weekends, a hole,
// spread widening at rollover, sessions, commission and swap), every
// playbook gives the same trades, missed signals, equity, decisions and
// stats through Replay (catch-up and stepwise) as through Run.
func TestReplayEqualsRun(t *testing.T) {
	dir := t.TempDir()
	in := goldInstrument()
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	days := 45
	if testing.Short() {
		days = 20
	}
	market(t, dir, 42, start, days)
	data := &bt.CSV{Dir: dir, Instruments: map[string]bt.Instrument{in.Name: in}}
	reg := Playbooks()
	reg.Register("probe", func() bt.Strategy { return &probe{} })
	cases := []struct {
		name     string
		from, to time.Time
	}{
		{"probe", start.Add(5 * 24 * time.Hour), start.Add(time.Duration(days)*24*time.Hour - 2*time.Hour)},
		{"moving_average", start.Add(5 * 24 * time.Hour), start.Add(time.Duration(days)*24*time.Hour - 2*time.Hour)},
		{"big_trend", start.Add(12 * 24 * time.Hour), start.Add(time.Duration(days)*24*time.Hour - 2*time.Hour)},
		{"breakout_retest", start.Add(5 * 24 * time.Hour), start.Add(time.Duration(days)*24*time.Hour - 2*time.Hour)},
		{"dip_fade_m1", start.Add(24 * time.Hour), start.Add(8 * 24 * time.Hour)},
	}
	traded := 0
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := func() bt.Config {
				s, err := reg.New(c.name)
				if err != nil {
					t.Fatal(err)
				}
				return bt.Config{Strategy: s, Instrument: in.Name, Data: data, From: c.from, To: c.to, Balance: 10000, Risk: 1, Leverage: 500, Cache: "off"}
			}
			ctx := context.Background()
			run, err := bt.Run(ctx, cfg())
			if err != nil {
				t.Fatal(err)
			}
			if len(run.Trades) > 0 {
				traded++
			}
			for _, step := range []bool{false, true} {
				rep, err := Replay(ctx, ReplayConfig{Config: cfg(), Stepwise: step})
				if err != nil {
					t.Fatal(err)
				}
				if d := sameRun(run, rep); d != "" {
					t.Fatalf("stepwise=%v: %s", step, d)
				}
			}
			// The stored history reads back the same numbers.
			st := NewStore(t.TempDir())
			if err := st.Create(State{ID: "a", Mode: ModeCandle, Currency: "USD", Leverage: 500, Balance: 10000}, false); err != nil {
				t.Fatal(err)
			}
			if err := Append(st, "a", FileTrades, TradesOf(run)...); err != nil {
				t.Fatal(err)
			}
			back, err := Read[broker.Trade](st, "a", FileTrades)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(back, TradesOf(run)) && !(len(back) == 0 && len(run.Trades) == 0) {
				t.Errorf("trades.jsonl round trip differs")
			}
			t.Logf("%s: %d trades, %d missed, net %.2f", c.name, len(run.Trades), len(run.Missed), run.Stats.NetProfit)
		})
	}
	if traded < 3 {
		t.Errorf("only %d playbooks traded: the check proves too little", traded)
	}
}

// TestReplayRealCandles (opt-in) replays real candles against Run:
//
//	TH_CANDLES=<candles.csv of a san_backtest report (instrument,timeframe,time_utc,...,spread)>
//	TH_BT_CACHE=<san_backtest cache dir> (with TH_BT_INSTRUMENT, default XAUUSD)
//	TH_STEPWISE=1 also replays TH_CANDLES one step candle at a time
//
// Both are read only. A report's candles.csv has one timeframe and the
// spread at the close; the ask side is taken as bid + that spread.
func TestReplayRealCandles(t *testing.T) {
	csvPath, cache := os.Getenv("TH_CANDLES"), os.Getenv("TH_BT_CACHE")
	if csvPath == "" && cache == "" {
		t.Skip("set TH_CANDLES or TH_BT_CACHE to replay real candles")
	}
	ctx := context.Background()
	if csvPath != "" {
		dir := t.TempDir()
		name, tf, n := reportToCSV(t, csvPath, dir)
		in := goldInstrument()
		in.Name = name
		data := &bt.CSV{Dir: dir, Instruments: map[string]bt.Instrument{name: in}}
		cs, _ := data.Candles(ctx, bt.Query{Instrument: name, Timeframe: tf, From: time.Unix(0, 0), To: time.Now()})
		from, to := cs[0].OpenTime.Add(30*bt.TimeframeDuration(tf)), cs[len(cs)-1].CloseTime
		reg := Playbooks()
		reg.Register("probe", func() bt.Strategy { return &probe{} })
		for _, pb := range []string{"probe", "moving_average"} {
			s, _ := reg.New(pb)
			cfg := bt.Config{Strategy: s, Instrument: name, Data: data, From: from, To: to, Balance: 10000, Risk: 1, Leverage: 2000, Cache: "off", Timeframes: []string{tf}}
			run, err := bt.Run(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			s2, _ := reg.New(pb)
			cfg.Strategy = s2
			rep, err := Replay(ctx, ReplayConfig{Config: cfg})
			if err != nil {
				t.Fatal(err)
			}
			if d := sameRun(run, rep); d != "" {
				t.Fatalf("%s: %s", pb, d)
			}
			if os.Getenv("TH_STEPWISE") == "1" { // one Advance per step candle: slow on years of data
				s3, _ := reg.New(pb)
				cfg.Strategy = s3
				rep, err := Replay(ctx, ReplayConfig{Config: cfg, Stepwise: true})
				if err != nil {
					t.Fatal(err)
				}
				if d := sameRun(run, rep); d != "" {
					t.Fatalf("%s stepwise: %s", pb, d)
				}
				t.Logf("%s stepwise: identical too", pb)
			}
			t.Logf("real %s %s %d candles, %s: %d trades, net %.2f, end balance %.2f: identical", name, tf, n, pb, len(run.Trades), run.Stats.NetProfit,
				run.Equity[len(run.Equity)-1].Balance)
		}
	}
	if cache != "" {
		name := os.Getenv("TH_BT_INSTRUMENT")
		if name == "" {
			name = "XAUUSD"
		}
		src := &offlineCache{dir: cache}
		data := bt.NewCache(src, cache)
		probeRun := func(to time.Time) {
			from := to.Add(-60 * 24 * time.Hour)
			src.now = to.Add(time.Hour)
			cfg := bt.Config{Strategy: &probe{}, Instrument: name, Data: data, From: from, To: to, Balance: 10000, Risk: 1, Cache: cache}
			run, err := bt.Run(ctx, cfg)
			if err != nil {
				t.Fatal(err)
			}
			cfg.Strategy = &probe{}
			rep, err := Replay(ctx, ReplayConfig{Config: cfg})
			if err != nil {
				t.Fatal(err)
			}
			if d := sameRun(run, rep); d != "" {
				t.Fatal(d)
			}
			t.Logf("cache %s %s..%s: %d trades identical", name, from.Format(time.DateOnly), to.Format(time.DateOnly), len(run.Trades))
		}
		probeRun(cacheEnd(t, cache, name))
	}
}

// offlineCache lets san_backtest's Cache read its files without any
// network: a range the files do not cover is an error.
type offlineCache struct {
	dir string
	now time.Time
}

func (o *offlineCache) CacheKey() string { return "exness" }
func (o *offlineCache) Now() time.Time   { return o.now }
func (o *offlineCache) Instrument(_ context.Context, name string) (bt.Instrument, error) {
	b, err := os.ReadFile(filepath.Join(o.dir, "exness", name, "instrument.json"))
	if err != nil {
		return bt.Instrument{}, err
	}
	var saved struct{ Instrument bt.Instrument }
	if err := jsonUnmarshal(b, &saved); err != nil {
		return bt.Instrument{}, err
	}
	return saved.Instrument, nil
}
func (o *offlineCache) Candles(context.Context, bt.Query) ([]bt.Candle, error) {
	return nil, fmt.Errorf("offline: the cache does not cover this range")
}
