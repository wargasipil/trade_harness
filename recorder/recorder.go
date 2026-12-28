package recorder

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	exness "github.com/wargasipil/san_exness"
)

// Config sets up a Recorder. Zero durations take the defaults below.
type Config struct {
	Source Source // required (FromClient)
	Dir    string // the data dir; files go under <Dir>/market/<instrument>
	// Instruments by their Exness names (default XAUUSDm).
	Instruments []string
	// Timeframes of the candles to store (default M1, M15, H1).
	Timeframes []Timeframe

	// Quiet is how long the market may be open with no tick before the
	// silence is a no_ticks gap (default 60 s).
	Quiet time.Duration
	// Stale: with no message for this long while the market is open, the
	// stream counts as dead and is dialled again (default 90 s).
	Stale time.Duration
	// Backfill is how far back candles are fetched when none are stored
	// (default 7 days).
	Backfill time.Duration
	// CandleDelay is the wait after a candle closes before it is fetched
	// (default 5 s), so Exness has finished it.
	CandleDelay time.Duration
	// MinBackoff and MaxBackoff bound the wait between reconnects
	// (default 1 s doubling to 60 s, with jitter).
	MinBackoff, MaxBackoff time.Duration
	// FlushEvery is how often tick files are flushed and synced (default
	// 1 s): a crash loses at most this much. StatusEvery is how often
	// status.json is rewritten (default 2 s).
	FlushEvery, StatusEvery time.Duration

	Now  func() time.Time              // default time.Now
	Logf func(format string, a ...any) // default: no log
}

// Defaults.
const (
	DefaultInstrument  = "XAUUSDm"
	DefaultQuiet       = 60 * time.Second
	DefaultStale       = 90 * time.Second
	DefaultBackfill    = 7 * 24 * time.Hour
	DefaultCandleDelay = 5 * time.Second
)

// Recorder records the market. Make one with New and call Run once.
type Recorder struct {
	cfg Config

	mu        sync.Mutex
	insts     []*inst
	byName    map[string]*inst
	connected bool
	since     time.Time
	lastMsg   time.Time
	lastErr   string
	lastErrAt time.Time
	started   time.Time
	hoursErr  bool

	bg sync.WaitGroup // day compressions
}

// New checks cfg and fills its defaults. It sends nothing.
func New(cfg Config) (*Recorder, error) {
	if cfg.Source == nil {
		return nil, errors.New("recorder: no source")
	}
	if cfg.Dir == "" {
		return nil, errors.New("recorder: no data dir")
	}
	if len(cfg.Instruments) == 0 {
		cfg.Instruments = []string{DefaultInstrument}
	}
	seen := map[string]bool{}
	for _, n := range cfg.Instruments {
		if n == "" || seen[n] {
			return nil, fmt.Errorf("recorder: instrument %q empty or listed twice", n)
		}
		seen[n] = true
	}
	if len(cfg.Timeframes) == 0 {
		cfg.Timeframes = DefaultTimeframes
	}
	for _, tf := range cfg.Timeframes {
		if _, ok := Duration(tf); !ok {
			return nil, fmt.Errorf("recorder: timeframe %q cannot be stored (S1 to H4)", tf)
		}
	}
	def := func(d *time.Duration, v time.Duration) {
		if *d <= 0 {
			*d = v
		}
	}
	def(&cfg.Quiet, DefaultQuiet)
	def(&cfg.Stale, DefaultStale)
	def(&cfg.Backfill, DefaultBackfill)
	def(&cfg.CandleDelay, DefaultCandleDelay)
	def(&cfg.MinBackoff, time.Second)
	def(&cfg.MaxBackoff, time.Minute)
	def(&cfg.FlushEvery, time.Second)
	def(&cfg.StatusEvery, 2*time.Second)
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Logf == nil {
		cfg.Logf = func(string, ...any) {}
	}
	return &Recorder{cfg: cfg, byName: map[string]*inst{}}, nil
}

func (r *Recorder) now() time.Time { return r.cfg.Now().UTC() }

// Run records until ctx ends, then flushes, syncs and writes a final
// status. It returns an error only when the files cannot be set up;
// errors from Exness are retried and shown in status.json.
func (r *Recorder) Run(ctx context.Context) error {
	now := r.now()
	r.started = now
	for _, name := range r.cfg.Instruments {
		in, err := openInst(r.cfg.Dir, name, now, r.cfg.Timeframes)
		if err != nil {
			return fmt.Errorf("recorder: %s: %w", name, err)
		}
		if in.lastTick != nil {
			in.openHole(in.lastTick.Arrival, ReasonRecorderDown, "")
		}
		r.insts = append(r.insts, in)
		r.byName[name] = in
	}
	r.loadHours(ctx)
	r.writeStatuses(true)

	var wg sync.WaitGroup
	for _, loop := range []func(context.Context){r.streamLoop, r.candleLoop, r.houseLoop} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loop(ctx)
		}()
	}
	<-ctx.Done()
	wg.Wait()
	r.shutdown()
	return nil
}

// shutdown flushes and closes the tick files and writes the last status.
// A hole still open is not written as a gap: the next start writes it as
// recorder_down from the last stored tick, which covers it.
func (r *Recorder) shutdown() {
	r.mu.Lock()
	for _, in := range r.insts {
		if err := in.closeFile(); err != nil {
			r.fail(err)
		}
	}
	r.connected = false
	r.mu.Unlock()
	r.bg.Wait()
	r.writeStatuses(false)
}

// fail records an error for status.json. Call with r.mu held.
func (r *Recorder) fail(err error) {
	r.lastErr, r.lastErrAt = err.Error(), r.now()
	r.cfg.Logf("recorder: %v", err)
}

func (r *Recorder) failLocked(err error) {
	r.mu.Lock()
	r.fail(err)
	r.mu.Unlock()
}

// loadHours reads each instrument's trade sessions. On an error the market
// counts as always open until a later try succeeds.
func (r *Recorder) loadHours(ctx context.Context) {
	failed := false
	for _, in := range r.insts {
		c, err := r.cfg.Source.Instrument(ctx, in.name)
		if err != nil {
			if ctx.Err() == nil {
				r.failLocked(fmt.Errorf("instrument %s: %w", in.name, err))
			}
			failed = true
			continue
		}
		h := HoursFrom(c)
		r.mu.Lock()
		in.hours = h
		r.mu.Unlock()
	}
	r.mu.Lock()
	r.hoursErr = failed
	r.mu.Unlock()
}

// tick stores one tick with its arrival time and closes or detects gaps.
func (r *Recorder) tick(t exness.Tick) {
	r.mu.Lock()
	defer r.mu.Unlock()
	in := r.byName[t.Instrument]
	if in == nil {
		return
	}
	arrival := r.now().Truncate(time.Millisecond)
	r.rollDay(in, arrival)
	if in.holeReason != "" {
		if g, ok := in.closeHole(arrival, r.cfg.Quiet); ok {
			r.saveGap(in, g)
		}
	} else if in.lastTick != nil {
		if g := in.gap(in.lastTick.Arrival, arrival, ReasonNoTicks, ""); time.Duration(g.OpenSeconds*float64(time.Second)) > r.cfg.Quiet {
			r.saveGap(in, g)
		}
	}
	st := Tick{Time: t.Timestamp.UTC(), Arrival: arrival, Bid: t.Bid, Ask: t.Ask}
	closed, err := in.writeTick(st)
	if err != nil {
		r.fail(fmt.Errorf("ticks %s: %w", in.name, err))
	}
	if closed != "" {
		r.compress(in, closed)
	}
	if err == nil {
		in.lastTick = &st
		in.ticksToday++
	}
}

func (r *Recorder) saveGap(in *inst, g Gap) {
	r.cfg.Logf("recorder: gap %s %s %s -> %s (%.0fs open)", in.name, g.Reason, g.Start.Format(time.RFC3339), g.End.Format(time.RFC3339), g.OpenSeconds)
	if err := in.writeGap(g); err != nil {
		r.fail(err)
	}
}

// rollDay resets the day counters and closes the previous day's file when
// the UTC day changed. Call with r.mu held.
func (r *Recorder) rollDay(in *inst, now time.Time) {
	day := dayOf(now)
	if in.gapsDay == day {
		return
	}
	in.gapsDay, in.gapsToday, in.ticksToday = day, 0, 0
	if in.f != nil && in.day != day {
		closed := in.day
		if err := in.closeFile(); err != nil {
			r.fail(err)
		}
		r.compress(in, closed)
	}
}

// compress gzips a finished day in the background.
func (r *Recorder) compress(in *inst, day string) {
	r.bg.Add(1)
	go func() {
		defer r.bg.Done()
		if err := compressDay(ticksDir(in.data, in.name), day); err != nil {
			r.failLocked(err)
			return
		}
		r.cfg.Logf("recorder: %s %s compressed", in.name, day)
	}()
}
