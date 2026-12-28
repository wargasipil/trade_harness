package recorder

import (
	"context"
	"fmt"
	"os"
	"time"
)

// houseLoop flushes the tick files, rolls the day over and writes
// status.json on their intervals.
func (r *Recorder) houseLoop(ctx context.Context) {
	flush := time.NewTicker(r.cfg.FlushEvery)
	defer flush.Stop()
	status := time.NewTicker(r.cfg.StatusEvery)
	defer status.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-flush.C:
			r.mu.Lock()
			now := r.now()
			for _, in := range r.insts {
				r.rollDay(in, now)
				if err := in.flush(); err != nil {
					r.fail(fmt.Errorf("ticks %s: %w", in.name, err))
				}
			}
			r.mu.Unlock()
		case <-status.C:
			r.writeStatuses(true)
		}
	}
}

// candleLoop backfills candles at the start, then fetches each closed
// candle CandleDelay after its close while the market is open.
func (r *Recorder) candleLoop(ctx context.Context) {
	type key struct {
		inst string
		tf   Timeframe
	}
	pending := map[key]bool{}
	for _, in := range r.insts {
		for _, tf := range r.cfg.Timeframes {
			pending[key{in.name, tf}] = true
		}
	}
	prev := map[Timeframe]time.Time{}
	for {
		now := r.now()
		if r.needHours() {
			r.loadHours(ctx)
		}
		for _, in := range r.insts {
			for _, tf := range r.cfg.Timeframes {
				d, _ := Duration(tf)
				boundary := now.Truncate(d)
				k := key{in.name, tf}
				if !pending[k] && boundary.Equal(prev[tf]) {
					continue
				}
				r.mu.Lock()
				hours, last := in.hours, in.lastCandle[tf]
				r.mu.Unlock()
				if !pending[k] && !hours.Open(boundary.Add(-d)) && !hours.Open(boundary.Add(-time.Second)) {
					continue // that candle fell in a closed market
				}
				newLast, n, err := fillCandles(ctx, r.cfg.Source, r.cfg.Dir, in.name, tf, last, now, r.cfg.Backfill)
				if ctx.Err() != nil {
					return
				}
				r.mu.Lock()
				if !newLast.IsZero() {
					in.lastCandle[tf] = newLast
				}
				if err != nil {
					r.fail(err)
				}
				r.mu.Unlock()
				pending[k] = err != nil
				if n > 1 {
					r.cfg.Logf("recorder: %s %s: %d candles stored", in.name, tf, n)
				}
			}
		}
		for _, tf := range r.cfg.Timeframes {
			d, _ := Duration(tf)
			prev[tf] = now.Truncate(d)
		}
		next := now.Truncate(time.Minute).Add(time.Minute + r.cfg.CandleDelay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(next.Sub(now)):
		}
	}
}

// writeStatuses rewrites every instrument's status.json.
func (r *Recorder) writeStatuses(running bool) {
	r.mu.Lock()
	now := r.now()
	var all []Status
	for _, in := range r.insts {
		s := Status{Instrument: in.name, Updated: now, Started: r.started, PID: os.Getpid(), Running: running,
			Connected: r.connected, MarketOpen: in.hours.Open(now), HoursKnown: in.hours.Known(), HoursNote: in.hours.note,
			Day: in.gapsDay, TicksToday: in.ticksToday, GapsToday: in.gapsToday, LastCandle: map[string]time.Time{},
			LastError: r.lastErr, LastErrorAt: r.lastErrAt}
		if r.connected {
			s.ConnectedSince = r.since
		}
		if in.lastTick != nil {
			t := *in.lastTick
			s.LastTick = &t
		}
		for tf, t := range in.lastCandle {
			s.LastCandle[string(tf)] = t
		}
		if in.holeReason != "" {
			g := in.gap(in.holeStart, now, in.holeReason, in.holeDetail)
			s.OpenGap = &g
		}
		all = append(all, s)
	}
	r.mu.Unlock()
	for _, s := range all {
		if err := writeStatus(StatusPath(r.cfg.Dir, s.Instrument), s); err != nil {
			r.failLocked(fmt.Errorf("status %s: %w", s.Instrument, err))
		}
	}
}
