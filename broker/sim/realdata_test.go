package sim

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	bt "github.com/wargasipil/san_backtest"
)

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// reportToCSV turns a san_backtest report's candles.csv
// (instrument,timeframe,time_utc,open,high,low,close,volume,spread) into
// the CSV source's format in dir, with ask = bid + the close spread.
func reportToCSV(t *testing.T, path, dir string) (name, tf string, n int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	var cs []bt.Candle
	for sc.Scan() {
		x := strings.Split(strings.TrimSpace(sc.Text()), ",")
		if len(x) != 9 || x[0] == "instrument" {
			continue
		}
		name, tf = x[0], x[1]
		ts, err := time.Parse(time.RFC3339, x[2])
		if err != nil {
			t.Fatal(err)
		}
		v := make([]float64, 6)
		for i := range v {
			if v[i], err = strconv.ParseFloat(x[3+i], 64); err != nil {
				t.Fatal(err)
			}
		}
		sp := v[5]
		cs = append(cs, bt.Candle{OpenTime: ts, CloseTime: ts.Add(bt.TimeframeDuration(tf)), Open: v[0], High: v[1], Low: v[2], Close: v[3],
			AskOpen: v[0] + sp, AskHigh: v[1] + sp, AskLow: v[2] + sp, AskClose: v[3] + sp, Volume: v[4]})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(cs) == 0 {
		t.Fatalf("%s: no candles", path)
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].OpenTime.Before(cs[j].OpenTime) })
	writeCSV(t, dir, name, tf, cs)
	return name, tf, len(cs)
}

// cacheEnd is the newest time both M15 and H1 are covered to in a
// san_backtest cache, rounded down to the hour.
func cacheEnd(t *testing.T, cache, name string) time.Time {
	t.Helper()
	var end time.Time
	for _, tf := range []string{"M15", "H1"} {
		ms, _ := filepath.Glob(filepath.Join(cache, "exness", name, tf, "*.csv"))
		if len(ms) == 0 {
			t.Fatalf("no %s %s months in %s", name, tf, cache)
		}
		sort.Strings(ms)
		b, err := os.ReadFile(ms[len(ms)-1])
		if err != nil {
			t.Fatal(err)
		}
		line, _, _ := strings.Cut(string(b), "\n")
		c, err := time.Parse(time.RFC3339, strings.TrimSpace(strings.TrimPrefix(line, "# covered_to")))
		if err != nil {
			t.Fatalf("%s: %v", ms[len(ms)-1], err)
		}
		if end.IsZero() || c.Before(end) {
			end = c
		}
	}
	return end.Truncate(time.Hour)
}
