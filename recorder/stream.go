package recorder

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"time"

	exness "github.com/wargasipil/san_exness"
)

// streamLoop keeps the ticks stream open: dial, subscribe, read, and on
// any error wait (backoff with jitter) and dial again.
func (r *Recorder) streamLoop(ctx context.Context) {
	attempt := 0
	for n := 1; ctx.Err() == nil; n++ {
		up := time.Now()
		err := r.session(ctx, n)
		if ctx.Err() != nil {
			return
		}
		if time.Since(up) > time.Minute {
			attempt = 0
		}
		var wait time.Duration
		if errors.Is(err, errClosedQuiet) {
			attempt = 0
		} else {
			wait = backoff(r.cfg.MinBackoff, r.cfg.MaxBackoff, attempt)
			attempt++
			r.cfg.Logf("recorder: ticks stream: %v; again in %s", err, wait.Round(time.Millisecond))
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// backoff is min doubling per attempt up to max, with ±20% jitter.
func backoff(minD, maxD time.Duration, attempt int) time.Duration {
	d := minD
	for i := 0; i < attempt && d < maxD; i++ {
		d *= 2
	}
	if d > maxD {
		d = maxD
	}
	return time.Duration(float64(d) * (0.8 + 0.4*rand.Float64()))
}

// errClosedQuiet ends a stream that went silent while every market was
// closed: it is dialled again without a gap or a backoff.
var errClosedQuiet = errors.New("no message while the market is closed")

var errStale = errors.New("no message while the market is open")

// session runs one connection until it fails.
func (r *Recorder) session(ctx context.Context, n int) (err error) {
	defer func() {
		if err != nil && ctx.Err() == nil && !errors.Is(err, errClosedQuiet) {
			r.disconnected(err)
		}
	}()
	s, err := r.cfg.Source.Ticks(ctx)
	if err != nil {
		return fmt.Errorf("dial: %w", err)
	}
	defer s.Close()
	if err := s.Subscribe(ctx, fmt.Sprintf("ticks-%d", n), exness.TicksOf(r.cfg.Instruments...)); err != nil {
		return fmt.Errorf("subscribe: %w", err)
	}
	r.mu.Lock()
	r.connected, r.since, r.lastMsg = true, r.now(), r.now()
	r.mu.Unlock()
	r.cfg.Logf("recorder: ticks stream connected (%v)", r.cfg.Instruments)
	if r.needHours() {
		r.loadHours(ctx)
	}
	for {
		wait, open := r.readWait()
		rctx, cancel := context.WithTimeout(ctx, wait)
		m, err := s.Next(rctx)
		timedOut := err != nil && rctx.Err() != nil && ctx.Err() == nil
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if timedOut {
			if !open {
				return errClosedQuiet
			}
			r.stale()
			return errStale
		}
		if err != nil {
			return err
		}
		r.mu.Lock()
		r.lastMsg = r.now()
		r.mu.Unlock()
		switch m.Type {
		case exness.EventTick:
			if m.Tick != nil {
				r.tick(*m.Tick)
			}
		case exness.EventError:
			return m.Error
		}
	}
}

func (r *Recorder) needHours() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hoursErr
}

// readWait is how long to wait for the next message: Stale while any
// market is open, else until the earliest opening plus Stale (at most an
// hour, so the hours are looked at again).
func (r *Recorder) readWait() (time.Duration, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	earliest := now.Add(time.Hour)
	for _, in := range r.insts {
		if in.hours.Open(now) {
			return r.cfg.Stale, true
		}
		if t := in.hours.NextOpen(now); t.Before(earliest) {
			earliest = t
		}
	}
	return earliest.Sub(now) + r.cfg.Stale, false
}

// stale opens a stale hole from the last message for each open market.
func (r *Recorder) stale() {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	for _, in := range r.insts {
		if !in.hours.Open(now) {
			continue
		}
		start := r.lastMsg
		if in.lastTick != nil && in.lastTick.Arrival.After(start) {
			start = in.lastTick.Arrival
		}
		in.openHole(start, ReasonStale, fmt.Sprintf("no message for %s", r.cfg.Stale))
	}
}

// disconnected marks the stream down and opens a hole for every
// instrument.
func (r *Recorder) disconnected(err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	r.connected = false
	r.fail(err)
	for _, in := range r.insts {
		in.openHole(now, ReasonDisconnected, err.Error())
	}
}
