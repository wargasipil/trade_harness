package recorder

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	exness "github.com/wargasipil/san_exness"
)

const gold = "XAUUSDm"

func readTicks(t *testing.T, dir string, from, to time.Time) []Tick {
	t.Helper()
	var out []Tick
	for tk, err := range Open(dir).Ticks(gold, from, to) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, tk)
	}
	return out
}

func readGaps(t *testing.T, dir string) []Gap {
	t.Helper()
	var out []Gap
	for g, err := range Open(dir).Gaps(gold, time.Time{}, at("2100-01-01T00:00:00Z")) {
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, g)
	}
	return out
}

// Ticks land in the day file with the broker time, our arrival time (UTC,
// to the millisecond), bid and ask; status.json shows the state.
func TestTicksWithArrivalAndStatus(t *testing.T) {
	f := newFakeExness(t)
	dir := t.TempDir()
	clk := newClock(at("2026-12-28T10:00:30.123456789Z")) // a Monday, market open
	stop := start(t, Config{Source: FromClient(f.client()), Dir: dir, Now: clk.Now})
	waitFor(t, "the ticks connection", func() bool { return f.conns.Load() == 1 })
	f.push(gold, 2650.1, 2650.35, at("2026-12-28T10:00:29.900Z"))
	f.push("EURUSDm", 1.1, 1.2, at("2026-12-28T10:00:29.950Z")) // not subscribed: ignored
	var s Status
	waitFor(t, "status with the tick and candles", func() bool {
		var ok bool
		s, ok = statusOf(dir, gold)
		return ok && s.TicksToday == 1 && len(s.LastCandle) == 3
	})
	if !s.Running || !s.Connected || s.ConnectedSince.IsZero() || !s.MarketOpen || !s.HoursKnown || s.Day != "2026-12-28" ||
		s.LastTick == nil || s.LastTick.Bid != 2650.1 || s.GapsToday != 0 || s.OpenGap != nil || s.PID != os.Getpid() {
		t.Fatalf("status = %+v", s)
	}
	if !s.LastCandle["M1"].Equal(at("2026-12-28T09:59:00Z")) || !s.LastCandle["M15"].Equal(at("2026-12-28T09:45:00Z")) ||
		!s.LastCandle["H1"].Equal(at("2026-12-28T09:00:00Z")) {
		t.Fatalf("last candles = %v", s.LastCandle)
	}
	stop()

	b, err := os.ReadFile(filepath.Join(dir, "market", gold, "ticks", "2026-12-28.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"time":"2026-12-28T10:00:29.9Z","arrival":"2026-12-28T10:00:30.123Z","bid":2650.1,"ask":2650.35}` + "\n"
	if string(b) != want {
		t.Fatalf("tick file:\n%s\nwant\n%s", b, want)
	}
	if f.subs[0] != `{"id":"ticks-1","subscribe":{"event":"ticks","instruments":["XAUUSDm"]}}` {
		t.Fatalf("subscription %s", f.subs[0])
	}
	s, _ = statusOf(dir, gold)
	if s.Running || s.Connected {
		t.Fatalf("status after stop = %+v", s)
	}
	for _, c := range f.callList() {
		if !strings.HasPrefix(c, "GET ") {
			t.Fatalf("the recorder sent %s: it may only read", c)
		}
	}
}

// A dropped stream is dialled again; the hole is a disconnected gap from
// the drop to the first tick after the reconnect.
func TestReconnectRecordsGap(t *testing.T) {
	f := newFakeExness(t)
	dir := t.TempDir()
	clk := newClock(at("2026-12-29T10:00:00Z"))
	stop := start(t, Config{Source: FromClient(f.client()), Dir: dir, Now: clk.Now, Timeframes: []Timeframe{H1}})
	waitFor(t, "connection 1", func() bool { return f.conns.Load() == 1 })
	f.push(gold, 2650, 2650.2, clk.Now())
	waitFor(t, "tick 1", func() bool { s, ok := statusOf(dir, gold); return ok && s.TicksToday == 1 })
	clk.Set(at("2026-12-29T10:00:01Z"))
	f.drop <- struct{}{}
	// The redial takes milliseconds, so only the hole is sure to be seen.
	waitFor(t, "the open gap in status", func() bool {
		s, ok := statusOf(dir, gold)
		return ok && s.OpenGap != nil && s.OpenGap.Reason == ReasonDisconnected
	})
	waitFor(t, "connection 2", func() bool { return f.conns.Load() == 2 })
	clk.Set(at("2026-12-29T10:00:05Z"))
	f.push(gold, 2651, 2651.2, clk.Now())
	waitFor(t, "tick 2", func() bool { s, ok := statusOf(dir, gold); return ok && s.TicksToday == 2 && s.Connected })
	stop()
	gaps := readGaps(t, dir)
	if len(gaps) != 1 {
		t.Fatalf("gaps = %+v", gaps)
	}
	g := gaps[0]
	if g.Reason != ReasonDisconnected || g.Detail == "" || !g.Start.Equal(at("2026-12-29T10:00:01Z")) || !g.End.Equal(at("2026-12-29T10:00:05Z")) ||
		g.Seconds != 4 || g.OpenSeconds != 4 {
		t.Fatalf("gap = %+v", g)
	}
	if f.subs[1] != `{"id":"ticks-2","subscribe":{"event":"ticks","instruments":["XAUUSDm"]}}` {
		t.Fatalf("second subscription %s", f.subs[1])
	}
	if s, _ := statusOf(dir, gold); s.GapsToday != 1 || s.LastError == "" {
		t.Fatalf("status = %+v", s)
	}
}

// Silences over the weekend and the daily break are not gaps; the same
// silence in open market is.
func TestNoGapOverClosedMarket(t *testing.T) {
	f := newFakeExness(t)
	dir := t.TempDir()
	clk := newClock(at("2027-01-01T21:54:50Z")) // a Friday, 5 s before the weekly close
	stop := start(t, Config{Source: FromClient(f.client()), Dir: dir, Now: clk.Now, Timeframes: []Timeframe{H1}})
	waitFor(t, "connection", func() bool { return f.conns.Load() == 1 })
	n := 0
	send := func(when string) {
		t.Helper()
		clk.Set(at(when))
		f.push(gold, 2650, 2650.2, clk.Now())
		n++
		waitFor(t, "tick at "+when, func() bool {
			return len(readTicks(t, dir, at("2027-01-01T00:00:00Z"), at("2027-01-10T00:00:00Z"))) == n
		})
	}
	send("2027-01-01T21:54:50Z")
	send("2027-01-04T00:05:10Z") // Monday after the weekend: 5 s + 10 s open
	send("2027-01-05T21:58:50Z") // Tuesday before the daily break
	send("2027-01-05T23:01:20Z") // after it: 10 s + 20 s open
	send("2027-01-06T10:00:00Z") // Wednesday: an 11 h open silence
	send("2027-01-06T10:05:00Z") // 5 minutes of open market without ticks
	stop()
	gaps := readGaps(t, dir)
	var reasons []string
	for _, g := range gaps {
		reasons = append(reasons, g.Reason+" "+g.Start.Format(time.RFC3339))
	}
	// Monday 00:05:10 to Tuesday 21:58:50 is a long open silence too, less
	// the Monday daily break.
	want := []string{"no_ticks 2027-01-04T00:05:10Z", "no_ticks 2027-01-05T23:01:20Z", "no_ticks 2027-01-06T10:00:00Z"}
	if !slices.Equal(reasons, want) {
		t.Fatalf("gaps %v, want %v", reasons, want)
	}
	if g := gaps[0]; g.Seconds-g.OpenSeconds != 62*60 {
		t.Fatalf("gap over the Monday break = %+v", g)
	}
	if g := gaps[1]; g.OpenSeconds != g.Seconds {
		t.Fatalf("gap within open market = %+v", g)
	}
	if g := gaps[2]; g.OpenSeconds != 300 || g.Seconds != 300 {
		t.Fatalf("gap = %+v", g)
	}
}

// At the UTC day change the finished day is gzipped; the reader reads
// across the compressed and the live day while the recorder runs.
func TestDayRolloverAndReader(t *testing.T) {
	f := newFakeExness(t)
	dir := t.TempDir()
	clk := newClock(at("2026-12-29T23:59:58Z"))
	stop := start(t, Config{Source: FromClient(f.client()), Dir: dir, Now: clk.Now, Timeframes: []Timeframe{H1}})
	waitFor(t, "connection", func() bool { return f.conns.Load() == 1 })
	ticks := filepath.Join(dir, "market", gold, "ticks")
	f.push(gold, 1, 1.2, clk.Now())
	waitFor(t, "tick 1 flushed", func() bool {
		b, _ := os.ReadFile(filepath.Join(ticks, "2026-12-29.jsonl"))
		return len(b) > 0
	})
	clk.Set(at("2026-12-30T00:00:01Z"))
	f.push(gold, 2, 2.2, clk.Now())
	waitFor(t, "day 1 compressed", func() bool {
		_, gz := os.Stat(filepath.Join(ticks, "2026-12-29.jsonl.gz"))
		_, plain := os.Stat(filepath.Join(ticks, "2026-12-29.jsonl"))
		return gz == nil && os.IsNotExist(plain)
	})
	waitFor(t, "both days readable", func() bool {
		return len(readTicks(t, dir, at("2026-12-29T23:00:00Z"), at("2026-12-30T01:00:00Z"))) == 2
	})
	got := readTicks(t, dir, at("2026-12-29T23:00:00Z"), at("2026-12-30T01:00:00Z"))
	if got[0].Bid != 1 || got[1].Bid != 2 || !got[1].Arrival.Equal(at("2026-12-30T00:00:01Z")) {
		t.Fatalf("ticks = %+v", got)
	}
	waitFor(t, "status after rollover", func() bool {
		s, ok := statusOf(dir, gold)
		return ok && s.Day == "2026-12-30" && s.TicksToday == 1
	})
	// With no tick at all, the day still rolls over and compresses.
	clk.Set(at("2026-12-31T00:00:05Z"))
	waitFor(t, "day 2 compressed without a tick", func() bool {
		_, err := os.Stat(filepath.Join(ticks, "2026-12-30.jsonl.gz"))
		return err == nil
	})
	stop()
	if got := readTicks(t, dir, at("2026-12-29T23:59:59Z"), at("2026-12-31T00:00:00Z")); len(got) != 1 || got[0].Bid != 2 {
		t.Fatalf("filtered by arrival = %+v", got)
	}
}

func candleTimes(t *testing.T, dir string, tf Timeframe) []time.Time {
	t.Helper()
	var out []time.Time
	for c, err := range Open(dir).Candles(gold, tf, time.Time{}, at("2100-01-01T00:00:00Z")) {
		if err != nil {
			t.Fatal(err)
		}
		if c.Ask.Close != c.Bid.Close+0.2 || c.Volume != 7 {
			t.Fatalf("candle %+v", c)
		}
		out = append(out, c.Time)
	}
	return out
}

// contiguous checks times run from first to last in steps of d, once each.
func contiguous(t *testing.T, ts []time.Time, first, last time.Time, d time.Duration) {
	t.Helper()
	if len(ts) == 0 || !ts[0].Equal(first) || !ts[len(ts)-1].Equal(last) {
		if len(ts) > 0 {
			t.Fatalf("%d candles %s .. %s, want %s .. %s", len(ts), ts[0], ts[len(ts)-1], first, last)
		}
		t.Fatalf("no candles, want %s .. %s", first, last)
	}
	for i := 1; i < len(ts); i++ {
		if ts[i].Sub(ts[i-1]) != d {
			t.Fatalf("candle %d at %s after %s", i, ts[i], ts[i-1])
		}
	}
}

// Candles are backfilled on start from the last stored one: closed only,
// no duplicates, across a restart and a torn last line.
func TestCandleBackfillNoDuplicates(t *testing.T) {
	f := newFakeExness(t)
	dir := t.TempDir()
	clk := newClock(at("2026-12-28T10:00:30Z"))
	cfg := Config{Source: FromClient(f.client()), Dir: dir, Now: clk.Now, Backfill: 3 * time.Hour}
	stop := start(t, cfg)
	waitFor(t, "backfill", func() bool {
		s, ok := statusOf(dir, gold)
		return ok && s.LastCandle["M1"].Equal(at("2026-12-28T09:59:00Z")) && len(s.LastCandle) == 3
	})
	stop()
	contiguous(t, candleTimes(t, dir, M1), at("2026-12-28T07:00:00Z"), at("2026-12-28T09:59:00Z"), time.Minute)
	contiguous(t, candleTimes(t, dir, M15), at("2026-12-28T07:00:00Z"), at("2026-12-28T09:45:00Z"), 15*time.Minute)
	contiguous(t, candleTimes(t, dir, H1), at("2026-12-28T07:00:00Z"), at("2026-12-28T09:00:00Z"), time.Hour)

	// A crash in the middle of a line, then a later start.
	m1 := filepath.Join(dir, "market", gold, "candles", "M1", "2026-12.csv")
	fh, err := os.OpenFile(m1, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	fh.WriteString("2026-12-28T10:00:00Z,26")
	fh.Close()
	clk.Set(at("2026-12-28T10:20:30Z"))
	stop = start(t, cfg)
	waitFor(t, "second backfill", func() bool {
		s, ok := statusOf(dir, gold)
		return ok && s.LastCandle["M1"].Equal(at("2026-12-28T10:19:00Z"))
	})
	stop()
	contiguous(t, candleTimes(t, dir, M1), at("2026-12-28T07:00:00Z"), at("2026-12-28T10:19:00Z"), time.Minute)
	contiguous(t, candleTimes(t, dir, H1), at("2026-12-28T07:00:00Z"), at("2026-12-28T09:00:00Z"), time.Hour)
	b, _ := os.ReadFile(m1)
	if strings.Count(string(b), "time,") != 1 || strings.Contains(string(b), ",26\n") {
		t.Fatalf("M1 file has a second header or the torn line:\n%s", b[:200])
	}
}

// A restart records the time the recorder was down as recorder_down, from
// the last stored tick to the first new one.
func TestRecorderDownGap(t *testing.T) {
	f := newFakeExness(t)
	dir := t.TempDir()
	clk := newClock(at("2026-12-29T10:00:00Z"))
	cfg := Config{Source: FromClient(f.client()), Dir: dir, Now: clk.Now, Timeframes: []Timeframe{H1}}
	stop := start(t, cfg)
	waitFor(t, "connection", func() bool { return f.conns.Load() == 1 })
	f.push(gold, 1, 1.2, clk.Now())
	waitFor(t, "tick 1", func() bool { s, ok := statusOf(dir, gold); return ok && s.TicksToday == 1 })
	stop()
	clk.Set(at("2026-12-29T10:10:00Z"))
	stop = start(t, cfg)
	waitFor(t, "connection 2", func() bool { return f.conns.Load() == 2 })
	waitFor(t, "status shows the open hole", func() bool {
		s, ok := statusOf(dir, gold)
		return ok && s.Running && s.OpenGap != nil && s.OpenGap.Reason == ReasonRecorderDown && s.TicksToday == 1
	})
	f.push(gold, 2, 2.2, clk.Now())
	waitFor(t, "tick 2", func() bool { s, ok := statusOf(dir, gold); return ok && s.TicksToday == 2 })
	stop()
	gaps := readGaps(t, dir)
	if len(gaps) != 1 || gaps[0].Reason != ReasonRecorderDown || gaps[0].OpenSeconds != 600 {
		t.Fatalf("gaps = %+v", gaps)
	}
}

// A torn last line (a write in progress or a crash) is skipped by the
// reader and cut before the next append.
func TestTornTickLine(t *testing.T) {
	dir := t.TempDir()
	td := filepath.Join(dir, "market", gold, "ticks")
	os.MkdirAll(td, 0o755)
	good, _ := json.Marshal(Tick{Time: at("2026-12-28T10:00:00Z"), Arrival: at("2026-12-28T10:00:00.5Z"), Bid: 1, Ask: 2})
	p := filepath.Join(td, "2026-12-28.jsonl")
	os.WriteFile(p, append(append(good, '\n'), `{"time":"2026-12-28T10:0`...), 0o644)
	if got := readTicks(t, dir, at("2026-12-28T00:00:00Z"), at("2026-12-29T00:00:00Z")); len(got) != 1 {
		t.Fatalf("ticks = %+v", got)
	}
	if err := repairTail(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if string(b) != string(good)+"\n" {
		t.Fatalf("after repair: %q", b)
	}
}

func TestHours(t *testing.T) {
	f := newFakeExness(t)
	h := HoursFrom(exness.InstrumentCondition{TradeSessions: f.sessions})
	if !h.Known() || h.Open(at("2027-01-02T12:00:00Z")) || !h.Open(at("2027-01-04T00:05:00Z")) || h.Open(at("2027-01-05T22:30:00Z")) {
		t.Fatal("open/closed wrong")
	}
	if d := h.OpenDuration(at("2027-01-01T21:50:00Z"), at("2027-01-04T00:10:00Z")); d != 10*time.Minute {
		t.Fatalf("open over the weekend = %s", d)
	}
	if n := h.NextOpen(at("2027-01-02T12:00:00Z")); !n.Equal(at("2027-01-04T00:05:00Z")) {
		t.Fatalf("next open = %s", n)
	}
	if (Hours{}).Known() || !(Hours{}).Open(at("2027-01-02T12:00:00Z")) {
		t.Fatal("unknown hours must count as open")
	}
}

func TestNewChecks(t *testing.T) {
	f := newFakeExness(t)
	src := FromClient(f.client())
	for _, c := range []Config{{Dir: "x"}, {Source: src}, {Source: src, Dir: "x", Instruments: []string{"A", "A"}},
		{Source: src, Dir: "x", Timeframes: []Timeframe{"D1"}}} {
		if _, err := New(c); err == nil {
			t.Errorf("New(%+v) accepted", c)
		}
	}
}
