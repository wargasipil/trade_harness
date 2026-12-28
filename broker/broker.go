// Package broker is the one interface the fast loop, the agent tools and
// the UI use to see an account and act on it. It is broker-neutral: the
// simulator (package broker/sim) is the only implementation today, and an
// MT5 or Exness implementation can come later behind the same methods.
//
// Nothing in this package talks to a real broker.
package broker

import (
	"context"
	"errors"
	"time"
)

// Side is the direction of a position or of a fill.
type Side string

const (
	Buy  Side = "buy"
	Sell Side = "sell"
)

// Opposite is the other side (a long closes with a sell).
func (s Side) Opposite() Side {
	if s == Buy {
		return Sell
	}
	return Buy
}

// Broker is an account at a broker (or a simulated one).
//
// Prices are in the instrument's quote currency, money in the account
// currency, lots in the instrument's lots. Ids are unique per account.
type Broker interface {
	// Account is the balance, equity and margin now.
	Account(ctx context.Context) (Account, error)
	// Quote is the newest bid and ask of an instrument.
	Quote(ctx context.Context, instrument string) (Quote, error)
	// Positions are the open positions, oldest first.
	Positions(ctx context.Context) ([]Position, error)
	// Orders are the requests sent but not filled yet (a market order
	// waiting out the latency, a close on its way), oldest first.
	Orders(ctx context.Context) ([]Order, error)
	// Market sends a market order. It returns the request as accepted;
	// the fill comes later (see Fills). A request the broker refuses at
	// once returns one of the errors below.
	Market(ctx context.Context, o MarketOrder) (Order, error)
	// Modify sets a position's stop-loss and take-profit (0 = none).
	Modify(ctx context.Context, position int64, sl, tp float64) error
	// Close sends a request to close a position at the market.
	Close(ctx context.Context, position int64, reason string) error
	// Trades are the closed trades whose close time is in [from, to),
	// oldest first. Zero times mean no bound.
	Trades(ctx context.Context, from, to time.Time) ([]Trade, error)
	// Fills are the executions (opens, closes, stops, targets, stop-outs,
	// rejections) whose time is in [from, to), oldest first.
	Fills(ctx context.Context, from, to time.Time) ([]Fill, error)
}

// Account is an account's state at Time.
type Account struct {
	ID       string  `json:"id"`
	Mode     string  `json:"mode"` // "candle" or "tick" for the simulator
	Currency string  `json:"currency"`
	Leverage int     `json:"leverage"`
	Balance  float64 `json:"balance"`
	Equity   float64 `json:"equity"` // balance + floating profit (swap included)
	Margin   float64 `json:"margin"` // used by open positions
	Free     float64 `json:"free_margin"`
	// MarginLevel is equity / margin in percent; 0 when no margin is used.
	MarginLevel float64   `json:"margin_level"`
	Open        int       `json:"open"`
	Time        time.Time `json:"time"`
	StoppedOut  bool      `json:"stopped_out,omitempty"`
}

// Quote is a bid and an ask at a time.
type Quote struct {
	Instrument string    `json:"instrument"`
	Time       time.Time `json:"time"`
	Bid        float64   `json:"bid"`
	Ask        float64   `json:"ask"`
}

// Spread is ask - bid.
func (q Quote) Spread() float64 { return q.Ask - q.Bid }

// Mid is (bid + ask) / 2.
func (q Quote) Mid() float64 { return (q.Bid + q.Ask) / 2 }

// Position is an open position.
type Position struct {
	ID         int64     `json:"id"`
	OrderID    int64     `json:"order_id,omitempty"`
	Instrument string    `json:"instrument"`
	Side       Side      `json:"side"`
	Lots       float64   `json:"lots"`
	Entry      float64   `json:"entry"`
	SL         float64   `json:"sl"` // 0 = none
	TP         float64   `json:"tp"` // 0 = none
	OpenTime   time.Time `json:"open_time"`
	Commission float64   `json:"commission"` // paid so far, positive
	Swap       float64   `json:"swap"`       // so far, negative = paid
	// Profit is the floating profit at the last quote, swap included,
	// commission not.
	Profit float64 `json:"profit"`
	Margin float64 `json:"margin"`
	Tag    string  `json:"tag,omitempty"`
}

// MarketOrder asks to open a position at the market.
type MarketOrder struct {
	Instrument string  `json:"instrument"`
	Side       Side    `json:"side"`
	Lots       float64 `json:"lots"`
	SL         float64 `json:"sl"` // 0 = none (the risk engine requires one; the broker does not)
	TP         float64 `json:"tp"` // 0 = none
	Tag        string  `json:"tag,omitempty"`
}

// Order kinds.
const (
	OrderOpen  = "open"
	OrderClose = "close"
)

// Order is a request on its way: sent, not filled yet.
type Order struct {
	ID   int64  `json:"id"`
	Kind string `json:"kind"` // OrderOpen or OrderClose
	// Type is "market" for the requests above; a candle-mode playbook's
	// pending orders are "limit" or "stop" with their trigger Price.
	Type       string    `json:"type"`
	Price      float64   `json:"price,omitempty"`
	Instrument string    `json:"instrument"`
	Side       Side      `json:"side"` // the side the fill trades on
	Lots       float64   `json:"lots"`
	SL         float64   `json:"sl,omitempty"`
	TP         float64   `json:"tp,omitempty"`
	Position   int64     `json:"position,omitempty"` // for OrderClose
	Reason     string    `json:"reason,omitempty"`   // for OrderClose
	Tag        string    `json:"tag,omitempty"`
	Placed     time.Time `json:"placed"`
	// FillAfter is the earliest time it can fill (Placed + latency).
	FillAfter time.Time `json:"fill_after"`
}

// Fill kinds.
const (
	FillOpen     = "open"     // a market order opened a position
	FillClose    = "close"    // a close request
	FillSL       = "sl"       // the stop-loss
	FillTP       = "tp"       // the take-profit
	FillStopOut  = "stop_out" // the broker closed it: margin level at the stop-out level
	FillEnd      = "end"      // closed when a replay ended
	FillRejected = "rejected" // the order was refused at the fill (Reason says why)
)

// Fill is one execution, or a refusal at the moment of the fill.
type Fill struct {
	ID         int64     `json:"id"`
	OrderID    int64     `json:"order_id,omitempty"`
	PositionID int64     `json:"position_id,omitempty"`
	Kind       string    `json:"kind"`
	Instrument string    `json:"instrument"`
	Side       Side      `json:"side"` // the side this fill traded on
	Lots       float64   `json:"lots"`
	Price      float64   `json:"price"` // 0 for a rejection
	Bid        float64   `json:"bid"`   // the quote it filled on
	Ask        float64   `json:"ask"`
	Slippage   float64   `json:"slippage"` // price moved against the trader (>= 0)
	Requested  time.Time `json:"requested,omitempty"`
	Time       time.Time `json:"time"`
	Commission float64   `json:"commission"` // this side's, positive
	Reason     string    `json:"reason,omitempty"`
}

// Trade is a closed position.
type Trade struct {
	PositionID int64     `json:"position_id"`
	OrderID    int64     `json:"order_id,omitempty"`
	Instrument string    `json:"instrument"`
	Side       Side      `json:"side"`
	Lots       float64   `json:"lots"`
	Entry      float64   `json:"entry"`
	Exit       float64   `json:"exit"`
	SL         float64   `json:"sl"`       // the stop it opened with
	FinalSL    float64   `json:"final_sl"` // after modifications
	TP         float64   `json:"tp"`
	OpenTime   time.Time `json:"open_time"`
	CloseTime  time.Time `json:"close_time"`
	Gross      float64   `json:"gross"`
	Commission float64   `json:"commission"` // both sides, positive
	Swap       float64   `json:"swap"`       // negative = paid
	Net        float64   `json:"net"`        // Gross - Commission + Swap
	Risk       float64   `json:"risk,omitempty"`
	R          float64   `json:"r,omitempty"`
	Reason     string    `json:"reason"` // a Fill kind, or the playbook's reason in candle mode
	Tag        string    `json:"tag,omitempty"`
	Strategy   string    `json:"strategy,omitempty"`
}

// Errors a Broker returns. Wrap them with fmt.Errorf("...: %w", err);
// callers test with errors.Is.
var (
	ErrNoQuote           = errors.New("broker: no quote yet for this instrument")
	ErrUnknownInstrument = errors.New("broker: unknown instrument")
	ErrMarketClosed      = errors.New("broker: market closed")
	ErrInvalidLots       = errors.New("broker: invalid lots")
	ErrInvalidLevels     = errors.New("broker: invalid stop-loss or take-profit")
	ErrMargin            = errors.New("broker: not enough free margin")
	ErrUnknownPosition   = errors.New("broker: no such open position")
	ErrStoppedOut        = errors.New("broker: account stopped out")
	// ErrPlaybookDriven: a candle-mode account's orders come only from
	// its playbook (a san_backtest Strategy), so its results stay
	// identical to san_backtest.Run.
	ErrPlaybookDriven = errors.New("broker: candle mode takes orders from its playbook only")
)
