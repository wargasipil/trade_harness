package sim

import (
	"fmt"
	"math"
	"sync"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
)

// TickConfig is a tick-mode account's settings.
type TickConfig struct {
	Account  string
	Currency string  // default "USD"
	Balance  float64 // starting balance when State is nil, default 1000
	Leverage int     // default 200
	// Instruments are the conditions of every instrument the account
	// trades (contract size, digits, lots, commission, swap, sessions).
	Instruments []bt.Instrument
	// Costs overrides the instruments' commission (per lot per side) and
	// swap (money per lot per night); Spread and Slippage are ignored in
	// tick mode (the ticks carry the spread; see Slippage).
	Costs bt.Costs
	// Latency from sending an order (Market, Close) to the earliest tick
	// it can fill on. 0 = DefaultLatency (300 ms); LatencyNone = fill on
	// the tick the order was sent at.
	Latency  time.Duration
	Slippage Slippage
	// StopOut is the margin level (equity / margin, percent) at or below
	// which the broker closes positions, the biggest loser first, until
	// it is above again. 0 = Exness Standard's 0% (equity at zero).
	StopOut float64
	// Journal, when set, receives every fill and trade as it happens
	// (Store.Journal writes them to the account's JSONL files).
	Journal Journal
	// State restores an account saved with TickSim.State.
	State *TickState
	// History restores the fills and trades shown by Trades and Fills.
	History History
}

// Journal records fills and trades as they happen.
type Journal interface {
	Fill(broker.Fill) error
	Trade(broker.Trade) error
}

// History is an account's past fills and trades.
type History struct {
	Fills  []broker.Fill
	Trades []broker.Trade
}

// TickState is a tick-mode account's state, saved in account.json.
type TickState struct {
	Balance    float64                 `json:"balance"`
	NextID     int64                   `json:"next_id"`
	Last       time.Time               `json:"last"`
	StoppedOut bool                    `json:"stopped_out,omitempty"`
	Positions  []PosState              `json:"positions"`
	Orders     []broker.Order          `json:"orders"`
	Quotes     map[string]broker.Quote `json:"quotes"`
}

// PosState is an open position with what the simulator needs to go on.
type PosState struct {
	broker.Position
	InitSL   float64   `json:"init_sl"`
	Risk     float64   `json:"risk"`
	LastRoll time.Time `json:"last_roll"`
	Closing  bool      `json:"closing,omitempty"` // a close request is on its way
}

// TickUpdate is what one Feed did.
type TickUpdate struct {
	Fills  []broker.Fill
	Trades []broker.Trade
}

// TickSim is a tick-mode simulated account. It is safe for concurrent use.
type TickSim struct {
	mu    sync.Mutex
	cfg   TickConfig
	insts map[string]bt.Instrument
	st    TickState
	vols  map[string]*vol
	hist  History
	up    *TickUpdate // collects the current Feed's fills and trades
}

var _ broker.Broker = (*TickSim)(nil)

// NewTick makes a tick-mode account.
func NewTick(cfg TickConfig) (*TickSim, error) {
	if cfg.Currency == "" {
		cfg.Currency = "USD"
	}
	if cfg.Balance == 0 {
		cfg.Balance = 1000
	}
	if cfg.Leverage == 0 {
		cfg.Leverage = 200
	}
	if cfg.Latency == 0 {
		cfg.Latency = DefaultLatency
	}
	if cfg.Balance < 0 || cfg.Leverage < 0 || cfg.StopOut < 0 || cfg.Slippage.Fixed < 0 || cfg.Slippage.VolFactor < 0 || cfg.Latency < LatencyNone {
		return nil, fmt.Errorf("sim: negative balance, leverage, stop-out, slippage or latency")
	}
	if len(cfg.Instruments) == 0 {
		return nil, fmt.Errorf("sim: a tick account needs at least one instrument")
	}
	t := &TickSim{cfg: cfg, insts: map[string]bt.Instrument{}, vols: map[string]*vol{}}
	for _, in := range cfg.Instruments {
		if err := checkCurrency(in, cfg.Currency); err != nil {
			return nil, err
		}
		if in.ContractSize <= 0 || in.LotStep <= 0 || in.LotMin <= 0 {
			return nil, fmt.Errorf("sim: instrument %s: contract size, lot min and lot step are required", in.Name)
		}
		if cfg.Costs.Commission != nil {
			in.Commission, in.CommissionCurrency = *cfg.Costs.Commission, cfg.Currency
		}
		t.insts[in.Name] = in
	}
	if cfg.State != nil {
		t.st = *cfg.State
		t.st.Positions = append([]PosState(nil), cfg.State.Positions...)
		t.st.Orders = append([]broker.Order(nil), cfg.State.Orders...)
	} else {
		t.st = TickState{Balance: cfg.Balance}
	}
	if t.st.Quotes == nil {
		t.st.Quotes = map[string]broker.Quote{}
	} else {
		q := map[string]broker.Quote{}
		for k, v := range t.st.Quotes {
			q[k] = v
		}
		t.st.Quotes = q
	}
	t.hist = History{Fills: append([]broker.Fill(nil), cfg.History.Fills...), Trades: append([]broker.Trade(nil), cfg.History.Trades...)}
	return t, nil
}

// State is the account's state now, for saving.
func (t *TickSim) State() TickState {
	t.mu.Lock()
	defer t.mu.Unlock()
	st := t.st
	st.Positions = append([]PosState(nil), t.st.Positions...)
	st.Orders = append([]broker.Order(nil), t.st.Orders...)
	st.Quotes = map[string]broker.Quote{}
	for k, v := range t.st.Quotes {
		st.Quotes[k] = v
	}
	return st
}

// Config is the account's settings (defaults filled).
func (t *TickSim) Config() TickConfig { return t.cfg }

func (t *TickSim) newID() int64 {
	t.st.NextID++
	return t.st.NextID
}

// Feed gives the account the next tick of one instrument (ticks must come
// in time order; replays use the recorder's arrival time). On it, in this
// order: swap for every rollover passed, the stop-losses and
// take-profits of that instrument's positions (stop first), the orders
// whose latency has passed, then the stop-out check.
func (t *TickSim) Feed(q broker.Quote) (TickUpdate, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	in, ok := t.insts[q.Instrument]
	if !ok {
		return TickUpdate{}, fmt.Errorf("%w: %s", broker.ErrUnknownInstrument, q.Instrument)
	}
	if math.IsNaN(q.Bid) || math.IsNaN(q.Ask) || q.Bid <= 0 || q.Ask < q.Bid {
		return TickUpdate{}, fmt.Errorf("sim: bad tick %s %s bid %v ask %v", q.Instrument, q.Time.Format(time.RFC3339Nano), q.Bid, q.Ask)
	}
	q.Time = q.Time.UTC()
	if q.Time.Before(t.st.Last) {
		return TickUpdate{}, fmt.Errorf("sim: tick %s at %s is older than the last one (%s)", q.Instrument, q.Time.Format(time.RFC3339Nano), t.st.Last.Format(time.RFC3339Nano))
	}
	up := &TickUpdate{}
	t.up = up
	defer func() { t.up = nil }()

	t.st.Last = q.Time
	t.st.Quotes[q.Instrument] = q
	v := t.vols[q.Instrument]
	if v == nil {
		v = &vol{}
		t.vols[q.Instrument] = v
	}
	v.add(q.Mid(), t.cfg.Slippage.VolTicks)

	for i := range t.st.Positions {
		t.swap(&t.st.Positions[i], q.Time)
	}
	var err error
	// Stop-losses and take-profits first: a stop hit on this tick wins
	// over a close request that arrives on the same tick.
	for _, p := range append([]PosState(nil), t.st.Positions...) {
		if p.Instrument != q.Instrument {
			continue
		}
		if e := t.exit(in, p, q); e != nil && err == nil {
			err = e
		}
	}
	if e := t.dueOrders(in, q); e != nil && err == nil {
		err = e
	}
	if e := t.stopOut(); e != nil && err == nil {
		err = e
	}
	return *up, err
}

// exit closes p on q when its stop-loss or take-profit is reached. A long
// exits on the bid, a short on the ask; a tick past the level (a gap)
// fills at the tick's price, not at the level.
func (t *TickSim) exit(in bt.Instrument, p PosState, q broker.Quote) error {
	px := q.Bid
	if p.Side == broker.Sell {
		px = q.Ask
	}
	slip := t.cfg.Slippage.amount(t.vols[q.Instrument])
	switch {
	case p.SL > 0 && ((p.Side == broker.Buy && px <= p.SL) || (p.Side == broker.Sell && px >= p.SL)):
		return t.close(in, p.ID, q, broker.FillSL, "stop-loss", 0, slip, time.Time{})
	case p.TP > 0 && ((p.Side == broker.Buy && px >= p.TP) || (p.Side == broker.Sell && px <= p.TP)):
		return t.close(in, p.ID, q, broker.FillTP, "take-profit", 0, 0, time.Time{})
	}
	return nil
}

// dueOrders fills the orders of q's instrument whose latency has passed,
// oldest first.
func (t *TickSim) dueOrders(in bt.Instrument, q broker.Quote) error {
	var keep []broker.Order
	var due []broker.Order
	for _, o := range t.st.Orders {
		if o.Instrument == q.Instrument && !q.Time.Before(o.FillAfter) {
			due = append(due, o)
			continue
		}
		keep = append(keep, o)
	}
	t.st.Orders = keep
	var err error
	for _, o := range due {
		var e error
		if o.Kind == broker.OrderClose {
			e = t.close(in, o.Position, q, broker.FillClose, o.Reason, o.ID, t.cfg.Slippage.amount(t.vols[q.Instrument]), o.Placed)
		} else {
			e = t.open(in, o, q)
		}
		if e != nil && err == nil {
			err = e
		}
	}
	return err
}

// levelsOK checks SL/TP against the price a position would close at now
// (MT5's rule: a buy's stop-loss below the bid and take-profit above it).
func levelsOK(side broker.Side, sl, tp float64, q broker.Quote) bool {
	if math.IsNaN(sl) || math.IsNaN(tp) || sl < 0 || tp < 0 {
		return false
	}
	if side == broker.Buy {
		return (sl == 0 || sl < q.Bid) && (tp == 0 || tp > q.Bid)
	}
	return (sl == 0 || sl > q.Ask) && (tp == 0 || tp < q.Ask)
}

// open fills an open order on q, or rejects it (recorded as a fill of
// kind rejected).
func (t *TickSim) open(in bt.Instrument, o broker.Order, q broker.Quote) error {
	reject := func(reason string) error {
		return t.record(broker.Fill{ID: t.newID(), OrderID: o.ID, Kind: broker.FillRejected, Instrument: o.Instrument, Side: o.Side, Lots: o.Lots,
			Bid: q.Bid, Ask: q.Ask, Requested: o.Placed, Time: q.Time, Reason: reason}, nil)
	}
	if !in.Open(q.Time) {
		return reject("market closed")
	}
	if !levelsOK(o.Side, o.SL, o.TP, q) {
		return reject("invalid levels")
	}
	slip := t.cfg.Slippage.amount(t.vols[q.Instrument])
	px := q.Ask + slip
	if o.Side == broker.Sell {
		px = q.Bid - slip
	}
	margin := marginFor(in, t.cfg.Currency, o.Lots, px, t.cfg.Leverage)
	if margin > t.equity()-t.margin()+1e-9 {
		return reject("margin")
	}
	comm := o.Lots * in.Commission
	t.st.Balance -= comm
	p := PosState{Position: broker.Position{ID: t.newID(), OrderID: o.ID, Instrument: o.Instrument, Side: o.Side, Lots: o.Lots, Entry: px,
		SL: o.SL, TP: o.TP, OpenTime: q.Time, Commission: comm, Margin: margin, Tag: o.Tag}, InitSL: o.SL, LastRoll: q.Time}
	if o.SL > 0 {
		p.Risk = math.Abs(px-o.SL) * o.Lots * in.ContractSize * conv(in, t.cfg.Currency, px)
	}
	t.st.Positions = append(t.st.Positions, p)
	return t.record(broker.Fill{ID: t.newID(), OrderID: o.ID, PositionID: p.ID, Kind: broker.FillOpen, Instrument: o.Instrument, Side: o.Side,
		Lots: o.Lots, Price: px, Bid: q.Bid, Ask: q.Ask, Slippage: slip, Requested: o.Placed, Time: q.Time, Commission: comm}, nil)
}

// close closes position id on q at the bid (long) or ask (short), moved
// against the trader by slip. A position already gone is skipped.
func (t *TickSim) close(in bt.Instrument, id int64, q broker.Quote, kind, reason string, orderID int64, slip float64, requested time.Time) error {
	k := -1
	for i, p := range t.st.Positions {
		if p.ID == id {
			k = i
		}
	}
	if k < 0 {
		return nil // stopped out or hit its stop before the close request arrived
	}
	p := t.st.Positions[k]
	t.swap(&p, q.Time)
	cv := 1.0
	px := q.Bid - slip
	side := broker.Sell
	if p.Side == broker.Sell {
		px, side, cv = q.Ask+slip, broker.Buy, -1
	}
	gross := cv * (px - p.Entry) * p.Lots * in.ContractSize * conv(in, t.cfg.Currency, px)
	comm := p.Lots * in.Commission
	t.st.Balance += gross + p.Swap - comm
	t.st.Positions = append(t.st.Positions[:k:k], t.st.Positions[k+1:]...)
	tr := broker.Trade{PositionID: p.ID, OrderID: p.OrderID, Instrument: p.Instrument, Side: p.Side, Lots: p.Lots, Entry: p.Entry, Exit: px,
		SL: p.InitSL, FinalSL: p.SL, TP: p.TP, OpenTime: p.OpenTime, CloseTime: q.Time, Gross: gross, Commission: p.Commission + comm,
		Swap: p.Swap, Risk: p.Risk, Reason: kind, Tag: p.Tag}
	tr.Net = tr.Gross - tr.Commission + tr.Swap
	if tr.Risk > 0 {
		tr.R = tr.Net / tr.Risk
	}
	f := broker.Fill{ID: t.newID(), OrderID: orderID, PositionID: p.ID, Kind: kind, Instrument: p.Instrument, Side: side, Lots: p.Lots, Price: px,
		Bid: q.Bid, Ask: q.Ask, Slippage: slip, Requested: requested, Time: q.Time, Commission: comm, Reason: reason}
	return t.record(f, &tr)
}

// swap charges p the rollovers (17:00 New York) in (LastRoll, until], at
// the instrument's last quote, times the day's multiplier (triple swap).
func (t *TickSim) swap(p *PosState, until time.Time) {
	in := t.insts[p.Instrument]
	q := t.st.Quotes[p.Instrument]
	for _, r := range bt.Rollovers(p.LastRoll, until) {
		mult := 1
		if m, ok := in.SwapDays[r.In(newYork).Weekday()]; ok {
			mult = m
		}
		var perLot float64
		if t.cfg.Costs.Swap != nil {
			perLot = t.cfg.Costs.Swap[0]
			if p.Side == broker.Sell {
				perLot = t.cfg.Costs.Swap[1]
			}
		} else {
			pts, price := in.SwapLong, q.Bid
			if p.Side == broker.Sell {
				pts, price = in.SwapShort, q.Ask
			}
			perLot = pts * in.Point() * in.ContractSize * conv(in, t.cfg.Currency, price)
		}
		p.Swap += perLot * p.Lots * float64(mult)
	}
	if until.After(p.LastRoll) {
		p.LastRoll = until
	}
}

var newYork = mustZone("America/New_York")

func mustZone(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		panic(err)
	}
	return l
}

// floating is p's floating profit at its instrument's last quote, swap
// included.
func (t *TickSim) floating(p PosState) float64 {
	in := t.insts[p.Instrument]
	q := t.st.Quotes[p.Instrument]
	px, sign := q.Bid, 1.0
	if p.Side == broker.Sell {
		px, sign = q.Ask, -1
	}
	if px == 0 {
		return p.Swap
	}
	return sign*(px-p.Entry)*p.Lots*in.ContractSize*conv(in, t.cfg.Currency, px) + p.Swap
}

func (t *TickSim) equity() float64 {
	e := t.st.Balance
	for _, p := range t.st.Positions {
		e += t.floating(p)
	}
	return e
}

func (t *TickSim) margin() (m float64) {
	for _, p := range t.st.Positions {
		m += p.Margin
	}
	return m
}

// stopOut closes the biggest loser while the margin level is at or below
// the stop-out level. A balance left below zero is set to zero (negative
// balance protection, as Exness does) and the account is marked stopped
// out.
func (t *TickSim) stopOut() error {
	var err error
	for len(t.st.Positions) > 0 {
		m := t.margin()
		if m <= 0 || t.equity()*100/m > t.cfg.StopOut+1e-9 {
			break
		}
		worst := 0
		for i, p := range t.st.Positions {
			if t.floating(p) < t.floating(t.st.Positions[worst]) {
				worst = i
			}
		}
		p := t.st.Positions[worst]
		q := t.st.Quotes[p.Instrument]
		reason := fmt.Sprintf("margin level %.1f%% <= stop-out %.1f%%", t.equity()*100/m, t.cfg.StopOut)
		if e := t.close(t.insts[p.Instrument], p.ID, q, broker.FillStopOut, reason, 0, t.cfg.Slippage.amount(t.vols[p.Instrument]), time.Time{}); e != nil && err == nil {
			err = e
		}
		t.st.StoppedOut = true
	}
	if len(t.st.Positions) == 0 && t.st.Balance < 0 {
		t.st.Balance = 0
		t.st.StoppedOut = true
	}
	return err
}

// record keeps a fill (and its trade) in the history, the current update
// and the journal.
func (t *TickSim) record(f broker.Fill, tr *broker.Trade) error {
	t.hist.Fills = append(t.hist.Fills, f)
	if t.up != nil {
		t.up.Fills = append(t.up.Fills, f)
	}
	var err error
	if t.cfg.Journal != nil {
		err = t.cfg.Journal.Fill(f)
	}
	if tr != nil {
		t.hist.Trades = append(t.hist.Trades, *tr)
		if t.up != nil {
			t.up.Trades = append(t.up.Trades, *tr)
		}
		if t.cfg.Journal != nil {
			if e := t.cfg.Journal.Trade(*tr); e != nil && err == nil {
				err = e
			}
		}
	}
	return err
}
