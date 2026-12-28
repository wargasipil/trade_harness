package recorder

import (
	"context"
	"strings"
	"time"

	backtest "github.com/wargasipil/san_backtest"
	exness "github.com/wargasipil/san_exness"
)

// Source is the read-only part of the Exness client the recorder uses.
// FromClient adapts a *san_exness.Client; tests may pass their own.
type Source interface {
	Instrument(ctx context.Context, name string) (exness.InstrumentCondition, error)
	Candles(ctx context.Context, q exness.CandleQuery) ([]exness.Candle, error)
	Ticks(ctx context.Context) (TickStream, error)
}

// TickStream is one ticks connection (san_exness's *Stream).
type TickStream interface {
	Subscribe(ctx context.Context, id string, sub exness.Subscription) error
	Next(ctx context.Context) (exness.Message, error)
	Close() error
}

// FromClient is a Source over a san_exness client.
func FromClient(c *exness.Client) Source { return clientSource{c} }

type clientSource struct{ c *exness.Client }

func (s clientSource) Instrument(ctx context.Context, name string) (exness.InstrumentCondition, error) {
	return s.c.Instrument(ctx, name)
}

func (s clientSource) Candles(ctx context.Context, q exness.CandleQuery) ([]exness.Candle, error) {
	return s.c.Candles(ctx, q)
}

func (s clientSource) Ticks(ctx context.Context) (TickStream, error) {
	st, err := s.c.Ticks(ctx)
	if err != nil {
		return nil, err
	}
	return st, nil
}

// Hours says when an instrument trades, from its Exness trade sessions
// (read with san_backtest.FromExness). With no sessions, or sessions that
// could not be read, the market counts as always open.
type Hours struct {
	sessions []backtest.WeekRange
	note     string
}

// HoursFrom reads the trade sessions of an instrument's conditions.
func HoursFrom(c exness.InstrumentCondition) Hours {
	// FromExness also checks lot and contract fields the recorder does not
	// need: fill neutral values where they are missing so the sessions are
	// read either way.
	if c.ContractSize == "" {
		c.ContractSize = "1"
	}
	if c.VolumeMin == "" {
		c.VolumeMin = "0.01"
	}
	if c.VolumeMax == "" {
		c.VolumeMax = "1"
	}
	if c.QuoteCurrency == "" {
		c.QuoteCurrency = "USD"
	}
	in, _ := backtest.FromExness(c)
	h := Hours{sessions: in.Sessions}
	for _, n := range in.Notes {
		if strings.Contains(n, "session") {
			h.note = n
		}
	}
	return h
}

// Known says whether any trade session limits the hours.
func (h Hours) Known() bool { return len(h.sessions) > 0 }

// Open says whether the market is open at t.
func (h Hours) Open(t time.Time) bool {
	return backtest.Instrument{Sessions: h.sessions}.Open(t)
}

// OpenDuration is how long the market was open within [from, to). It
// looks at each clock minute once, which is exact because Exness sessions
// start and end on whole minutes.
func (h Hours) OpenDuration(from, to time.Time) time.Duration {
	if !to.After(from) {
		return 0
	}
	if !h.Known() {
		return to.Sub(from)
	}
	var open time.Duration
	for t := from; t.Before(to); {
		next := t.Truncate(time.Minute).Add(time.Minute)
		if next.After(to) {
			next = to
		}
		if h.Open(t) {
			open += next.Sub(t)
		}
		t = next
	}
	return open
}

// NextOpen is the first minute at or after t when the market is open,
// at most eight days ahead (t itself when it is open or hours are unknown).
func (h Hours) NextOpen(t time.Time) time.Time {
	if !h.Known() || h.Open(t) {
		return t
	}
	m := t.Truncate(time.Minute).Add(time.Minute)
	for end := t.Add(8 * 24 * time.Hour); m.Before(end); m = m.Add(time.Minute) {
		if h.Open(m) {
			return m
		}
	}
	return t.Add(8 * 24 * time.Hour)
}
