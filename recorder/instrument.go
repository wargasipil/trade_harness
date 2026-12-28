package recorder

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// inst is one instrument's recording state. Its fields are guarded by
// Recorder.mu.
type inst struct {
	name  string
	data  string
	hours Hours

	day   string // UTC day of the open tick file
	f     *os.File
	w     *bufio.Writer
	dirty bool

	lastTick   *Tick
	ticksToday int64

	// The open hole, if holeReason is set: it becomes a Gap when ticks
	// come back (or at shutdown).
	holeStart  time.Time
	holeReason string
	holeDetail string

	gapsDay   string
	gapsToday int

	lastCandle map[Timeframe]time.Time
}

// openInst prepares an instrument's folder: it compresses tick days left
// uncompressed by an earlier run, finds the last stored tick and candles,
// and counts today's ticks and gaps.
func openInst(data, name string, now time.Time, tfs []Timeframe) (*inst, error) {
	in := &inst{name: name, data: data, lastCandle: map[Timeframe]time.Time{}}
	dir := ticksDir(data, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	today := dayOf(now)
	days, err := tickDays(dir)
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		if d.plain && d.day < today {
			if err := compressDay(dir, d.day); err != nil {
				return nil, err
			}
		}
	}
	if len(days) > 0 {
		last := days[len(days)-1].day
		n, t, err := scanDay(dir, last)
		if err != nil {
			return nil, err
		}
		in.lastTick = t
		if last == today {
			in.ticksToday = n
		}
	}
	for _, tf := range tfs {
		t, err := lastCandle(data, name, tf)
		if err != nil {
			return nil, err
		}
		if !t.IsZero() {
			in.lastCandle[tf] = t
		}
	}
	in.gapsDay = today
	in.gapsToday, err = countGaps(gapsPath(data, name), today)
	return in, err
}

type dayFile struct {
	day   string
	plain bool // a .jsonl (not yet compressed) exists
}

// tickDays lists the stored days, oldest first.
func tickDays(dir string) ([]dayFile, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	m := map[string]*dayFile{}
	for _, e := range ents {
		n := e.Name()
		var day string
		plain := false
		switch {
		case strings.HasSuffix(n, ".jsonl.gz"):
			day = strings.TrimSuffix(n, ".jsonl.gz")
		case strings.HasSuffix(n, ".jsonl"):
			day, plain = strings.TrimSuffix(n, ".jsonl"), true
		default:
			continue
		}
		if _, err := time.Parse(dayLayout, day); err != nil {
			continue
		}
		if m[day] == nil {
			m[day] = &dayFile{day: day}
		}
		m[day].plain = m[day].plain || plain
	}
	out := make([]dayFile, 0, len(m))
	for _, d := range m {
		out = append(out, *d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].day < out[j].day })
	return out, nil
}

// scanDay counts a day's ticks and returns its last one.
func scanDay(dir, day string) (int64, *Tick, error) {
	r, ok, err := openDay(dir, day)
	if err != nil || !ok {
		return 0, nil, err
	}
	defer r.Close()
	var n int64
	var last *Tick
	err = lines(r, func(b []byte) error {
		var t Tick
		if json.Unmarshal(b, &t) == nil {
			n++
			last = &t
		}
		return nil
	})
	return n, last, err
}

// countGaps counts the gaps that ended on day.
func countGaps(path, day string) (int, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	defer f.Close()
	n := 0
	err = lines(f, func(b []byte) error {
		var g Gap
		if json.Unmarshal(b, &g) == nil && dayOf(g.End) == day {
			n++
		}
		return nil
	})
	return n, err
}

// writeTick appends a tick, switching to a new day file when the arrival
// day changed. It returns the day that was closed, if any, so the caller
// can compress it.
func (in *inst) writeTick(t Tick) (closed string, err error) {
	day := dayOf(t.Arrival)
	if in.f != nil && in.day != day {
		closed = in.day
		if err := in.closeFile(); err != nil {
			return closed, err
		}
	}
	if in.f == nil {
		path := filepath.Join(ticksDir(in.data, in.name), day+".jsonl")
		if err := repairTail(path); err != nil {
			return closed, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
		if err != nil {
			return closed, err
		}
		in.f, in.w, in.day = f, bufio.NewWriterSize(f, 64<<10), day
	}
	if _, err := in.w.Write(encodeTick(t)); err != nil {
		return closed, err
	}
	in.dirty = true
	return closed, nil
}

// flush writes the buffer and syncs the file.
func (in *inst) flush() error {
	if in.f == nil || !in.dirty {
		return nil
	}
	if err := in.w.Flush(); err != nil {
		return err
	}
	in.dirty = false
	return in.f.Sync()
}

func (in *inst) closeFile() error {
	if in.f == nil {
		return nil
	}
	err := in.flush()
	if cerr := in.f.Close(); err == nil {
		err = cerr
	}
	in.f, in.w, in.day = nil, nil, ""
	return err
}

// openHole starts a hole unless one is open already (the first reason
// wins: a stale stream that then fails to reconnect stays "stale").
func (in *inst) openHole(start time.Time, reason, detail string) {
	if in.holeReason != "" {
		return
	}
	in.holeStart, in.holeReason, in.holeDetail = start, reason, detail
}

// closeHole ends the open hole at end. It returns the gap and whether it
// counts: disconnected and stale holes count when any of them fell in open
// market, no_ticks and recorder_down only when the open part exceeds quiet
// (ticks are normally many a second; shorter silences are quiet market).
func (in *inst) closeHole(end time.Time, quiet time.Duration) (Gap, bool) {
	if in.holeReason == "" {
		return Gap{}, false
	}
	g := in.gap(in.holeStart, end, in.holeReason, in.holeDetail)
	in.holeReason, in.holeDetail = "", ""
	open := time.Duration(g.OpenSeconds * float64(time.Second))
	switch g.Reason {
	case ReasonNoTicks, ReasonRecorderDown:
		return g, open > quiet
	default:
		return g, open > 0
	}
}

func (in *inst) gap(start, end time.Time, reason, detail string) Gap {
	if end.Before(start) {
		end = start
	}
	return Gap{Instrument: in.name, Start: start.UTC(), End: end.UTC(), Seconds: end.Sub(start).Seconds(),
		OpenSeconds: in.hours.OpenDuration(start, end).Seconds(), Reason: reason, Detail: detail}
}

// writeGap appends a gap to gaps.jsonl and syncs it.
func (in *inst) writeGap(g Gap) error {
	b, err := json.Marshal(g)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(gapsPath(in.data, in.name), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("gaps.jsonl: %w", err)
	}
	if d := dayOf(g.End); d == in.gapsDay {
		in.gapsToday++
	}
	return nil
}
