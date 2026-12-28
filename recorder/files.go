package recorder

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	exness "github.com/wargasipil/san_exness"
)

// Timeframe of stored candles (the Exness names).
type Timeframe = exness.Timeframe

// The timeframes the recorder stores by default.
const (
	M1  Timeframe = exness.M1
	M15 Timeframe = exness.M15
	H1  Timeframe = exness.H1
)

// DefaultTimeframes are stored when Config.Timeframes is empty.
var DefaultTimeframes = []Timeframe{M1, M15, H1}

var tfDur = map[Timeframe]time.Duration{exness.S1: time.Second, exness.S5: 5 * time.Second, exness.S15: 15 * time.Second,
	M1: time.Minute, exness.M3: 3 * time.Minute, exness.M5: 5 * time.Minute, exness.M10: 10 * time.Minute, M15: 15 * time.Minute,
	exness.M30: 30 * time.Minute, H1: time.Hour, exness.H2: 2 * time.Hour, exness.H4: 4 * time.Hour}

// Duration is a timeframe's length; false for timeframes the recorder
// cannot store (D1 and longer, whose bars do not start on UTC multiples).
func Duration(tf Timeframe) (time.Duration, bool) {
	d, ok := tfDur[tf]
	return d, ok
}

// Tick is one stored tick.
type Tick struct {
	// Time is the broker's timestamp of the tick.
	Time time.Time `json:"time"`
	// Arrival is when this computer received it (UTC, millisecond
	// precision). Replays order and filter by it, never by Time.
	Arrival time.Time `json:"arrival"`
	Bid     float64   `json:"bid"`
	Ask     float64   `json:"ask"`
}

// OHLC is one side of a candle.
type OHLC struct{ Open, High, Low, Close float64 }

// Candle is one stored, closed candle.
type Candle struct {
	Time   time.Time // open time, UTC
	Bid    OHLC
	Ask    OHLC
	Volume float64 // as Exness gives it; 0 when not given
}

// Gap is a hole in the ticks while the market was open.
type Gap struct {
	Instrument string    `json:"instrument"`
	Start      time.Time `json:"start"`
	End        time.Time `json:"end"`
	// Seconds is End-Start; OpenSeconds the part of it the market was open.
	Seconds     float64 `json:"seconds"`
	OpenSeconds float64 `json:"open_seconds"`
	// Reason: disconnected, stale, no_ticks or recorder_down
	// (docs/recorder.md, "Gap rules").
	Reason string `json:"reason"`
	Detail string `json:"detail,omitempty"`
}

// Gap reasons.
const (
	ReasonDisconnected = "disconnected"
	ReasonStale        = "stale"
	ReasonNoTicks      = "no_ticks"
	ReasonRecorderDown = "recorder_down"
)

const dayLayout = "2006-01-02"

func instDir(data, instrument string) string { return filepath.Join(data, "market", instrument) }
func ticksDir(data, instrument string) string {
	return filepath.Join(instDir(data, instrument), "ticks")
}
func candleDir(data, instrument string, tf Timeframe) string {
	return filepath.Join(instDir(data, instrument), "candles", string(tf))
}
func gapsPath(data, instrument string) string {
	return filepath.Join(instDir(data, instrument), "gaps.jsonl")
}

// StatusPath is where an instrument's status.json lives under a data dir.
func StatusPath(data, instrument string) string {
	return filepath.Join(instDir(data, instrument), "status.json")
}

func dayOf(t time.Time) string { return t.UTC().Format(dayLayout) }

// encodeTick is one JSONL line, newline included.
func encodeTick(t Tick) []byte {
	b, _ := json.Marshal(t)
	return append(b, '\n')
}

const candleHeader = "time,bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,volume"

func fmtF(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

func encodeCandle(c Candle) string {
	return strings.Join([]string{c.Time.UTC().Format(time.RFC3339),
		fmtF(c.Bid.Open), fmtF(c.Bid.High), fmtF(c.Bid.Low), fmtF(c.Bid.Close),
		fmtF(c.Ask.Open), fmtF(c.Ask.High), fmtF(c.Ask.Low), fmtF(c.Ask.Close), fmtF(c.Volume)}, ",") + "\n"
}

func decodeCandle(line string) (Candle, error) {
	f := strings.Split(strings.TrimSpace(line), ",")
	if len(f) != 10 {
		return Candle{}, fmt.Errorf("candle line has %d fields, want 10", len(f))
	}
	var c Candle
	var err error
	if c.Time, err = time.Parse(time.RFC3339, f[0]); err != nil {
		return c, err
	}
	v := make([]float64, 9)
	for i := range v {
		if v[i], err = strconv.ParseFloat(f[i+1], 64); err != nil {
			return c, err
		}
	}
	c.Bid = OHLC{v[0], v[1], v[2], v[3]}
	c.Ask = OHLC{v[4], v[5], v[6], v[7]}
	c.Volume = v[8]
	return c, nil
}

// fromExness turns an API candle (price type both) into a stored one. A
// candle with only plain OHLC fields is stored as the bid side.
func fromExness(c exness.Candle) Candle {
	out := Candle{Time: c.Time.UTC(), Volume: c.Volume}
	if c.Bid != nil {
		out.Bid = OHLC{c.Bid.Open, c.Bid.High, c.Bid.Low, c.Bid.Close}
	} else {
		out.Bid = OHLC{c.Open, c.High, c.Low, c.Close}
	}
	if c.Ask != nil {
		out.Ask = OHLC{c.Ask.Open, c.Ask.High, c.Ask.Low, c.Ask.Close}
	}
	return out
}

// lines calls fn for every complete line (ending in a newline) of r. A
// last line without its newline is a write in progress and is skipped.
func lines(r io.Reader, fn func([]byte) error) error {
	br := bufio.NewReaderSize(r, 64<<10)
	for {
		b, err := br.ReadBytes('\n')
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if err := fn(b); err != nil {
			return err
		}
	}
}

// openDay opens a tick day for reading: the .jsonl.gz when it exists (a
// finished day; the .jsonl beside it is a compression that did not finish
// removing it), else the .jsonl. ok is false when neither exists.
func openDay(dir, day string) (io.ReadCloser, bool, error) {
	p := filepath.Join(dir, day+".jsonl")
	if f, err := os.Open(p + ".gz"); err == nil {
		zr, err := gzip.NewReader(f)
		if err != nil {
			f.Close()
			return nil, false, fmt.Errorf("%s.gz: %w", p, err)
		}
		return struct {
			io.Reader
			io.Closer
		}{zr, f}, true, nil
	}
	f, err := os.Open(p)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return f, true, nil
}

// compressDay writes day's .jsonl as .jsonl.gz (through a temp file,
// synced, then renamed) and removes the .jsonl.
func compressDay(dir, day string) error {
	src := filepath.Join(dir, day+".jsonl")
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := src + ".gz.tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(out)
	_, err = io.Copy(zw, in)
	if err == nil {
		err = zw.Close()
	}
	if err == nil {
		err = out.Sync()
	}
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, src+".gz")
	}
	if err != nil {
		os.Remove(tmp)
		return fmt.Errorf("compress %s: %w", src, err)
	}
	in.Close()
	return os.Remove(src)
}
