package sim

import (
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	bt "github.com/wargasipil/san_backtest"
)

// goldInstrument is XAUUSD-like conditions for tests: contract 100,
// commission 3.5 per lot per side, swap in points, sessions Sunday 22:00
// to Friday 22:00 UTC.
func goldInstrument() bt.Instrument {
	in, _ := DefaultInstrument("XAUUSD")
	in.Commission, in.SwapLong, in.SwapShort = 3.5, -400, 50
	in.Sessions = []bt.WeekRange{{Start: 22 * time.Hour, End: 5*24*time.Hour + 22*time.Hour}}
	in.Notes = nil
	return in
}

// synth makes step candles of tf from start for n slots of tf, a seeded
// random walk with bid and ask sides, skipping the weekend (by in's
// sessions) and one 3-hour hole, with the spread widened around the
// 21:00 UTC rollover.
func synth(seed uint64, in bt.Instrument, tf string, start time.Time, n int) []bt.Candle {
	r := rand.New(rand.NewPCG(seed, seed*7+1))
	d := bt.TimeframeDuration(tf)
	px := 2300.0
	hole := start.Add(time.Duration(n/2) * d)
	var out []bt.Candle
	for k := 0; k < n; k++ {
		t := start.Add(time.Duration(k) * d)
		if !in.Open(t) || (!t.Before(hole) && t.Before(hole.Add(3*time.Hour))) {
			continue
		}
		vol := 0.8 * math.Sqrt(d.Minutes()/15)
		o := px + r.NormFloat64()*0.05
		hi, lo, c := o, o, o
		for s := 0; s < 4; s++ {
			c += r.NormFloat64() * vol / 2
			hi, lo = math.Max(hi, c), math.Min(lo, c)
		}
		hi += r.Float64() * 0.3
		lo -= r.Float64() * 0.3
		sp := 0.15 + r.Float64()*0.2
		if h := t.UTC().Hour(); h == 21 {
			sp = 0.9
		}
		rd := func(x float64) float64 { return math.Round(x*1000) / 1000 }
		out = append(out, bt.Candle{OpenTime: t, CloseTime: t.Add(d), Open: rd(o), High: rd(hi), Low: rd(lo), Close: rd(c),
			AskOpen: rd(o + sp), AskHigh: rd(hi + sp), AskLow: rd(lo + sp), AskClose: rd(c + sp), Volume: float64(100 + r.IntN(900))})
		px = c
	}
	return out
}

// aggregate builds tf candles from shorter ones (UTC-aligned buckets).
func aggregate(cs []bt.Candle, tf string) []bt.Candle {
	d := bt.TimeframeDuration(tf)
	var out []bt.Candle
	for _, c := range cs {
		b := c.OpenTime.Truncate(d)
		if n := len(out); n > 0 && out[n-1].OpenTime.Equal(b) {
			x := &out[n-1]
			x.High, x.Low, x.Close = math.Max(x.High, c.High), math.Min(x.Low, c.Low), c.Close
			x.AskHigh, x.AskLow, x.AskClose = math.Max(x.AskHigh, c.AskHigh), math.Min(x.AskLow, c.AskLow), c.AskClose
			x.Volume += c.Volume
			continue
		}
		c.OpenTime, c.CloseTime = b, b.Add(d)
		out = append(out, c)
	}
	return out
}

// writeCSV writes candles in san_backtest's CSV format to
// <dir>/<instrument>_<tf>.csv.
func writeCSV(t testing.TB, dir, instrument, tf string, cs []bt.Candle) {
	t.Helper()
	var b strings.Builder
	b.WriteString("time,open,high,low,close,ask_open,ask_high,ask_low,ask_close,volume\n")
	f := func(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }
	for _, c := range cs {
		b.WriteString(strings.Join([]string{c.OpenTime.UTC().Format(time.RFC3339), f(c.Open), f(c.High), f(c.Low), f(c.Close),
			f(c.AskOpen), f(c.AskHigh), f(c.AskLow), f(c.AskClose), f(c.Volume)}, ",") + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, instrument+"_"+tf+".csv"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// market writes M15, H1 and H4 (and M1 for the first days) synthetic
// candles of XAUUSD to dir.
func market(t testing.TB, dir string, seed uint64, start time.Time, days int) {
	in := goldInstrument()
	m15 := synth(seed, in, "M15", start, days*96)
	writeCSV(t, dir, in.Name, "M15", m15)
	writeCSV(t, dir, in.Name, "H1", aggregate(m15, "H1"))
	writeCSV(t, dir, in.Name, "H4", aggregate(m15, "H4"))
	m1 := synth(seed+1, in, "M1", start, min(days, 8)*1440)
	writeCSV(t, dir, in.Name, "M1", m1)
}

// sameRun is "" when a and b match in every recorded part, else the
// first part that differs. %+v prints floats in their shortest exact
// form, so equal text is equal numbers.
func sameRun(a, b *bt.Result) string {
	parts := []struct {
		name string
		x, y any
	}{
		{"trades", a.Trades, b.Trades}, {"missed", a.Missed, b.Missed}, {"equity", a.Equity, b.Equity},
		{"decisions", a.Decisions, b.Decisions}, {"candles", a.Candles, b.Candles}, {"stats", a.Stats, b.Stats},
		{"legs", a.Legs, b.Legs}, {"range", [2]time.Time{a.Range.From, a.Range.To}, [2]time.Time{b.Range.From, b.Range.To}},
		{"params", a.Params, b.Params}, {"costs", a.Costs, b.Costs},
	}
	for _, p := range parts {
		if x, y := fmt.Sprintf("%+v", p.x), fmt.Sprintf("%+v", p.y); x != y {
			n := min(len(x), len(y))
			i := 0
			for i < n && x[i] == y[i] {
				i++
			}
			lo := max(0, i-200)
			return fmt.Sprintf("%s differ at %d:\n  run:    ...%s\n  replay: ...%s", p.name, i, x[lo:min(len(x), i+200)], y[lo:min(len(y), i+200)])
		}
	}
	return ""
}

// probe is a test playbook that uses every kind of signal: market buys
// and sells, limit and stop orders with expiry, stops moved to break-even
// and closes on time, up to two positions at once. It is not a strategy.
type probe struct{ n int }

func (*probe) Name() string           { return "probe" }
func (*probe) Timeframes() []string   { return []string{"M15", "H1"} }
func (*probe) Warmup() int            { return 20 }
func (*probe) MaxOpen() int           { return 2 }
func (p *probe) OnStart(bt.StartInfo) { p.n = 0 }
func (p *probe) OnCandle(c *bt.Context) bt.Signal {
	p.n++
	tf := c.Timeframes()[0]
	atr, px := c.ATR(tf, 14), c.Close(tf)
	if math.IsNaN(atr) || atr <= 0 {
		return bt.Wait
	}
	var sigs []bt.Signal
	for _, q := range c.Positions() {
		switch {
		case c.Time().Sub(q.OpenTime) > 3*time.Hour:
			sigs = append(sigs, bt.CloseID(q.ID, "time"))
		case q.Side == bt.Long && px-q.Entry > atr && q.Stop < q.Entry:
			sigs = append(sigs, bt.MoveStopID(q.ID, q.Entry))
		case q.Side == bt.Short && q.Entry-px > atr && q.Stop > q.Entry:
			sigs = append(sigs, bt.MoveStopID(q.ID, q.Entry))
		}
	}
	if len(c.Positions())+len(c.Orders()) < 2 {
		switch p.n % 7 {
		case 0:
			sigs = append(sigs, bt.Buy(px-1.5*atr, px+2*atr))
		case 3:
			sigs = append(sigs, bt.Sell(px+1.5*atr, px-2*atr))
		case 5:
			sigs = append(sigs, bt.BuyLimit(px-0.5*atr, px-2*atr, px+1.5*atr).Expire(4).Tag("dip"))
		case 6:
			sigs = append(sigs, bt.SellStop(px-0.7*atr, px+atr, px-2*atr).Expire(3).Tag("break"))
		}
	}
	return bt.Do(sigs...)
}
