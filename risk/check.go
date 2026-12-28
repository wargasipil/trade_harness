package risk

import (
	"context"
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/permission"
)

// evaluated carries what a passed check needs to commit.
type evaluated struct {
	session *SessionState // the track's session counters, when it has a window
}

// evaluate runs every entry rule in order and returns the decision. dry
// is a dry run: the kill switch is not tripped. The order puts the kill
// switch and the day's loss first, so a tripped engine says so whatever
// else is wrong.
func (g *Guarded) evaluate(ctx context.Context, p Proposal, dry bool) (Decision, evaluated, *Refusal) {
	now := g.now()
	pc := p
	d := Decision{Time: now, Kind: KindOpen, Proposal: &pc}
	if dry {
		d.Kind = KindDryRun
	}
	var ev evaluated
	fail := func(r *Refusal) (Decision, evaluated, *Refusal) {
		d.Rule, d.Reason, d.DayLoss = r.Code, r.Text, g.st.DayLoss
		return d, ev, r
	}

	// 1. Kill switch (an unreadable kill.json fails closed).
	k, err := g.readKill()
	if err != nil {
		return fail(refuse(CodeKillFile, "%v", err))
	}
	if k.Tripped {
		return fail(refuse(CodeKill, "kill switch tripped %s by %s: %s (reset: trade_harness risk reset)",
			k.At.Format(time.RFC3339), k.By, k.Reason))
	}

	// 2. The account and the day's loss.
	acct, err := g.b.Account(ctx)
	if err != nil {
		return fail(refuse(CodeAccount, "account: %v", err))
	}
	d.Equity = acct.Equity
	if acct.Currency != "" && acct.Currency != g.cfg.Currency {
		return fail(refuse(CodeCurrency, "account is in %s, the limits are in %s", acct.Currency, g.cfg.Currency))
	}
	if err := g.refreshDay(ctx, acct, now); err != nil {
		return fail(refuse(CodeAccount, "trades: %v", err))
	}
	if g.st.DayLoss >= g.cfg.MaxDailyLoss-1e-9 {
		text := "day loss " + money(g.st.DayLoss) + " reached max_daily_loss " + money(g.cfg.MaxDailyLoss) + " " + g.cfg.Currency
		if !dry {
			if err := g.trip(text, "auto:daily_loss", now); err != nil {
				text += " (tripping the kill switch failed: " + err.Error() + ")"
			}
		}
		return fail(refuse(CodeDailyLoss, "%s", text))
	}

	// 3. What is proposed.
	tr, ok := g.cfg.Tracks[p.Track]
	if !ok {
		return fail(refuse(CodeTrack, "track %q has no limits in the config", p.Track))
	}
	in, ok := g.cfg.instrument(p.Instrument)
	if !ok {
		return fail(refuse(CodeInstrument, "instrument %q is not in the config", p.Instrument))
	}
	if p.Side != broker.Buy && p.Side != broker.Sell {
		return fail(refuse(CodeSide, "side %q (buy or sell)", p.Side))
	}
	if !(p.SL > 0) || math.IsInf(p.SL, 0) {
		return fail(refuse(CodeSLRequired, "every entry needs a stop-loss (sl %v)", p.SL))
	}

	// 4. The price.
	q, err := g.b.Quote(ctx, p.Instrument)
	if err != nil {
		return fail(refuse(CodeNoQuote, "%v", err))
	}
	d.Quote = &q
	if age := now.Sub(q.Time); age > g.cfg.quoteAge() {
		return fail(refuse(CodeStaleQuote, "newest quote is %s old (max_quote_age %s)", age.Round(time.Second), g.cfg.MaxQuoteAge))
	}
	entry := q.Ask
	if p.Side == broker.Sell {
		entry = q.Bid
	}
	if (p.Side == broker.Buy && p.SL >= q.Bid) || (p.Side == broker.Sell && p.SL <= q.Ask) {
		return fail(refuse(CodeSLSide, "%s sl %v is on the wrong side of the price (bid %v ask %v)", p.Side, p.SL, q.Bid, q.Ask))
	}

	// 5. The permission of the slow loop.
	perm, r := g.permission(ctx, p, now)
	d.Permission = perm
	if r != nil {
		return fail(r)
	}

	// 6. News blackout.
	events, err := LoadNews(g.cfg.newsPath())
	if err != nil {
		return fail(refuse(CodeNewsFile, "news file: %v (fix it; entries stay refused while it is broken)", err))
	}
	if e := g.cfg.blackout(events, p.Instrument, now); e != nil {
		return fail(refuse(CodeNews, "news blackout: %q at %s", e.Title, e.Time.UTC().Format(time.RFC3339)))
	}

	// 7. The track's session window and spread.
	var sess *SessionState
	if tr.Session != nil {
		inside, start, key := g.cfg.session(tr.Session, now)
		if !inside {
			return fail(refuse(CodeSession, "%s entries only %s-%s (UTC%s); now %s", p.Track, tr.Session.Start, tr.Session.End,
				g.cfg.UTCOffset, now.In(g.cfg.Location()).Format("15:04")))
		}
		s := g.st.Sessions[p.Track]
		if s.Key != key {
			s = SessionState{Key: key, Start: start}
		}
		sess = &s
	}
	if tr.MaxSpread > 0 && q.Spread() > tr.MaxSpread+1e-9 {
		return fail(refuse(CodeSpread, "spread %.3f is above max_spread %.3f", q.Spread(), tr.MaxSpread))
	}

	// 8. Open positions (orders on their way count too).
	ps, err := g.b.Positions(ctx)
	if err != nil {
		return fail(refuse(CodeAccount, "positions: %v", err))
	}
	ords, err := g.b.Orders(ctx)
	if err != nil {
		return fail(refuse(CodeAccount, "orders: %v", err))
	}
	total, onTrack := 0, 0
	count := func(tag string) {
		total++
		if trackOf(tag) == p.Track {
			onTrack++
		}
	}
	for _, x := range ps {
		count(x.Tag)
	}
	for _, o := range ords {
		if o.Kind == broker.OrderOpen {
			count(o.Tag)
		}
	}
	if total >= g.cfg.MaxOpenTotal {
		return fail(refuse(CodeMaxOpenTotal, "%d open (positions and orders on their way), max_open_total %d", total, g.cfg.MaxOpenTotal))
	}
	if onTrack >= tr.MaxOpen {
		return fail(refuse(CodeMaxOpenTrack, "%d open on %s, max_open %d", onTrack, p.Track, tr.MaxOpen))
	}

	// 9. Session stop and the session's entry cap.
	if sess != nil {
		trades, err := g.b.Trades(ctx, sess.Start, time.Time{})
		if err != nil {
			return fail(refuse(CodeAccount, "trades: %v", err))
		}
		streak, seen := 0, 0
		for _, t := range trades {
			if trackOf(t.Tag) != p.Track {
				continue
			}
			if !t.OpenTime.Before(sess.Start) {
				seen++
			}
			if t.Net < 0 {
				streak++
			} else {
				streak = 0
			}
		}
		for _, x := range ps {
			if trackOf(x.Tag) == p.Track && !x.OpenTime.Before(sess.Start) {
				seen++
			}
		}
		for _, o := range ords {
			if o.Kind == broker.OrderOpen && trackOf(o.Tag) == p.Track {
				seen++
			}
		}
		// The broker's count guards a lost state.json; the stored count
		// also holds entries the broker rejected at the fill.
		sess.Trades = max(sess.Trades, seen)
		sess.ConsecutiveLosses = streak
		sess.Stopped = tr.SessionStopLosses > 0 && streak >= tr.SessionStopLosses
		g.st.Sessions[p.Track] = *sess
		ev.session = sess
		if sess.Stopped {
			return fail(refuse(CodeSessionStop, "%d losses in a row this %s session (session_stop_losses %d); next session from %s",
				streak, p.Track, tr.SessionStopLosses, tr.Session.Start))
		}
		if tr.MaxTradesPerSession > 0 && sess.Trades >= tr.MaxTradesPerSession {
			return fail(refuse(CodeSessionTrades, "%d entries this %s session, max_trades_per_session %d", sess.Trades, p.Track, tr.MaxTradesPerSession))
		}
	}

	// 10. Size: risk_percent of equity at the stop-loss, times size_mult,
	// floored to the lot step, capped by max_lot.
	lots, r := g.size(in, acct.Equity, perm.SizeMult, entry, p)
	d.Lots = lots
	if r != nil {
		return fail(r)
	}
	d.Allowed, d.Rule, d.DayLoss = true, "ok", g.st.DayLoss
	return d, ev, nil
}

// Size returns the lots an entry at entry with stop sl may have: equity x
// riskPercent% x sizeMult at the stop, floored to the lot step, capped by
// maxLot (floored too). 0 when that is below the minimum lot.
func Size(in Instrument, equity, riskPercent, sizeMult, maxLot, entry, sl float64) float64 {
	dist := math.Abs(entry - sl)
	if !(dist > 0) || !(equity > 0) || !(sizeMult > 0) {
		return 0
	}
	money := equity * riskPercent / 100 * sizeMult
	floor := func(x float64) float64 {
		return math.Round(math.Floor(x/in.LotStep+1e-9)*in.LotStep*1e8) / 1e8
	}
	lots := min(floor(money/(dist*in.ContractSize)), floor(maxLot))
	if lots < in.LotMin-1e-9 {
		return 0
	}
	return lots
}

func (g *Guarded) size(in Instrument, equity, sizeMult, entry float64, p Proposal) (float64, *Refusal) {
	lots := Size(in, equity, g.cfg.RiskPercent, sizeMult, g.cfg.MaxLot, entry, p.SL)
	if lots == 0 {
		return 0, refuse(CodeSizeTooSmall, "risk %.2f%% x size_mult %v of equity %s at a stop %.3f away buys less than the minimum lot %v",
			g.cfg.RiskPercent, sizeMult, money(equity), math.Abs(entry-p.SL), in.LotMin)
	}
	if p.Lots == 0 {
		return lots, nil
	}
	if !(p.Lots > 0) || p.Lots > lots+1e-9 {
		return lots, refuse(CodeSizeOver, "asked for %v lots; the risk size is %v (risk_percent %v, size_mult %v, max_lot %v)",
			p.Lots, lots, g.cfg.RiskPercent, sizeMult, g.cfg.MaxLot)
	}
	return p.Lots, nil
}

// permission finds, validates and asks the track's permission.
func (g *Guarded) permission(ctx context.Context, p Proposal, now time.Time) (*permission.Permission, *Refusal) {
	menu, err := g.perms.Menu(ctx)
	if err != nil {
		return nil, refuse(CodePermInvalid, "menu: %v", err)
	}
	perm, err := g.perms.Permission(ctx, p.Track)
	if err != nil {
		return nil, refuse(CodePermInvalid, "permission for %s: %v", p.Track, err)
	}
	if perm == nil {
		return nil, refuse(CodePermMissing, "no permission for track %s: no entries until the slow loop writes one", p.Track)
	}
	if perm.Track != p.Track {
		return perm, refuse(CodePermInvalid, "the %s permission is for track %q", p.Track, perm.Track)
	}
	if err := permission.Validate(perm, menu, now); err != nil {
		return perm, refuse(permCode(err), "%v", err)
	}
	side := permission.SideLong
	if p.Side == broker.Sell {
		side = permission.SideShort
	}
	if err := permission.Allows(perm, p.Playbook, side, now); err != nil {
		return perm, refuse(permCode(err), "%v", err)
	}
	return perm, nil
}

func permCode(err error) string {
	switch {
	case errors.Is(err, permission.ErrNoPermission):
		return CodePermMissing
	case errors.Is(err, permission.ErrExpired):
		return CodePermExpired
	case errors.Is(err, permission.ErrNoTrade):
		return CodePermNoTrade
	case errors.Is(err, permission.ErrNotAllowed):
		return CodePermPlaybook
	case errors.Is(err, permission.ErrBias):
		return CodePermBias
	}
	return CodePermInvalid
}

func money(x float64) string { return strconv.FormatFloat(x, 'f', 2, 64) }
