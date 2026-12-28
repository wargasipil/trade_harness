package risk

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/wargasipil/trade_harness/broker"
)

// ErrReadOnly is what a Snapshot answers to an order.
var ErrReadOnly = errors.New("risk: snapshot broker is read-only")

// Snapshot is a read-only broker made of fixed values: the account, the
// quotes and the open positions at one moment. A dry run (Guarded.Check,
// `risk check --file`) judges a proposal against it; it takes no orders.
type Snapshot struct {
	Acct    broker.Account    `json:"account"`
	Quotes  []broker.Quote    `json:"quotes"`
	Open    []broker.Position `json:"positions,omitempty"`
	Pending []broker.Order    `json:"orders,omitempty"`
	Closed  []broker.Trade    `json:"trades,omitempty"` // closed trades (session stop, realised day loss)
}

var _ broker.Broker = (*Snapshot)(nil)

// Account implements broker.Broker.
func (s *Snapshot) Account(context.Context) (broker.Account, error) { return s.Acct, nil }

// Quote implements broker.Broker.
func (s *Snapshot) Quote(_ context.Context, in string) (broker.Quote, error) {
	for _, q := range s.Quotes {
		if q.Instrument == in {
			return q, nil
		}
	}
	return broker.Quote{}, fmt.Errorf("%w: %s", broker.ErrNoQuote, in)
}

// Positions implements broker.Broker.
func (s *Snapshot) Positions(context.Context) ([]broker.Position, error) {
	return append([]broker.Position(nil), s.Open...), nil
}

// Orders implements broker.Broker.
func (s *Snapshot) Orders(context.Context) ([]broker.Order, error) {
	return append([]broker.Order(nil), s.Pending...), nil
}

// Market implements broker.Broker: always ErrReadOnly.
func (s *Snapshot) Market(context.Context, broker.MarketOrder) (broker.Order, error) {
	return broker.Order{}, ErrReadOnly
}

// Modify implements broker.Broker: always ErrReadOnly.
func (s *Snapshot) Modify(context.Context, int64, float64, float64) error { return ErrReadOnly }

// Close implements broker.Broker: always ErrReadOnly.
func (s *Snapshot) Close(context.Context, int64, string) error { return ErrReadOnly }

// Trades implements broker.Broker.
func (s *Snapshot) Trades(_ context.Context, from, to time.Time) ([]broker.Trade, error) {
	var out []broker.Trade
	for _, t := range s.Closed {
		if (from.IsZero() || !t.CloseTime.Before(from)) && (to.IsZero() || t.CloseTime.Before(to)) {
			out = append(out, t)
		}
	}
	return out, nil
}

// Fills implements broker.Broker (a snapshot has none).
func (s *Snapshot) Fills(context.Context, time.Time, time.Time) ([]broker.Fill, error) {
	return nil, nil
}

// CheckFile is the file `risk check --file` reads: the proposal, and,
// unless --account names a simulated account, the market and account to
// judge it against. Now defaults to the newest quote's time.
type CheckFile struct {
	Proposal Proposal  `json:"proposal"`
	Now      time.Time `json:"now,omitzero"`
	Snapshot
}
