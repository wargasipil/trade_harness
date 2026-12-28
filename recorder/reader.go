package recorder

import (
	"encoding/json"
	"fmt"
	"iter"
	"os"
	"path/filepath"
	"time"
)

// Store reads what a Recorder wrote under a data dir. It is safe to use
// while the recorder runs: the day being written is read up to its last
// complete line, which is at most FlushEvery behind.
type Store struct{ dir string }

// Open is a Store over a data dir (the recorder's Config.Dir, the CLI's
// --data). It reads nothing yet.
func Open(dir string) *Store { return &Store{dir: dir} }

// Ticks yields the ticks of an instrument that arrived in [from, to), in
// arrival order, from compressed and live days alike. A read error ends
// the sequence with that error.
func (s *Store) Ticks(instrument string, from, to time.Time) iter.Seq2[Tick, error] {
	return func(yield func(Tick, error) bool) {
		if !to.After(from) {
			return
		}
		dir := ticksDir(s.dir, instrument)
		first, _ := time.Parse(dayLayout, dayOf(from))
		for d := first; d.Before(to); d = d.AddDate(0, 0, 1) {
			r, ok, err := openDay(dir, d.Format(dayLayout))
			if err != nil {
				yield(Tick{}, err)
				return
			}
			if !ok {
				continue
			}
			stop := false
			err = lines(r, func(b []byte) error {
				var t Tick
				if err := json.Unmarshal(b, &t); err != nil {
					return fmt.Errorf("%s %s: %w", instrument, d.Format(dayLayout), err)
				}
				if t.Arrival.Before(from) || !t.Arrival.Before(to) {
					return nil
				}
				if !yield(t, nil) {
					stop = true
					return errStop
				}
				return nil
			})
			r.Close()
			if stop {
				return
			}
			if err != nil {
				yield(Tick{}, err)
				return
			}
		}
	}
}

var errStop = fmt.Errorf("stop")

// Candles yields the stored candles of an instrument and timeframe whose
// open time is in [from, to), oldest first.
func (s *Store) Candles(instrument string, tf Timeframe, from, to time.Time) iter.Seq2[Candle, error] {
	return func(yield func(Candle, error) bool) {
		if !to.After(from) {
			return
		}
		dir := candleDir(s.dir, instrument, tf)
		f0 := from.UTC()
		for m := time.Date(f0.Year(), f0.Month(), 1, 0, 0, 0, 0, time.UTC); m.Before(to); m = m.AddDate(0, 1, 0) {
			f, err := os.Open(filepath.Join(dir, m.Format("2006-01")+".csv"))
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				yield(Candle{}, err)
				return
			}
			stop := false
			err = lines(f, func(b []byte) error {
				line := string(b)
				if len(line) >= 4 && line[:4] == "time" {
					return nil // header
				}
				c, err := decodeCandle(line)
				if err != nil {
					return fmt.Errorf("%s %s %s: %w", instrument, tf, m.Format("2006-01"), err)
				}
				if c.Time.Before(from) || !c.Time.Before(to) {
					return nil
				}
				if !yield(c, nil) {
					stop = true
					return errStop
				}
				return nil
			})
			f.Close()
			if stop {
				return
			}
			if err != nil {
				yield(Candle{}, err)
				return
			}
		}
	}
}

// Gaps yields the recorded gaps of an instrument that overlap [from, to),
// in the order they were written (by end time).
func (s *Store) Gaps(instrument string, from, to time.Time) iter.Seq2[Gap, error] {
	return func(yield func(Gap, error) bool) {
		f, err := os.Open(gapsPath(s.dir, instrument))
		if os.IsNotExist(err) {
			return
		}
		if err != nil {
			yield(Gap{}, err)
			return
		}
		defer f.Close()
		stop := false
		err = lines(f, func(b []byte) error {
			var g Gap
			if err := json.Unmarshal(b, &g); err != nil {
				return fmt.Errorf("gaps %s: %w", instrument, err)
			}
			if !g.End.After(from) || !g.Start.Before(to) {
				return nil
			}
			if !yield(g, nil) {
				stop = true
				return errStop
			}
			return nil
		})
		if err != nil && !stop {
			yield(Gap{}, err)
		}
	}
}

// Status reads an instrument's status.json.
func (s *Store) Status(instrument string) (Status, error) { return ReadStatus(s.dir, instrument) }
