package risk

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/wargasipil/trade_harness/broker"
)

// Guarded is a broker.Broker with the risk engine in front of it: Market
// and Modify are checked, Close always goes through, reads pass straight
// on. Make one with Guard. It is safe for concurrent use; checks run one
// at a time, so two entries can never both slip under a limit.
type Guarded struct {
	mu    sync.Mutex
	b     broker.Broker
	cfg   Config
	perms PermissionSource
	now   Clock

	st   State
	kill Kill       // the switch when cfg.Dir is empty
	mem  []Decision // the audit log when cfg.Dir is empty (newest 1000)
}

var _ broker.Broker = (*Guarded)(nil)

// Guard wraps b with the risk engine. cfg must be valid (LoadConfig gives
// a validated one); with cfg.Dir set the kill switch, state.json and the
// audit log live there, and state.json is picked up again after a restart,
// so the day's loss and the session counters survive it. A state.json that
// cannot be read is an error rather than a fresh start, since a fresh
// start would forget the day's loss. clock nil is the wall clock.
func Guard(b broker.Broker, cfg Config, perms PermissionSource, clock Clock) (*Guarded, error) {
	if b == nil || perms == nil {
		return nil, errors.New("risk: Guard needs a broker and a permission source")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	if clock == nil {
		clock = WallClock
	}
	g := &Guarded{b: b, cfg: cfg, perms: perms, now: clock}
	if cfg.Dir != "" {
		if err := os.MkdirAll(cfg.Dir, 0o755); err != nil {
			return nil, err
		}
		st, err := ReadState(cfg.Dir)
		if err != nil {
			return nil, fmt.Errorf("%w (fix or move it away by hand; the engine will not guess the day's loss)", err)
		}
		g.st = st
	}
	if g.st.Sessions == nil {
		g.st.Sessions = map[string]SessionState{}
	}
	return g, nil
}

// Config is the limits the Guard enforces (a copy).
func (g *Guarded) Config() Config { return g.cfg }

// State is the Guard's counters as of the last check.
func (g *Guarded) State() State {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.st
	s.Sessions = map[string]SessionState{}
	for k, v := range g.st.Sessions {
		s.Sessions[k] = v
	}
	return s
}

// Decisions is the in-memory audit log of a Guard without a Dir (tests);
// with a Dir read decisions.jsonl (ReadDecisions).
func (g *Guarded) Decisions() []Decision {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]Decision(nil), g.mem...)
}

// Account implements broker.Broker.
func (g *Guarded) Account(ctx context.Context) (broker.Account, error) { return g.b.Account(ctx) }

// Quote implements broker.Broker.
func (g *Guarded) Quote(ctx context.Context, in string) (broker.Quote, error) {
	return g.b.Quote(ctx, in)
}

// Positions implements broker.Broker.
func (g *Guarded) Positions(ctx context.Context) ([]broker.Position, error) {
	return g.b.Positions(ctx)
}

// Orders implements broker.Broker.
func (g *Guarded) Orders(ctx context.Context) ([]broker.Order, error) { return g.b.Orders(ctx) }

// Trades implements broker.Broker.
func (g *Guarded) Trades(ctx context.Context, from, to time.Time) ([]broker.Trade, error) {
	return g.b.Trades(ctx, from, to)
}

// Fills implements broker.Broker.
func (g *Guarded) Fills(ctx context.Context, from, to time.Time) ([]broker.Fill, error) {
	return g.b.Fills(ctx, from, to)
}

// Market implements broker.Broker: the order is checked as a Proposal
// whose track and playbook come from its Tag ("<track>/<playbook>"). Lots 0
// lets the Guard size it. A refusal is a *Refusal.
func (g *Guarded) Market(ctx context.Context, mo broker.MarketOrder) (broker.Order, error) {
	track, playbook, ok := ParseTag(mo.Tag)
	p := Proposal{Track: track, Playbook: playbook, Instrument: mo.Instrument, Side: mo.Side, Lots: mo.Lots, SL: mo.SL, TP: mo.TP}
	if !ok {
		g.mu.Lock()
		defer g.mu.Unlock()
		r := refuse(CodeTag, "order tag %q is not \"<track>/<playbook>\": every entry must say which track and playbook it is", mo.Tag)
		g.log(Decision{Time: g.now(), Kind: KindOpen, Rule: r.Code, Reason: r.Text, Proposal: &p, DayLoss: g.st.DayLoss})
		return broker.Order{}, r
	}
	return g.open(ctx, p, mo.Tag)
}

// Open checks a proposal, sizes it and sends it as a market order tagged
// "<track>/<playbook>". A refusal is a *Refusal; an error from the broker
// after the check passed is returned as it is.
func (g *Guarded) Open(ctx context.Context, p Proposal) (broker.Order, error) {
	return g.open(ctx, p, p.Tag())
}

func (g *Guarded) open(ctx context.Context, p Proposal, tag string) (broker.Order, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	d, ev, r := g.evaluate(ctx, p, false)
	if r != nil {
		g.finish(d)
		return broker.Order{}, r
	}
	o, err := g.b.Market(ctx, broker.MarketOrder{Instrument: p.Instrument, Side: p.Side, Lots: d.Lots, SL: p.SL, TP: p.TP, Tag: tag})
	if err != nil {
		d.BrokerError = err.Error()
		g.finish(d)
		return broker.Order{}, err
	}
	d.OrderID = o.ID
	g.st.EntriesToday++
	if ev.session != nil {
		ev.session.Trades++
		g.st.Sessions[p.Track] = *ev.session
	}
	g.finish(d)
	return o, nil
}

// Check judges a proposal without sending anything (a dry run). It does
// not trip the kill switch or move any counter; the decision is logged
// with kind "dry_run".
func (g *Guarded) Check(ctx context.Context, p Proposal) (Decision, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	st := g.st // a dry run leaves the counters as they were
	st.Sessions = map[string]SessionState{}
	for k, v := range g.st.Sessions {
		st.Sessions[k] = v
	}
	d, _, r := g.evaluate(ctx, p, true)
	g.st = st
	g.log(d)
	if r != nil {
		return d, r
	}
	return d, nil
}

// Modify implements broker.Broker. A modification may only tighten the
// stop-loss: removing it, or moving it further from the entry, is
// refused. Take-profit changes are free. Tightening is allowed even with
// the kill switch tripped.
func (g *Guarded) Modify(ctx context.Context, id int64, sl, tp float64) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	d := Decision{Time: g.now(), Kind: KindModify, Position: id, SL: sl, TP: tp, DayLoss: g.st.DayLoss}
	r := g.checkModify(ctx, id, sl)
	if r != nil {
		d.Rule, d.Reason = r.Code, r.Text
		g.finish(d)
		return r
	}
	d.Allowed, d.Rule = true, "ok"
	if err := g.b.Modify(ctx, id, sl, tp); err != nil {
		d.BrokerError = err.Error()
		g.finish(d)
		return err
	}
	g.finish(d)
	return nil
}

func (g *Guarded) checkModify(ctx context.Context, id int64, sl float64) *Refusal {
	ps, err := g.b.Positions(ctx)
	if err != nil {
		return refuse(CodeAccount, "positions: %v", err)
	}
	var pos *broker.Position
	for i := range ps {
		if ps[i].ID == id {
			pos = &ps[i]
		}
	}
	if pos == nil {
		return refuse(CodeUnknownPos, "position %d is not open", id)
	}
	if !(sl > 0) || math.IsInf(sl, 0) {
		return refuse(CodeSLRemoved, "position %d: the stop-loss cannot be removed (sl %v)", id, sl)
	}
	const eps = 1e-9
	switch {
	case pos.SL <= 0: // none yet: any stop is tighter
	case pos.Side == broker.Buy && sl < pos.SL-eps:
		return refuse(CodeSLLooser, "position %d (buy): sl %v is below the current %v (more risk)", id, sl, pos.SL)
	case pos.Side == broker.Sell && sl > pos.SL+eps:
		return refuse(CodeSLLooser, "position %d (sell): sl %v is above the current %v (more risk)", id, sl, pos.SL)
	}
	return nil
}

// Close implements broker.Broker. Closing is always allowed (it can only
// lower risk); it is logged.
func (g *Guarded) Close(ctx context.Context, id int64, reason string) error {
	err := g.b.Close(ctx, id, reason)
	g.mu.Lock()
	defer g.mu.Unlock()
	d := Decision{Time: g.now(), Kind: KindClose, Allowed: true, Rule: "ok", Reason: reason, Position: id, DayLoss: g.st.DayLoss}
	if err != nil {
		d.BrokerError = err.Error()
	}
	g.finish(d)
	return err
}

// Observe updates the day's loss from the account and trips the kill
// switch when it reached max_daily_loss. The fast loop calls it on every
// tick or bar, so the switch trips as soon as the loss is there, not only
// at the next entry. It reports whether the switch is tripped now.
func (g *Guarded) Observe(ctx context.Context) (bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	k, err := g.readKill()
	if err != nil {
		return true, err
	}
	acct, err := g.b.Account(ctx)
	if err != nil {
		return k.Tripped, err
	}
	if err := g.refreshDay(ctx, acct, now); err != nil {
		return k.Tripped, err
	}
	if !k.Tripped && g.st.DayLoss >= g.cfg.MaxDailyLoss-1e-9 {
		text := fmt.Sprintf("day loss %.2f reached max_daily_loss %.2f %s", g.st.DayLoss, g.cfg.MaxDailyLoss, g.cfg.Currency)
		if err := g.trip(text, "auto:daily_loss", now); err != nil {
			return true, err
		}
		g.finish(Decision{Time: now, Kind: KindObserve, Rule: CodeDailyLoss, Reason: text, Equity: acct.Equity, DayLoss: g.st.DayLoss})
		return true, nil
	}
	g.saveState(now)
	return k.Tripped, nil
}

// Trip trips the kill switch (by names who: "cli", "ui", "fast_loop").
func (g *Guarded) Trip(reason, by string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	if err := g.trip(reason, by, now); err != nil {
		return err
	}
	g.saveState(now)
	return nil
}

func (g *Guarded) readKill() (Kill, error) {
	if g.cfg.Dir == "" {
		return g.kill, nil
	}
	k, err := ReadKill(g.cfg.Dir)
	if err != nil {
		return Kill{Tripped: true}, err
	}
	return k, nil
}

func (g *Guarded) trip(reason, by string, at time.Time) error {
	if g.cfg.Dir == "" {
		if !g.kill.Tripped {
			g.kill = Kill{Tripped: true, Reason: reason, By: by, At: at.UTC()}
		}
		g.st.Kill = g.kill
		return nil
	}
	if err := Trip(g.cfg.Dir, reason, by, at); err != nil {
		return err
	}
	k, err := ReadKill(g.cfg.Dir)
	if err == nil {
		g.st.Kill = k
	}
	return err
}

// refreshDay moves to a new trading day when the clock crossed the day
// boundary and updates the day's loss. A new day starts from the equity
// now minus what trades closed since the boundary already made, so a
// restart without state.json still counts the day's realised losses.
func (g *Guarded) refreshDay(ctx context.Context, acct broker.Account, now time.Time) error {
	start, key := g.cfg.dayStart(now)
	if g.st.Day != key {
		trades, err := g.b.Trades(ctx, start, time.Time{})
		if err != nil {
			return err
		}
		realized := 0.0
		for _, t := range trades {
			realized += t.Net
		}
		g.st.Day, g.st.DayStart, g.st.DayStartEquity, g.st.EntriesToday = key, start, acct.Equity-realized, 0
	}
	g.st.Equity = acct.Equity
	g.st.DayLoss = g.st.DayStartEquity - acct.Equity
	g.st.MaxDailyLoss = g.cfg.MaxDailyLoss
	return nil
}

// finish logs a decision and saves the state.
func (g *Guarded) finish(d Decision) {
	g.log(d)
	g.saveState(d.Time)
}

func (g *Guarded) log(d Decision) {
	if g.cfg.Dir == "" {
		g.mem = append(g.mem, d)
		if len(g.mem) > 1000 {
			g.mem = g.mem[len(g.mem)-1000:]
		}
		return
	}
	// The audit log is best effort: a failed write must not block a
	// close, and an entry was already judged.
	_ = AppendJSONL(filepath.Join(g.cfg.Dir, FileDecisions), d)
}

func (g *Guarded) saveState(now time.Time) {
	g.st.Updated = now.UTC()
	if k, err := g.readKill(); err == nil {
		g.st.Kill = k
	}
	if g.cfg.Dir == "" {
		return
	}
	_ = WriteJSONAtomic(filepath.Join(g.cfg.Dir, FileState), g.st)
}
