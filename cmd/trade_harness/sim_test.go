package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
)

func simCLI(t *testing.T, args ...string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	err := app(strings.NewReader(""), &out, &errb).Run(context.Background(), append([]string{"trade_harness"}, args...))
	return out.String() + errb.String(), err
}

// writeM15 writes a seeded random walk of M15 bid/ask candles (weekdays
// only) in san_backtest's CSV format.
func writeM15(t *testing.T, dir, name string, start time.Time, days int) {
	r := rand.New(rand.NewPCG(7, 9))
	var b strings.Builder
	b.WriteString("time,open,high,low,close,ask_open,ask_high,ask_low,ask_close,volume\n")
	px := 2300.0
	for k := 0; k < days*96; k++ {
		ts := start.Add(time.Duration(k) * 15 * time.Minute)
		if wd := ts.Weekday(); wd == time.Saturday || wd == time.Sunday {
			continue
		}
		o := px
		c := o + r.NormFloat64()*1.2
		hi, lo := math.Max(o, c)+r.Float64()*0.5, math.Min(o, c)-r.Float64()*0.5
		sp := 0.2
		fmt.Fprintf(&b, "%s,%.3f,%.3f,%.3f,%.3f,%.3f,%.3f,%.3f,%.3f,100\n", ts.Format(time.RFC3339), o, hi, lo, c, o+sp, hi+sp, lo+sp, c+sp)
		px = c
	}
	if err := os.WriteFile(filepath.Join(dir, name+"_M15.csv"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSimCommands(t *testing.T) {
	data, csv := t.TempDir(), t.TempDir()
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	writeM15(t, csv, "XAUUSDm", start, 30)
	d := "--data=" + data

	if out, err := simCLI(t, d, "sim", "ls"); err != nil || !strings.Contains(out, "no simulated accounts") {
		t.Fatalf("ls empty: %v %s", err, out)
	}
	if out, err := simCLI(t, d, "sim", "new", "A", "--balance", "1000", "--note", "test"); err != nil || !strings.Contains(out, "created candle account A") {
		t.Fatalf("new: %v %s", err, out)
	}
	if _, err := simCLI(t, d, "sim", "new", "A"); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Errorf("second new: %v", err)
	}
	if _, err := simCLI(t, d, "sim", "new", "../x"); err == nil {
		t.Error("a path as an account id was taken")
	}
	out, err := simCLI(t, d, "sim", "replay", "A", "--playbook", "moving_average", "--tf", "M15", "--from", "2026-06-05", "--to", "2026-06-30",
		"--csv", csv)
	if err != nil {
		t.Fatalf("replay: %v %s", err, out)
	}
	t.Log(out)

	// The account holds exactly what san_backtest.Run gives.
	in, _ := sim.DefaultInstrument("XAUUSDm")
	reg := sim.Playbooks()
	s, _ := reg.New("moving_average")
	run, err := bt.Run(context.Background(), bt.Config{Strategy: s, Instrument: "XAUUSDm", Data: &bt.CSV{Dir: csv, Instruments: map[string]bt.Instrument{"XAUUSDm": in}},
		From: time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC), To: time.Date(2026, 6, 30, 0, 0, 0, 0, time.UTC), Balance: 1000, Risk: 1, Cache: "off",
		Timeframes: []string{"M15"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Trades) < 3 {
		t.Fatalf("only %d trades: the check proves too little", len(run.Trades))
	}
	st := sim.NewStore(filepath.Join(data, "sim"))
	acc, err := st.Load("A")
	if err != nil {
		t.Fatal(err)
	}
	trades, _ := sim.Read[broker.Trade](st, "A", sim.FileTrades)
	fills, _ := sim.Read[broker.Fill](st, "A", sim.FileFills)
	runs, _ := sim.Read[sim.Run](st, "A", sim.FileRuns)
	eq, _ := sim.Read[sim.EquityPoint](st, "A", sim.FileEquity)
	want := run.Equity[len(run.Equity)-1].Balance
	if len(trades) != len(run.Trades) || len(fills) != 2*len(run.Trades) || len(runs) != 1 || len(eq) != len(run.Equity) ||
		math.Abs(acc.Balance-want) > 1e-9 || acc.Trades != len(run.Trades) || acc.Last.IsZero() {
		t.Fatalf("account %+v: %d trades %d fills %d runs %d equity; run %d trades, balance %v", acc, len(trades), len(fills), len(runs), len(eq),
			len(run.Trades), want)
	}
	for i := range trades {
		if trades[i] != sim.TradeOf(run.Trades[i]) {
			t.Fatalf("trade %d differs:\n%+v\n%+v", i, trades[i], sim.TradeOf(run.Trades[i]))
		}
	}

	// A second replay may not go back before the data it already has.
	if _, err := simCLI(t, d, "sim", "replay", "A", "-p", "moving_average", "--from", "2026-06-10", "--to", "2026-06-20", "--csv", csv); err == nil ||
		!strings.Contains(err.Error(), "already has data up to") {
		t.Errorf("overlapping replay: %v", err)
	}
	if _, err := simCLI(t, d, "sim", "replay", "A", "-p", "nope", "--from", "2026-07-01", "--csv", csv); err == nil {
		t.Error("unknown playbook ran")
	}

	out, err = simCLI(t, d, "sim", "ls")
	if err != nil || !strings.Contains(out, "A") || !strings.Contains(out, fmt.Sprintf("%.2f", want)) {
		t.Errorf("ls: %v\n%s", err, out)
	}
	out, err = simCLI(t, d, "sim", "show", "A", "--trades", "3")
	if err != nil || !strings.Contains(out, "moving_average") || !strings.Contains(out, "last 3 trades") {
		t.Errorf("show: %v\n%s", err, out)
	}
	out, err = simCLI(t, d, "sim", "show", "A", "--json")
	var back sim.State
	if err != nil || json.Unmarshal([]byte(out), &back) != nil || back.ID != "A" {
		t.Errorf("show --json: %v\n%s", err, out)
	}

	// A tick account cannot take candle replays.
	simCLI(t, d, "sim", "new", "T", "--mode", "tick")
	if _, err := simCLI(t, d, "sim", "replay", "T", "-p", "moving_average", "--from", "2026-06-05", "--csv", csv); err == nil ||
		!strings.Contains(err.Error(), "tick mode") {
		t.Errorf("replay into tick account: %v", err)
	}
	if out, err := simCLI(t, d, "sim", "playbooks"); err != nil || !strings.Contains(out, "dip_fade_m1") || !strings.Contains(out, "moving_average") {
		t.Errorf("playbooks: %v %s", err, out)
	}
	if _, err := simCLI(t, d, "sim", "new", "A", "--force", "--balance", "500"); err != nil {
		t.Fatal(err)
	}
	if acc, _ := st.Load("A"); acc.Balance != 500 || acc.Trades != 0 {
		t.Errorf("forced new: %+v", acc)
	}
	if tr, _ := sim.Read[broker.Trade](st, "A", sim.FileTrades); len(tr) != 0 {
		t.Errorf("forced new kept %d trades", len(tr))
	}
}
