package recorder

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	exness "github.com/wargasipil/san_exness"
)

// maxCandlesPerCall is the Exness limit on one candles request.
const maxCandlesPerCall = 1000

// lastCandle is the open time of the newest stored candle of tf (zero when
// none is stored).
func lastCandle(data, instrument string, tf Timeframe) (time.Time, error) {
	dir := candleDir(data, instrument, tf)
	ents, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	var months []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".csv") {
			months = append(months, e.Name())
		}
	}
	sort.Strings(months)
	for i := len(months) - 1; i >= 0; i-- {
		f, err := os.Open(filepath.Join(dir, months[i]))
		if err != nil {
			return time.Time{}, err
		}
		var last time.Time
		err = lines(f, func(b []byte) error {
			if c, err := decodeCandle(string(b)); err == nil {
				last = c.Time
			}
			return nil
		})
		f.Close()
		if err != nil {
			return time.Time{}, err
		}
		if !last.IsZero() {
			return last, nil
		}
	}
	return time.Time{}, nil
}

// repairTail cuts a partly written last line (a crash mid-write) so an
// append starts on a fresh line.
func repairTail(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() == 0 {
		return err
	}
	// Read back from the end until a newline is found.
	size := st.Size()
	buf := make([]byte, 4096)
	for end := size; end > 0; {
		start := end - int64(len(buf))
		if start < 0 {
			start = 0
		}
		n, err := f.ReadAt(buf[:end-start], start)
		if err != nil && err != io.EOF {
			return err
		}
		chunk := buf[:n]
		if end == size && len(chunk) > 0 && chunk[len(chunk)-1] == '\n' {
			return nil
		}
		for i := len(chunk) - 1; i >= 0; i-- {
			if chunk[i] == '\n' {
				return f.Truncate(start + int64(i) + 1)
			}
		}
		end = start
	}
	return f.Truncate(0)
}

// appendCandles appends closed candles newer than after, oldest first, to
// their month files, and syncs each file. It returns the newest time
// written (after when nothing was).
func appendCandles(data, instrument string, tf Timeframe, after time.Time, cs []Candle) (time.Time, int, error) {
	sort.Slice(cs, func(i, j int) bool { return cs[i].Time.Before(cs[j].Time) })
	dir := candleDir(data, instrument, tf)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return after, 0, err
	}
	var (
		f     *os.File
		month string
		n     int
	)
	closeF := func() error {
		if f == nil {
			return nil
		}
		err := f.Sync()
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		f = nil
		return err
	}
	for _, c := range cs {
		if !c.Time.After(after) {
			continue // already stored, or a duplicate in this batch
		}
		m := c.Time.UTC().Format("2006-01")
		if m != month || f == nil {
			if err := closeF(); err != nil {
				return after, n, err
			}
			p := filepath.Join(dir, m+".csv")
			if err := repairTail(p); err != nil {
				return after, n, err
			}
			nf, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				return after, n, err
			}
			f, month = nf, m
			if st, err := f.Stat(); err == nil && st.Size() == 0 {
				if _, err := f.WriteString(candleHeader + "\n"); err != nil {
					return after, n, err
				}
			}
		}
		if _, err := f.WriteString(encodeCandle(c)); err != nil {
			closeF()
			return after, n, err
		}
		after = c.Time
		n++
	}
	return after, n, closeF()
}

// fillCandles fetches the closed candles of tf after last (or from
// now-backfill when nothing is stored) up to now, in requests of at most
// 1000 candles, and stores the new ones. It returns the new last time and
// how many were stored.
func fillCandles(ctx context.Context, src Source, data, instrument string, tf Timeframe, last, now time.Time, backfill time.Duration) (time.Time, int, error) {
	d, ok := Duration(tf)
	if !ok {
		return last, 0, fmt.Errorf("timeframe %s cannot be stored", tf)
	}
	from := last.Add(d)
	if last.IsZero() {
		from = now.Add(-backfill).Truncate(d)
	}
	to := now.Truncate(d) // candles opening before to have closed by now
	total := 0
	for from.Before(to) {
		chunkTo := from.Add(maxCandlesPerCall * d)
		if chunkTo.After(to) {
			chunkTo = to
		}
		got, err := src.Candles(ctx, exness.CandleQuery{Instrument: instrument, Timeframe: tf, PriceType: exness.PriceBoth, From: from, To: chunkTo})
		if err != nil {
			return last, total, fmt.Errorf("candles %s %s from %s: %w", instrument, tf, from.Format(time.RFC3339), err)
		}
		var cs []Candle
		for _, c := range got {
			c := fromExness(c)
			if !c.Time.Before(from) && c.Time.Before(chunkTo) && !c.Time.Add(d).After(now) {
				cs = append(cs, c)
			}
		}
		var n int
		last, n, err = appendCandles(data, instrument, tf, last, cs)
		total += n
		if err != nil {
			return last, total, err
		}
		from = chunkTo
	}
	return last, total, nil
}
