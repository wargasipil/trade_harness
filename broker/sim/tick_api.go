package sim

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/wargasipil/trade_harness/broker"
)

// Account implements broker.Broker.
func (t *TickSim) Account(context.Context) (broker.Account, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	a := broker.Account{ID: t.cfg.Account, Mode: ModeTick, Currency: t.cfg.Currency, Leverage: t.cfg.Leverage, Balance: t.st.Balance,
		Equity: t.equity(), Margin: t.margin(), Open: len(t.st.Positions), Time: t.st.Last, StoppedOut: t.st.StoppedOut}
	a.Free = a.Equity - a.Margin
	if a.Margin > 0 {
		a.MarginLevel = a.Equity * 100 / a.Margin
	}
	return a, nil
}

// Quote implements broker.Broker.
func (t *TickSim) Quote(_ context.Context, instrument string) (broker.Quote, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.insts[instrument]; !ok {
		return broker.Quote{}, fmt.Errorf("%w: %s", broker.ErrUnknownInstrument, instrument)
	}
	q, ok := t.st.Quotes[instrument]
	if !ok {
		return broker.Quote{}, fmt.Errorf("%w: %s", broker.ErrNoQuote, instrument)
	}
	return q, nil
}

// Positions implements broker.Broker.
func (t *TickSim) Positions(context.Context) ([]broker.Position, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]broker.Position, 0, len(t.st.Positions))
	for _, p := range t.st.Positions {
		bp := p.Position
		bp.Profit = t.floating(p)
		out = append(out, bp)
	}
	return out, nil
}

// Orders implements broker.Broker.
func (t *TickSim) Orders(context.Context) ([]broker.Order, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]broker.Order{}, t.st.Orders...), nil
}

// Market implements broker.Broker. The order fills on the first tick at
// or after now + Latency (now = the newest tick's time); with
// LatencyNone it fills at once on the newest tick. Lots, levels (against
// the newest quote), the market hours and the free margin are checked
// now, and again at the fill.
func (t *TickSim) Market(_ context.Context, mo broker.MarketOrder) (broker.Order, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	in, ok := t.insts[mo.Instrument]
	if !ok {
		return broker.Order{}, fmt.Errorf("%w: %s", broker.ErrUnknownInstrument, mo.Instrument)
	}
	if mo.Side != broker.Buy && mo.Side != broker.Sell {
		return broker.Order{}, fmt.Errorf("sim: side %q (buy or sell)", mo.Side)
	}
	if !validLots(in, mo.Lots) {
		return broker.Order{}, fmt.Errorf("%w: %v (min %v, max %v, step %v)", broker.ErrInvalidLots, mo.Lots, in.LotMin, in.LotMax, in.LotStep)
	}
	q, ok := t.st.Quotes[mo.Instrument]
	if !ok {
		return broker.Order{}, fmt.Errorf("%w: %s", broker.ErrNoQuote, mo.Instrument)
	}
	if t.st.Balance <= 0 {
		return broker.Order{}, broker.ErrStoppedOut
	}
	if !in.Open(q.Time) {
		return broker.Order{}, broker.ErrMarketClosed
	}
	if !levelsOK(mo.Side, mo.SL, mo.TP, q) {
		return broker.Order{}, fmt.Errorf("%w: %s sl %v tp %v at bid %v ask %v", broker.ErrInvalidLevels, mo.Side, mo.SL, mo.TP, q.Bid, q.Ask)
	}
	px := q.Ask
	if mo.Side == broker.Sell {
		px = q.Bid
	}
	if marginFor(in, t.cfg.Currency, mo.Lots, px, t.cfg.Leverage) > t.equity()-t.margin()+1e-9 {
		return broker.Order{}, broker.ErrMargin
	}
	o := broker.Order{ID: t.newID(), Kind: broker.OrderOpen, Type: "market", Instrument: mo.Instrument, Side: mo.Side, Lots: mo.Lots, SL: mo.SL, TP: mo.TP,
		Tag: mo.Tag, Placed: q.Time, FillAfter: q.Time.Add(max(t.cfg.Latency, 0))}
	if t.cfg.Latency == LatencyNone {
		return o, t.open(in, o, q)
	}
	t.st.Orders = append(t.st.Orders, o)
	return o, nil
}

// Modify implements broker.Broker. It takes effect at once (the round
// trip of a modification is not modelled); the new levels are checked
// against the newest quote.
func (t *TickSim) Modify(_ context.Context, id int64, sl, tp float64) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, p := range t.st.Positions {
		if p.ID != id {
			continue
		}
		if !levelsOK(p.Side, sl, tp, t.st.Quotes[p.Instrument]) {
			return fmt.Errorf("%w: position %d sl %v tp %v", broker.ErrInvalidLevels, id, sl, tp)
		}
		t.st.Positions[i].SL, t.st.Positions[i].TP = sl, tp
		return nil
	}
	return fmt.Errorf("%w: %d", broker.ErrUnknownPosition, id)
}

// Close implements broker.Broker: a close request that fills like a
// market order, after the latency, with slippage. A stop-loss or
// take-profit reached first wins.
func (t *TickSim) Close(_ context.Context, id int64, reason string) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, p := range t.st.Positions {
		if p.ID != id {
			continue
		}
		if p.Closing {
			return nil
		}
		q := t.st.Quotes[p.Instrument]
		o := broker.Order{ID: t.newID(), Kind: broker.OrderClose, Type: "market", Instrument: p.Instrument, Side: p.Side.Opposite(), Lots: p.Lots,
			Position: id, Reason: reason, Placed: q.Time, FillAfter: q.Time.Add(max(t.cfg.Latency, 0))}
		if t.cfg.Latency == LatencyNone {
			return t.close(t.insts[p.Instrument], id, q, broker.FillClose, reason, o.ID, t.cfg.Slippage.amount(t.vols[p.Instrument]), q.Time)
		}
		t.st.Positions[i].Closing = true
		t.st.Orders = append(t.st.Orders, o)
		return nil
	}
	return fmt.Errorf("%w: %d", broker.ErrUnknownPosition, id)
}

// Trades implements broker.Broker.
func (t *TickSim) Trades(_ context.Context, from, to time.Time) ([]broker.Trade, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return tradesBetween(t.hist.Trades, from, to), nil
}

// Fills implements broker.Broker.
func (t *TickSim) Fills(_ context.Context, from, to time.Time) ([]broker.Fill, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return fillsBetween(t.hist.Fills, from, to), nil
}

func inRange(x, from, to time.Time) bool {
	return (from.IsZero() || !x.Before(from)) && (to.IsZero() || x.Before(to))
}

func tradesBetween(all []broker.Trade, from, to time.Time) []broker.Trade {
	out := []broker.Trade{}
	for _, x := range all {
		if inRange(x.CloseTime, from, to) {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CloseTime.Before(out[j].CloseTime) })
	return out
}

func fillsBetween(all []broker.Fill, from, to time.Time) []broker.Fill {
	out := []broker.Fill{}
	for _, x := range all {
		if inRange(x.Time, from, to) {
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Time.Before(out[j].Time) })
	return out
}

// Account modes.
const (
	ModeCandle = "candle"
	ModeTick   = "tick"
)
