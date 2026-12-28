package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wargasipil/trade_harness/agent"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
	"github.com/wargasipil/trade_harness/gen/trade_harness/v1/trade_harnessv1connect"
	"github.com/wargasipil/trade_harness/recorder"
	"github.com/wargasipil/trade_harness/risk"
	"github.com/wargasipil/trade_harness/web"
)

// now is the fixtures' clock: Monday 2026-12-28 10:00 UTC (17:00 WIB).
var now = time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)

// Fixture sizes.
const (
	nTicksToday     = 30
	nTicksYesterday = 20
	nGaps           = 7
	nCandlesDec     = 30
	nCandlesNov     = 10
	nTrades         = 120
	nEquity         = 1200
	nDecisions      = 30
	inst            = recorder.DefaultInstrument
)

// fixture writes a data dir the way the earlier phases do: the recorder's
// files (status.json, tick days, candle months, gaps), a candle-mode and a
// tick-mode simulated account through sim.Store, risk state and decisions
// through the risk package's writers, and session logs through agent.Log.
func fixture(t *testing.T) string {
	t.Helper()
	data := t.TempDir()
	writeRecorder(t, data)
	writeSim(t, data)
	writeRisk(t, data)
	writeSessions(t, data)
	return data
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func jsonl[T any](t *testing.T, xs []T) string {
	t.Helper()
	var b strings.Builder
	for _, x := range xs {
		j, err := json.Marshal(x)
		if err != nil {
			t.Fatal(err)
		}
		b.Write(j)
		b.WriteByte('\n')
	}
	return b.String()
}

// writeRecorder writes the recorder's file layout (docs/recorder.md) and
// reads it back with recorder.Open, so a format change fails here first.
func writeRecorder(t *testing.T, data string) {
	t.Helper()
	dir := filepath.Dir(recorder.StatusPath(data, inst))
	tick := func(at time.Time, i int) recorder.Tick {
		return recorder.Tick{Time: at.Add(-50 * time.Millisecond), Arrival: at, Bid: 2600 + float64(i)/10, Ask: 2600.2 + float64(i)/10}
	}
	var today, yday []recorder.Tick
	for i := range nTicksYesterday {
		yday = append(yday, tick(now.Add(-24*time.Hour+time.Duration(i)*time.Minute), i))
	}
	for i := range nTicksToday {
		today = append(today, tick(now.Add(-time.Hour+time.Duration(i)*time.Second), 100+i))
	}
	writeFile(t, filepath.Join(dir, "ticks", "2026-12-27.jsonl"), jsonl(t, yday))
	writeFile(t, filepath.Join(dir, "ticks", "2026-12-28.jsonl"), jsonl(t, today))

	var gaps []recorder.Gap
	for i := range nGaps {
		s := now.Add(-time.Duration(nGaps-i) * time.Hour)
		gaps = append(gaps, recorder.Gap{Instrument: inst, Start: s, End: s.Add(2 * time.Minute), Seconds: 120, OpenSeconds: 120,
			Reason: recorder.ReasonNoTicks, Detail: fmt.Sprintf("gap %d", i)})
	}
	writeFile(t, filepath.Join(dir, "gaps.jsonl"), jsonl(t, gaps))

	candles := func(start time.Time, n int) string {
		var b strings.Builder
		b.WriteString("time,bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,volume\n")
		for i := range n {
			p := 2600 + float64(i)
			fmt.Fprintf(&b, "%s,%g,%g,%g,%g,%g,%g,%g,%g,%d\n", start.Add(time.Duration(i)*15*time.Minute).Format(time.RFC3339),
				p, p+2, p-1, p+1, p+0.2, p+2.2, p-0.8, p+1.2, 100+i)
		}
		return b.String()
	}
	writeFile(t, filepath.Join(dir, "candles", "M15", "2026-11.csv"), candles(time.Date(2026, 11, 30, 21, 0, 0, 0, time.UTC), nCandlesNov))
	writeFile(t, filepath.Join(dir, "candles", "M15", "2026-12.csv"), candles(time.Date(2026, 12, 28, 2, 0, 0, 0, time.UTC), nCandlesDec))

	last := today[len(today)-1]
	st := recorder.Status{Instrument: inst, Updated: now.Add(-5 * time.Second), Started: now.Add(-2 * time.Hour), PID: 4242,
		Running: true, Connected: true, ConnectedSince: now.Add(-2 * time.Hour), MarketOpen: true, HoursKnown: true,
		LastTick: &last, Day: "2026-12-28", TicksToday: nTicksToday, GapsToday: 3,
		LastCandle: map[string]time.Time{"M15": time.Date(2026, 12, 28, 9, 15, 0, 0, time.UTC)}}
	b, _ := json.MarshalIndent(st, "", "  ")
	writeFile(t, recorder.StatusPath(data, inst), string(b))

	// Read back with the recorder's own reader.
	store := recorder.Open(data)
	count := func(seq func(func(recorder.Tick, error) bool)) (n int) {
		for _, err := range seq {
			if err != nil {
				t.Fatal(err)
			}
			n++
		}
		return n
	}
	if n := count(store.Ticks(inst, now.Add(-48*time.Hour), now)); n != nTicksToday+nTicksYesterday {
		t.Fatalf("recorder reads %d fixture ticks", n)
	}
	n := 0
	for _, err := range store.Candles(inst, recorder.M15, time.Time{}.AddDate(2000, 0, 0), now) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	if n != nCandlesNov+nCandlesDec {
		t.Fatalf("recorder reads %d fixture candles", n)
	}
}

func writeSim(t *testing.T, data string) {
	t.Helper()
	st := sim.NewStore(filepath.Join(data, "sim"))
	if err := st.Create(sim.State{ID: "A", Mode: sim.ModeCandle, Currency: "USD", Leverage: 200, Balance: 1000, Note: "A: candle"}, false); err != nil {
		t.Fatal(err)
	}
	var trades []broker.Trade
	for i := range nTrades {
		c := now.Add(-time.Duration(nTrades-i) * time.Hour)
		trades = append(trades, broker.Trade{PositionID: int64(i + 1), Instrument: "XAUUSD", Side: broker.Buy, Lots: 0.01, Entry: 2600,
			Exit: 2601, OpenTime: c.Add(-30 * time.Minute), CloseTime: c, Net: float64(i), Reason: "tp", Tag: "m15/test"})
	}
	if err := sim.Append(st, "A", sim.FileTrades, trades...); err != nil {
		t.Fatal(err)
	}
	var eq []sim.EquityPoint
	for i := range nEquity {
		eq = append(eq, sim.EquityPoint{Time: now.Add(-time.Duration(nEquity-i) * time.Minute), Balance: 1000 + float64(i), Equity: 1000 + float64(i)})
	}
	if err := sim.Append(st, "A", sim.FileEquity, eq...); err != nil {
		t.Fatal(err)
	}
	if err := sim.Append(st, "A", sim.FileRuns, sim.Run{Playbook: "moving_average", Instrument: "XAUUSD", Timeframes: []string{"M15"},
		From: now.Add(-nTrades * time.Hour), To: now, Data: "recorded", Risk: 1, StartBalance: 1000, EndBalance: 1100, Trades: nTrades, RanAt: now}); err != nil {
		t.Fatal(err)
	}
	a, err := st.Load("A")
	if err != nil {
		t.Fatal(err)
	}
	a.Balance, a.Equity, a.Trades, a.NetProfit, a.Last = 1100, 1100, nTrades, 100, now
	if err := st.Save(a); err != nil {
		t.Fatal(err)
	}

	if err := st.Create(sim.State{ID: "T", Mode: sim.ModeTick, Currency: "USD", Leverage: 200, Balance: 500}, false); err != nil {
		t.Fatal(err)
	}
	tk, err := st.Load("T")
	if err != nil {
		t.Fatal(err)
	}
	q := broker.Quote{Instrument: "XAUUSDm", Time: now, Bid: 2650, Ask: 2650.2}
	tk.Open = 2
	tk.Tick = &sim.TickState{Balance: 500, NextID: 10, Last: now, Quotes: map[string]broker.Quote{"XAUUSDm": q},
		Positions: []sim.PosState{
			{Position: broker.Position{ID: 3, Instrument: "XAUUSDm", Side: broker.Buy, Lots: 0.02, Entry: 2640, SL: 2630, OpenTime: now.Add(-time.Hour), Profit: 20, Tag: "m15/pullback"}},
			{Position: broker.Position{ID: 5, Instrument: "XAUUSDm", Side: broker.Sell, Lots: 0.01, Entry: 2655, SL: 2660, OpenTime: now.Add(-time.Minute), Profit: 4.8, Tag: "scalp/rip_fade"}, Closing: true},
		},
		Orders: []broker.Order{{ID: 9, Kind: broker.OrderOpen, Type: "market", Instrument: "XAUUSDm", Side: broker.Buy, Lots: 0.01, SL: 2640, Placed: now, FillAfter: now.Add(300 * time.Millisecond)}}}
	if err := st.Save(tk); err != nil {
		t.Fatal(err)
	}
}

func writeRisk(t *testing.T, data string) {
	t.Helper()
	dir := risk.Dir(data)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st := risk.State{Updated: now, Day: "2026-12-28", DayStart: now.Add(-17 * time.Hour), DayStartEquity: 1000, Equity: 990, DayLoss: 10,
		MaxDailyLoss: 30, EntriesToday: 4, Sessions: map[string]risk.SessionState{"scalp": {Key: "2026-12-27T20:00", Trades: 3, ConsecutiveLosses: 2}}}
	if err := risk.WriteJSONAtomic(filepath.Join(dir, risk.FileState), st); err != nil {
		t.Fatal(err)
	}
	kinds := []string{risk.KindOpen, "modify", "close"}
	for i := range nDecisions {
		d := risk.Decision{Time: now.Add(-time.Duration(nDecisions-i) * time.Minute), Kind: kinds[i%3], Allowed: i%2 == 0, Rule: "ok", DayLoss: 1}
		if !d.Allowed {
			d.Rule, d.Reason = risk.CodeKill, "kill switch tripped"
		}
		if d.Kind == risk.KindOpen {
			d.Proposal = &risk.Proposal{Track: "m15", Playbook: "pullback", Instrument: "XAUUSDm", Side: broker.Buy, SL: 2600}
			d.Quote = &broker.Quote{Instrument: "XAUUSDm", Bid: 2610, Ask: 2610.2}
			d.Lots = 0.01 * float64(i+1)
		}
		if err := risk.AppendJSONL(filepath.Join(dir, risk.FileDecisions), d); err != nil {
			t.Fatal(err)
		}
	}
}

// sessionIDs of the fixture, oldest first.
var fixtureSessions = []string{"20261227-080000-aaaa0001", "20261228-090000-aaaa0002", "20261228-093000-aaaa0003"}

func writeSessions(t *testing.T, data string) {
	t.Helper()
	dir := filepath.Join(data, "sessions")
	for i, id := range fixtureSessions {
		log, err := agent.OpenLog(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		start, _ := time.Parse("20060102-150405", id[:15])
		ev := func(off time.Duration, turn int, kind string, payload any, u *agent.Usage) {
			b, _ := json.Marshal(payload)
			if err := log.Write(agent.Event{Time: start.Add(off), Session: id, Turn: turn, Kind: kind, Payload: b, Usage: u}); err != nil {
				t.Fatal(err)
			}
		}
		ev(0, 1, agent.KindUser, map[string]string{"text": fmt.Sprintf("question %d", i)}, nil)
		ev(time.Second, 1, agent.KindModel, map[string]any{"text": "", "tool_calls": 1}, &agent.Usage{Calls: 1, Duration: 4 * time.Second, InputTokens: 100})
		ev(2*time.Second, 1, agent.KindToolCall, map[string]any{"name": "clock"}, nil)
		ev(3*time.Second, 1, agent.KindToolResult, map[string]any{"result": "17:00 WIB"}, nil)
		ev(4*time.Second, 2, agent.KindModel, map[string]any{"text": "It is 17:00 WIB."}, &agent.Usage{Calls: 1, Duration: 6 * time.Second, OutputTokens: 20})
		ev(5*time.Second, 2, agent.KindFinal, map[string]any{"text": "It is 17:00 WIB."}, &agent.Usage{Calls: 2, Duration: 10 * time.Second})
		if i == 0 {
			ev(6*time.Second, 2, agent.KindError, map[string]string{"error": "agent: call budget spent"}, nil)
		}
		log.Close()
		// The usage scan skips files not written on the clock's day.
		mt := start.Add(time.Minute)
		if err := os.Chtimes(log.Path(), mt, mt); err != nil {
			t.Fatal(err)
		}
	}
	day := now.Local().Format("2006-01-02")
	writeFile(t, filepath.Join(data, "claude", "usage.json"), fmt.Sprintf(`{"day":%q,"calls":7}`, day))
}

// harness is a test server over a fixture data dir with the generated
// clients.
type harness struct {
	data string
	srv  *Server
	http *httptest.Server

	recorder trade_harnessv1connect.RecorderServiceClient
	sim      trade_harnessv1connect.SimServiceClient
	risk     trade_harnessv1connect.RiskServiceClient
	agent    trade_harnessv1connect.AgentServiceClient
	harness  trade_harnessv1connect.HarnessServiceClient
}

func newHarness(t *testing.T, data string) *harness {
	t.Helper()
	srv, err := New(Config{Data: data, Version: "test", Now: func() time.Time { return now }, Web: web.FS(), WebKind: web.Kind(),
		minInterval: 10 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	// httptest listens on 127.0.0.1 only (no firewall prompt).
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	c := http.DefaultClient
	return &harness{data: data, srv: srv, http: hs,
		recorder: trade_harnessv1connect.NewRecorderServiceClient(c, hs.URL),
		sim:      trade_harnessv1connect.NewSimServiceClient(c, hs.URL),
		risk:     trade_harnessv1connect.NewRiskServiceClient(c, hs.URL),
		agent:    trade_harnessv1connect.NewAgentServiceClient(c, hs.URL),
		harness:  trade_harnessv1connect.NewHarnessServiceClient(c, hs.URL),
	}
}
