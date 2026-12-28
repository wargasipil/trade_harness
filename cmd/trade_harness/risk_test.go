package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
	"github.com/wargasipil/trade_harness/risk"
)

func riskCLI(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	err := app(strings.NewReader(stdin), &out, &errb).Run(context.Background(), append([]string{"trade_harness"}, args...))
	return out.String() + errb.String(), err
}

const cliMenu = `{"regimes":["range","unclear"],"tracks":{"m15":{"range":["range_fade"]},"scalp":{"range":["dip_fade"]}}}`

func TestRiskCommands(t *testing.T) {
	data := t.TempDir()
	d := "--data=" + data
	rdir := risk.Dir(data)

	out, err := riskCLI(t, "", d, "risk", "show")
	if err != nil || !strings.Contains(out, "defaults (no config.json)") || !strings.Contains(out, "kill switch: off") ||
		!strings.Contains(out, "track scalp: max open 1, max spread 0.35, session 20:00-24:00, stop after 3 losses in a row, max 10 entries a session") {
		t.Fatalf("show: %v\n%s", err, out)
	}

	// A dry run from a file: permission files in <data>/permission.
	now := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	pdir := risk.PermissionDir(data)
	os.MkdirAll(pdir, 0o755)
	os.WriteFile(filepath.Join(pdir, "menu.json"), []byte(cliMenu), 0o644)
	os.WriteFile(filepath.Join(pdir, "m15.json"), []byte(`{"track":"m15","regime":"range","allowed":["range_fade"],"bias":"both","size_mult":1,
		"valid_until":"2026-12-02T04:00:00Z","created_at":"2026-12-02T02:59:00Z","why":"test","source":"manual"}`), 0o644)
	prop := filepath.Join(t.TempDir(), "p.json")
	write := func(sl string) {
		os.WriteFile(prop, []byte(`{
		  "proposal": {"track":"m15","playbook":"range_fade","instrument":"XAUUSD","side":"buy","sl":`+sl+`},
		  "account": {"currency":"USD","balance":1000,"equity":1000},
		  "quotes": [{"instrument":"XAUUSD","time":"`+now.Format(time.RFC3339)+`","bid":2000,"ask":2000.2}]
		}`), 0o644)
	}
	write("1995.2")
	out, err = riskCLI(t, "", d, "risk", "check", "--file", prop)
	if err != nil || !strings.Contains(out, "ALLOWED m15/range_fade buy XAUUSD sl 1995.2 -> 0.01 lots") {
		t.Fatalf("check allowed: %v\n%s", err, out)
	}
	write("0")
	out, err = riskCLI(t, "", d, "risk", "check", "--file", prop)
	if err == nil || !strings.Contains(out, "REFUSED (sl_required)") {
		t.Fatalf("check refused: %v\n%s", err, out)
	}

	// Kill, then a dry run is refused by it.
	if out, err = riskCLI(t, "", d, "risk", "kill", "--reason", "news spike"); err != nil || !strings.Contains(out, "TRIPPED") {
		t.Fatalf("kill: %v %s", err, out)
	}
	write("1995.2")
	if out, err = riskCLI(t, "", d, "risk", "check", "--file", prop); err == nil || !strings.Contains(out, "(kill_switch)") {
		t.Fatalf("check after kill: %v %s", err, out)
	}
	if out, _ = riskCLI(t, "", d, "risk", "show"); !strings.Contains(out, "kill switch: TRIPPED") || !strings.Contains(out, "news spike") ||
		!strings.Contains(out, "REFUSED (kill_switch)") {
		t.Fatalf("show after kill:\n%s", out)
	}

	// Reset needs the typed word; anything else keeps it tripped.
	for _, in := range []string{"", "reset\n", "yes\n", "RESET it\n"} {
		if _, err = riskCLI(t, in, d, "risk", "reset", "--note", "checked"); err == nil {
			t.Fatalf("reset with %q went through", in)
		}
		if k, _ := risk.ReadKill(rdir); !k.Tripped {
			t.Fatalf("reset with %q cleared it", in)
		}
	}
	if _, err = riskCLI(t, "RESET\n", d, "risk", "reset"); err == nil {
		t.Fatal("reset without --note")
	}
	out, err = riskCLI(t, "RESET\n", d, "risk", "reset", "--note", "spike over, checked by hand")
	if err != nil || !strings.Contains(out, "cleared") {
		t.Fatalf("reset: %v %s", err, out)
	}
	k, _ := risk.ReadKill(rdir)
	log, _ := risk.ReadKillLog(rdir)
	if k.Tripped || k.ResetNote != "spike over, checked by hand" || len(log) != 2 || log[1].Event != "reset" {
		t.Fatalf("after reset: %+v %+v", k, log)
	}
	if out, err = riskCLI(t, "", d, "risk", "check", "--file", prop); err != nil {
		t.Fatalf("check after reset: %v %s", err, out)
	}

	// An invalid config names its fields and stops the engine.
	os.WriteFile(filepath.Join(rdir, risk.FileConfig), []byte(`{"max_lot": 0, "risk_percent": 9}`), 0o644)
	out, _ = riskCLI(t, "", d, "risk", "show")
	if !strings.Contains(out, "CONFIG IS INVALID") || !strings.Contains(out, "max_lot:") || !strings.Contains(out, "risk_percent:") {
		t.Fatalf("invalid config:\n%s", out)
	}
	if _, err = riskCLI(t, "", d, "risk", "check", "--file", prop); err == nil {
		t.Fatal("check ran on an invalid config")
	}
}

func TestRiskCheckAccount(t *testing.T) {
	data := t.TempDir()
	d := "--data=" + data
	if out, err := riskCLI(t, "", d, "sim", "new", "T", "--mode", "tick", "--balance", "1000"); err != nil {
		t.Fatalf("sim new: %v %s", err, out)
	}
	prop := filepath.Join(t.TempDir(), "p.json")
	os.WriteFile(prop, []byte(`{"proposal": {"track":"m15","playbook":"range_fade","instrument":"XAUUSD","side":"buy","sl":1995}}`), 0o644)
	out, err := riskCLI(t, "", d, "risk", "check", "--file", prop, "--account", "T")
	if err == nil || !strings.Contains(err.Error(), "seen no quotes") {
		t.Fatalf("an account without quotes: %v %s", err, out)
	}
	// Give it a quote and an open m15 position (as a tick replay would).
	now := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	gold, _ := sim.DefaultInstrument("XAUUSD")
	acc, _ := sim.NewTick(sim.TickConfig{Account: "T", Balance: 1000, Instruments: []bt.Instrument{gold}, Latency: sim.LatencyNone})
	acc.Feed(broker.Quote{Instrument: "XAUUSD", Time: now, Bid: 2000, Ask: 2000.2})
	acc.Market(context.Background(), broker.MarketOrder{Instrument: "XAUUSD", Side: broker.Buy, Lots: 0.01, SL: 1990, Tag: "m15/range_fade"})
	store := sim.NewStore(filepath.Join(data, "sim"))
	st, _ := store.Load("T")
	ts := acc.State()
	st.Tick, st.Last = &ts, now
	if err := store.Save(st); err != nil {
		t.Fatal(err)
	}
	pdir := risk.PermissionDir(data)
	os.MkdirAll(pdir, 0o755)
	os.WriteFile(filepath.Join(pdir, "menu.json"), []byte(cliMenu), 0o644)
	os.WriteFile(filepath.Join(pdir, "m15.json"), []byte(`{"track":"m15","regime":"range","allowed":["range_fade"],"bias":"both","size_mult":1,
		"valid_until":"2026-12-02T04:00:00Z","created_at":"2026-12-02T02:59:00Z","why":"test","source":"manual"}`), 0o644)
	out, err = riskCLI(t, "", d, "risk", "check", "--file", prop, "--account", "T")
	if err == nil || !strings.Contains(out, "(max_open_track)") {
		t.Fatalf("account with an open m15 position: %v %s", err, out)
	}
	// The account itself is untouched by the dry run.
	if st2, _ := store.Load("T"); len(st2.Tick.Positions) != 1 || len(st2.Tick.Orders) != 0 {
		t.Fatalf("account changed: %+v", st2.Tick)
	}
}
