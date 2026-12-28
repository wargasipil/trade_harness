package risk

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/permission"
)

var wib = time.FixedZone("WIB", 7*3600)

// t0 is inside the default scalp session (21:00 WIB, a Wednesday).
var t0 = time.Date(2026, 12, 2, 21, 0, 0, 0, wib)

const testMenu = `{
  "regimes": ["trend_up", "trend_down", "range", "unclear"],
  "tracks": {
    "m15":   {"trend_up": ["pullback_long"], "range": ["range_fade"], "unclear": []},
    "scalp": {"range": ["dip_fade", "rip_fade"], "trend_up": ["dip_fade"], "unclear": []}
  },
  "max_validity": "4h"
}`

func mustMenu(t testing.TB) *permission.Menu {
	t.Helper()
	m, err := permission.ParseMenu([]byte(testMenu))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func perm(track string, allowed []string, bias string, mult float64, now time.Time) permission.Permission {
	return permission.Permission{Track: track, Regime: "range", Allowed: allowed, Bias: bias, SizeMult: mult,
		CreatedAt: now.Add(-time.Minute), ValidUntil: now.Add(time.Hour), Source: permission.SourceTest, Why: "test"}
}

// fakeBroker is a broker whose state the test sets directly.
type fakeBroker struct {
	mu       sync.Mutex
	acct     broker.Account
	quotes   map[string]broker.Quote
	pos      []broker.Position
	ords     []broker.Order
	trades   []broker.Trade
	sent     []broker.MarketOrder
	modified [][3]float64 // id, sl, tp
	closed   []int64
	next     int64
}

func newFake(now time.Time) *fakeBroker {
	return &fakeBroker{acct: broker.Account{ID: "T", Currency: "USD", Balance: 1000, Equity: 1000},
		quotes: map[string]broker.Quote{"XAUUSD": {Instrument: "XAUUSD", Time: now, Bid: 2000, Ask: 2000.20}}}
}

func (f *fakeBroker) Account(context.Context) (broker.Account, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.acct, nil
}
func (f *fakeBroker) Quote(_ context.Context, in string) (broker.Quote, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	q, ok := f.quotes[in]
	if !ok {
		return q, broker.ErrNoQuote
	}
	return q, nil
}
func (f *fakeBroker) Positions(context.Context) ([]broker.Position, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]broker.Position(nil), f.pos...), nil
}
func (f *fakeBroker) Orders(context.Context) ([]broker.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]broker.Order(nil), f.ords...), nil
}
func (f *fakeBroker) Market(_ context.Context, o broker.MarketOrder) (broker.Order, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.next++
	f.sent = append(f.sent, o)
	q := f.quotes[o.Instrument]
	px := q.Ask
	if o.Side == broker.Sell {
		px = q.Bid
	}
	f.pos = append(f.pos, broker.Position{ID: f.next, Instrument: o.Instrument, Side: o.Side, Lots: o.Lots, Entry: px, SL: o.SL, TP: o.TP, OpenTime: q.Time, Tag: o.Tag})
	return broker.Order{ID: f.next, Kind: broker.OrderOpen, Type: "market", Instrument: o.Instrument, Side: o.Side, Lots: o.Lots, Tag: o.Tag}, nil
}
func (f *fakeBroker) Modify(_ context.Context, id int64, sl, tp float64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modified = append(f.modified, [3]float64{float64(id), sl, tp})
	for i := range f.pos {
		if f.pos[i].ID == id {
			f.pos[i].SL, f.pos[i].TP = sl, tp
			return nil
		}
	}
	return broker.ErrUnknownPosition
}
func (f *fakeBroker) Close(_ context.Context, id int64, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.closed = append(f.closed, id)
	return nil
}
func (f *fakeBroker) Trades(_ context.Context, from, to time.Time) ([]broker.Trade, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []broker.Trade
	for _, t := range f.trades {
		if (from.IsZero() || !t.CloseTime.Before(from)) && (to.IsZero() || t.CloseTime.Before(to)) {
			out = append(out, t)
		}
	}
	return out, nil
}
func (f *fakeBroker) Fills(context.Context, time.Time, time.Time) ([]broker.Fill, error) {
	return nil, nil
}

// env is a Guard over a fake broker with a settable clock.
type env struct {
	t   *testing.T
	b   *fakeBroker
	src *Static
	now time.Time
	g   *Guarded
	cfg Config
}

// newEnv makes a Guard with the defaults (risk dir in t.TempDir()),
// changed by mod, and permissions for both tracks: scalp dip_fade/rip_fade,
// m15 range_fade, bias both, size 1.
func newEnv(t *testing.T, mod func(*Config)) *env {
	t.Helper()
	cfg := Defaults()
	cfg.Dir = t.TempDir()
	if mod != nil {
		mod(&cfg)
	}
	e := &env{t: t, b: newFake(t0), src: NewStatic(mustMenu(t)), now: t0, cfg: cfg}
	e.src.Set(perm("scalp", []string{"dip_fade", "rip_fade"}, "both", 1, t0))
	e.src.Set(perm("m15", []string{"range_fade"}, "both", 1, t0))
	g, err := Guard(e.b, cfg, e.src, func() time.Time { return e.now })
	if err != nil {
		t.Fatal(err)
	}
	e.g = g
	return e
}

// at moves the clock and the quote's time.
func (e *env) at(now time.Time) {
	e.now = now
	e.b.mu.Lock()
	q := e.b.quotes["XAUUSD"]
	q.Time = now
	e.b.quotes["XAUUSD"] = q
	e.b.mu.Unlock()
}

func (e *env) quote(bid, ask float64) {
	e.b.mu.Lock()
	e.b.quotes["XAUUSD"] = broker.Quote{Instrument: "XAUUSD", Time: e.now, Bid: bid, Ask: ask}
	e.b.mu.Unlock()
}

func (e *env) equity(x float64) {
	e.b.mu.Lock()
	e.b.acct.Equity = x
	e.b.mu.Unlock()
}

// scalp is a valid scalp buy: stop 5.00 below the ask (0.01 lot at 0.5%).
func scalp() Proposal {
	return Proposal{Track: "scalp", Playbook: "dip_fade", Instrument: "XAUUSD", Side: broker.Buy, SL: 1995.20}
}

func m15() Proposal {
	return Proposal{Track: "m15", Playbook: "range_fade", Instrument: "XAUUSD", Side: broker.Buy, SL: 1995.20}
}

// open sends p and returns the refusal code ("" when allowed).
func (e *env) open(p Proposal) string {
	e.t.Helper()
	_, err := e.g.Open(context.Background(), p)
	if err != nil && CodeOf(err) == "" {
		e.t.Fatalf("open: not a refusal: %v", err)
	}
	return CodeOf(err)
}

func (e *env) loss(track string, closeAt time.Time, net float64) {
	e.b.mu.Lock()
	defer e.b.mu.Unlock()
	e.b.trades = append(e.b.trades, broker.Trade{PositionID: int64(len(e.b.trades) + 1000), Instrument: "XAUUSD", Side: broker.Buy,
		OpenTime: closeAt.Add(-time.Minute), CloseTime: closeAt, Net: net, Tag: track + "/dip_fade"})
}

func nan() float64 { return math.NaN() }
func inf() float64 { return math.Inf(1) }
