package sim

import (
	"context"
	"fmt"
	"iter"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/recorder"
)

// Recorded is a san_backtest DataSource over the recorder's files
// (<data>/market/<instrument>/candles/<TF>/...): the bid and ask candles
// it stored (M1, M15 and H1 by default). Instruments come from
// Instruments, else DefaultInstrument.
type Recorded struct {
	Store       *recorder.Store
	Instruments map[string]bt.Instrument
}

// Instrument implements bt.DataSource.
func (r *Recorded) Instrument(_ context.Context, name string) (bt.Instrument, error) {
	if in, ok := r.Instruments[name]; ok {
		return in, nil
	}
	return DefaultInstrument(name)
}

// Candles implements bt.DataSource.
func (r *Recorded) Candles(_ context.Context, q bt.Query) ([]bt.Candle, error) {
	tf := recorder.Timeframe(q.Timeframe)
	d, ok := recorder.Duration(tf)
	if !ok {
		return nil, fmt.Errorf("sim: the recorder does not store %s candles", q.Timeframe)
	}
	var out []bt.Candle
	for c, err := range r.Store.Candles(q.Instrument, tf, q.From, q.To) {
		if err != nil {
			return nil, err
		}
		out = append(out, CandleOf(c, d))
	}
	return out, nil
}

// CandleOf turns a recorded candle into a san_backtest one (a candle
// recorded without an ask side gets ask = bid).
func CandleOf(c recorder.Candle, d time.Duration) bt.Candle {
	ask := c.Ask
	if ask == (recorder.OHLC{}) {
		ask = c.Bid
	}
	return bt.Candle{OpenTime: c.Time, CloseTime: c.Time.Add(d), Open: c.Bid.Open, High: c.Bid.High, Low: c.Bid.Low, Close: c.Bid.Close,
		AskOpen: ask.Open, AskHigh: ask.High, AskLow: ask.Low, AskClose: ask.Close, Volume: c.Volume}
}

// QuoteOf turns a recorded tick into the quote the simulator sees. Its
// time is the arrival time (when this computer had it), never the
// broker's stamp, so a replay sees what a live run would have seen.
func QuoteOf(instrument string, t recorder.Tick) broker.Quote {
	return broker.Quote{Instrument: instrument, Time: t.Arrival, Bid: t.Bid, Ask: t.Ask}
}

// FeedTicks feeds recorded ticks (recorder.Store.Ticks) to a tick
// account, in arrival order, calling each (when not nil) after every
// tick; each may place orders. It stops at the first error.
func FeedTicks(t *TickSim, instrument string, ticks iter.Seq2[recorder.Tick, error], each func(broker.Quote, TickUpdate) error) error {
	for tk, err := range ticks {
		if err != nil {
			return err
		}
		q := QuoteOf(instrument, tk)
		up, err := t.Feed(q)
		if err != nil {
			return err
		}
		if each != nil {
			if err := each(q, up); err != nil {
				return err
			}
		}
	}
	return nil
}
