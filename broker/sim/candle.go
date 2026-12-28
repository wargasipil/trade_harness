package sim

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
)

// CandleSim is a candle-mode account: san_backtest's Live engine run on
// closed candles, behind the broker.Broker interface. Its fills, spread,
// swap, commission, pending orders, sessions and gaps are san_backtest's
// own code, so over a past range it gives exactly san_backtest.Run's
// trades and balance (candle_test.go proves it). Orders come only from
// the playbook: Market, Modify and Close return broker.ErrPlaybookDriven.
type CandleSim struct {
	id  string
	lv  *bt.Live
	cfg bt.LiveConfig
}

var _ broker.Broker = (*CandleSim)(nil)

// NewCandle starts a candle-mode account on a Live (it loads the warm-up
// and catches up from cfg.From to the clock at once).
func NewCandle(ctx context.Context, account string, cfg bt.LiveConfig) (*CandleSim, error) {
	lv, err := bt.NewLive(ctx, cfg)
	if err != nil {
		return nil, err
	}
	return &CandleSim{id: account, lv: lv, cfg: cfg}, nil
}

// Live is the san_backtest engine underneath (Advance, Feed, Step,
// Finish, Result).
func (c *CandleSim) Live() *bt.Live { return c.lv }

// Account implements broker.Broker.
func (c *CandleSim) Account(context.Context) (broker.Account, error) {
	st := c.lv.State()
	a := broker.Account{ID: c.id, Mode: ModeCandle, Currency: orDefault(c.cfg.Currency, bt.DefaultCurrency), Leverage: c.cfg.Leverage,
		Balance: st.Balance, Equity: st.Equity, Margin: st.Margin, Open: len(st.Positions), Time: st.LastClose}
	if a.Leverage == 0 {
		a.Leverage = bt.DefaultLeverage
	}
	a.Free = a.Equity - a.Margin
	if a.Margin > 0 {
		a.MarginLevel = a.Equity * 100 / a.Margin
	}
	return a, nil
}

func orDefault(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// Quote implements broker.Broker: the bid and ask at the close of the
// newest step candle run.
func (c *CandleSim) Quote(_ context.Context, instrument string) (broker.Quote, error) {
	in := c.lv.Instrument()
	if instrument != in.Name {
		return broker.Quote{}, fmt.Errorf("%w: %s", broker.ErrUnknownInstrument, instrument)
	}
	st := c.lv.State()
	if !st.Started {
		return broker.Quote{}, fmt.Errorf("%w: %s", broker.ErrNoQuote, instrument)
	}
	tf := c.lv.Timeframes()[0]
	cs := c.lv.Candles(tf, st.LastClose.Add(-bt.TimeframeDuration(tf)*2))
	for i := len(cs) - 1; i >= 0; i-- {
		if !cs[i].CloseTime.After(st.LastClose) {
			return broker.Quote{Instrument: in.Name, Time: cs[i].CloseTime, Bid: cs[i].Close, Ask: cs[i].AskClose}, nil
		}
	}
	return broker.Quote{}, fmt.Errorf("%w: %s", broker.ErrNoQuote, instrument)
}

// Positions implements broker.Broker. Profit is san_backtest's: floating
// profit after the opening commission and the swap so far.
func (c *CandleSim) Positions(context.Context) ([]broker.Position, error) {
	in := c.lv.Instrument()
	out := []broker.Position{}
	for _, p := range c.lv.State().Positions {
		out = append(out, broker.Position{ID: int64(p.ID), OrderID: int64(p.OrderID), Instrument: in.Name, Side: broker.Side(p.Side), Lots: p.Lots,
			Entry: p.Entry, SL: p.Stop, TP: p.Target, OpenTime: p.OpenTime, Profit: p.Profit, Tag: p.Tag})
	}
	return out, nil
}

// Orders implements broker.Broker: the playbook's pending limit and stop
// orders.
func (c *CandleSim) Orders(context.Context) ([]broker.Order, error) {
	in := c.lv.Instrument()
	out := []broker.Order{}
	for _, o := range c.lv.State().Orders {
		out = append(out, broker.Order{ID: int64(o.ID), Kind: broker.OrderOpen, Type: o.Type, Price: o.Price, Instrument: in.Name, Side: broker.Side(o.Side),
			SL: o.Stop, TP: o.Target, Tag: o.Tag, Placed: o.Placed})
	}
	return out, nil
}

// Market implements broker.Broker: refused, see ErrPlaybookDriven.
func (c *CandleSim) Market(context.Context, broker.MarketOrder) (broker.Order, error) {
	return broker.Order{}, broker.ErrPlaybookDriven
}

// Modify implements broker.Broker: refused, see ErrPlaybookDriven.
func (c *CandleSim) Modify(context.Context, int64, float64, float64) error {
	return broker.ErrPlaybookDriven
}

// Close implements broker.Broker: refused, see ErrPlaybookDriven.
func (c *CandleSim) Close(context.Context, int64, string) error { return broker.ErrPlaybookDriven }

// Trades implements broker.Broker.
func (c *CandleSim) Trades(_ context.Context, from, to time.Time) ([]broker.Trade, error) {
	res := c.lv.Result()
	if res == nil {
		return []broker.Trade{}, nil
	}
	return tradesBetween(TradesOf(res), from, to), nil
}

// Fills implements broker.Broker: an open and a close fill per trade.
func (c *CandleSim) Fills(_ context.Context, from, to time.Time) ([]broker.Fill, error) {
	res := c.lv.Result()
	if res == nil {
		return []broker.Fill{}, nil
	}
	return fillsBetween(FillsOf(res), from, to), nil
}

// TradeOf maps a san_backtest trade to a broker trade (every number as
// san_backtest computed it).
func TradeOf(t bt.Trade) broker.Trade {
	return broker.Trade{PositionID: int64(t.PositionID), OrderID: int64(t.OrderID), Instrument: t.Instrument, Side: broker.Side(t.Side), Lots: t.Lots,
		Entry: t.Entry, Exit: t.Exit, SL: t.Stop, FinalSL: t.FinalStop, TP: t.Target, OpenTime: t.OpenTime, CloseTime: t.CloseTime,
		Gross: t.Gross, Commission: t.Commission, Swap: t.Swap, Net: t.Net, Risk: t.Risk, R: t.R, Reason: t.Reason, Tag: t.Tag, Strategy: t.Strategy}
}

// TradesOf maps a result's trades (close order).
func TradesOf(res *bt.Result) []broker.Trade {
	out := make([]broker.Trade, 0, len(res.Trades))
	for _, t := range res.Trades {
		out = append(out, TradeOf(t))
	}
	return out
}

// FillsOf derives the fills of a result's trades: the open at the entry
// and the close at the exit, the commission split evenly between them.
// Fill ids are 2*position and 2*position+1. san_backtest records no
// rejected fills as fills; its skipped signals are Result.Missed.
func FillsOf(res *bt.Result) []broker.Fill {
	var out []broker.Fill
	for _, t := range res.Trades {
		side := broker.Side(t.Side)
		kind := broker.FillClose
		switch {
		case t.Reason == "stop":
			kind = broker.FillSL
		case t.Reason == "target":
			kind = broker.FillTP
		case t.Reason == "closed at end":
			kind = broker.FillEnd
		}
		reason := ""
		if strings.HasPrefix(t.Reason, "close") {
			reason = t.Reason
		}
		half := t.Commission / 2
		out = append(out,
			broker.Fill{ID: int64(2 * t.PositionID), OrderID: int64(t.OrderID), PositionID: int64(t.PositionID), Kind: broker.FillOpen, Instrument: t.Instrument,
				Side: side, Lots: t.Lots, Price: t.Entry, Requested: t.SignalTime, Time: t.OpenTime, Commission: half},
			broker.Fill{ID: int64(2*t.PositionID + 1), PositionID: int64(t.PositionID), Kind: kind, Instrument: t.Instrument, Side: side.Opposite(),
				Lots: t.Lots, Price: t.Exit, Time: t.CloseTime, Commission: t.Commission - half, Reason: reason})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// ReplayConfig is a candle-mode replay: a san_backtest Config (Strategy,
// Instrument, Data, From, To, Balance, Risk, Costs, MaxOpen...; Walk not
// allowed).
type ReplayConfig struct {
	bt.Config
	// Stepwise runs the replay the way a live account would: the clock
	// moves one step candle at a time and Live.Advance fetches what has
	// closed, instead of one catch-up. Same result, slower; it proves the
	// live path. Local sources only (CSV, recorded): their candles are
	// read once and kept in memory.
	Stepwise bool
}

// Replay runs a playbook over a past range through the candle-mode
// engine (san_backtest Live, ended with Finish, so positions still open
// at To close "closed at end" as Run does). The Result equals
// san_backtest.Run's for the same Config.
func Replay(ctx context.Context, cfg ReplayConfig) (*bt.Result, error) {
	if cfg.To.IsZero() {
		return nil, fmt.Errorf("sim: replay needs an end (To)")
	}
	// Live marks the last step candle (no signal after it) only when its
	// close equals To exactly, while Run takes the last candle closing at
	// or before To. Snapping To down to that close makes both the same.
	asked := cfg.To
	snapped, err := lastClose(ctx, cfg.Config)
	if err != nil {
		return nil, err
	}
	cfg.To = snapped
	res, err := replay(ctx, cfg)
	if res != nil {
		res.Range.RequestedTo = asked
	}
	return res, err
}

// lastClose is the close of the last step candle closing at or before
// cfg.To (cfg.To itself when there is none).
func lastClose(ctx context.Context, cfg bt.Config) (time.Time, error) {
	tfs := cfg.Timeframes
	if len(tfs) == 0 {
		tfs = cfg.Strategy.Timeframes()
	}
	if len(tfs) == 0 {
		return cfg.To, nil
	}
	tf, err := bt.ParseTimeframe(tfs[0])
	if err != nil {
		return cfg.To, nil // Validate reports it
	}
	src := cfg.Data
	if c, ok := src.(bt.Cacheable); ok && !strings.EqualFold(cfg.Cache, "off") {
		dir := cfg.Cache
		if dir == "" {
			dir = bt.DefaultCache
		}
		src = bt.NewCache(c, dir)
	}
	for _, from := range []time.Time{cfg.To.Add(-14 * 24 * time.Hour), cfg.From.Add(-bt.TimeframeDuration(tf))} {
		if from.Before(cfg.From.Add(-bt.TimeframeDuration(tf))) {
			from = cfg.From.Add(-bt.TimeframeDuration(tf))
		}
		cs, err := src.Candles(ctx, bt.Query{Instrument: cfg.Instrument, Timeframe: tf, From: from, To: cfg.To})
		if err != nil {
			return time.Time{}, err
		}
		for i := len(cs) - 1; i >= 0; i-- {
			if !cs[i].CloseTime.After(cfg.To) {
				return cs[i].CloseTime, nil
			}
		}
	}
	return cfg.To, nil
}

func replay(ctx context.Context, cfg ReplayConfig) (*bt.Result, error) {
	lc := bt.LiveConfig{Config: cfg.Config}
	if !cfg.Stepwise {
		end := cfg.To
		lc.Now = func() time.Time { return end.Add(24 * time.Hour) }
		lv, err := bt.NewLive(ctx, lc)
		if err != nil {
			return nil, err
		}
		res := lv.Finish()
		if res == nil {
			return nil, fmt.Errorf("sim: no step candle ran between %s and %s", cfg.From.Format(time.RFC3339), cfg.To.Format(time.RFC3339))
		}
		return res, nil
	}
	if _, ok := cfg.Data.(bt.Cacheable); ok {
		return nil, fmt.Errorf("sim: stepwise replay is for local sources only")
	}
	tfs := cfg.Timeframes
	if len(tfs) == 0 {
		tfs = cfg.Strategy.Timeframes()
	}
	step := bt.TimeframeDuration(tfs[0])
	clock := cfg.From
	var mu sync.Mutex
	lc.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	lc.Data = &memSource{src: cfg.Data, to: cfg.To, now: lc.Now}
	lc.Grace = time.Nanosecond // local data is complete: never wait for a late candle
	lv, err := bt.NewLive(ctx, lc)
	if err != nil {
		return nil, err
	}
	for {
		mu.Lock()
		clock = clock.Add(step)
		now := clock
		mu.Unlock()
		if _, err := lv.Advance(ctx); err != nil {
			if err == bt.ErrLiveDone {
				break
			}
			return nil, err
		}
		if lv.State().Done || now.After(cfg.To) {
			break
		}
	}
	res := lv.Finish()
	if res == nil {
		return nil, fmt.Errorf("sim: no step candle ran between %s and %s", cfg.From.Format(time.RFC3339), cfg.To.Format(time.RFC3339))
	}
	return res, nil
}

// memSource reads each timeframe of a local source once and answers from
// memory (a stepwise replay asks for every step).
type memSource struct {
	src bt.DataSource
	to  time.Time
	now func() time.Time // only candles closed by now exist, as at a broker
	mu  sync.Mutex
	got map[string][]bt.Candle
}

func (m *memSource) Instrument(ctx context.Context, name string) (bt.Instrument, error) {
	return m.src.Instrument(ctx, name)
}

func (m *memSource) Candles(ctx context.Context, q bt.Query) ([]bt.Candle, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	key := q.Instrument + "|" + q.Timeframe
	if m.got == nil {
		m.got = map[string][]bt.Candle{}
	}
	all, ok := m.got[key]
	if !ok {
		var err error
		all, err = m.src.Candles(ctx, bt.Query{Instrument: q.Instrument, Timeframe: q.Timeframe, From: time.Unix(0, 0).UTC(), To: m.to.Add(366 * 24 * time.Hour)})
		if err != nil {
			return nil, err
		}
		m.got[key] = all
	}
	i := sort.Search(len(all), func(k int) bool { return !all[k].OpenTime.Before(q.From) })
	now := m.now()
	var out []bt.Candle
	for _, c := range all[i:] {
		if !c.OpenTime.Before(q.To) || c.CloseTime.After(now) {
			break
		}
		out = append(out, c)
	}
	return out, nil
}
