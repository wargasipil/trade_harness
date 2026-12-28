package recorder

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	exness "github.com/wargasipil/san_exness"
	"github.com/wargasipil/san_exness/exnesstest"
)

// fakeExness is a small fake Access Point for the recorder: instrument
// conditions, candles, and the ticks WebSocket. exnesstest has no streams,
// so this follows the idea of san_exness's own stream tests: accept the
// handshake with Exness's subprotocol, read the subscription, then send
// what the test pushes. Signatures are not checked here (san_exness's own
// tests do that); only the real client and its wire format are used.
type fakeExness struct {
	t   *testing.T
	srv *httptest.Server

	sessions []exness.InstrumentSession
	ticks    chan string   // messages for the open ticks connection
	drop     chan struct{} // closes the open ticks connection
	conns    atomic.Int32

	mu    sync.Mutex
	subs  []string // the first message of each ticks connection
	calls []string // every request, "GET /v1/..."
}

// goldSessions: Monday 00:05 to Friday 21:55 UTC with a daily break from
// 21:59 to 23:01, roughly what Exness lists for gold.
var goldSessions = []exness.InstrumentSession{
	{TradeMode: "enabled", WeekStartTime: "1 00:05:00", WeekEndTime: "1 21:59:00"},
	{TradeMode: "enabled", WeekStartTime: "1 23:01:00", WeekEndTime: "2 21:59:00"},
	{TradeMode: "enabled", WeekStartTime: "2 23:01:00", WeekEndTime: "3 21:59:00"},
	{TradeMode: "enabled", WeekStartTime: "3 23:01:00", WeekEndTime: "4 21:59:00"},
	{TradeMode: "enabled", WeekStartTime: "4 23:01:00", WeekEndTime: "5 21:55:00"},
}

func newFakeExness(t *testing.T) *fakeExness {
	f := &fakeExness{t: t, sessions: goldSessions, ticks: make(chan string, 64), drop: make(chan struct{}, 1)}
	f.srv = httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

// client is a real san_exness client pointed at the fake.
func (f *fakeExness) client() *exness.Client {
	c, err := exness.New(exness.Config{APIKey: exnesstest.APIKey, PrivateKey: exnesstest.PrivateKey, AccountID: exnesstest.Account,
		AccessPoint: f.srv.URL, HTTPClient: f.srv.Client()})
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

func (f *fakeExness) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.calls = append(f.calls, r.Method+" "+r.URL.Path)
	f.mu.Unlock()
	p := r.URL.Path
	switch {
	case r.Method == "GET" && strings.HasSuffix(p, "/ws/ticks"):
		f.serveTicks(w, r)
	case r.Method == "GET" && strings.HasPrefix(p, "/v1/configuration/") && strings.HasSuffix(p, "/conditions"):
		parts := strings.Split(p, "/")
		writeJSON(w, exness.InstrumentCondition{Instrument: parts[len(parts)-2], PointDigits: 3, ContractSize: "100",
			VolumeMin: "0.01", VolumeMax: "200", VolumeStep: "0.01", QuoteCurrency: "USD", TradeMode: "enabled", TradeSessions: f.sessions})
	case r.Method == "GET" && strings.HasPrefix(p, "/v1/market-data/") && strings.HasSuffix(p, "/candles"):
		f.serveCandles(w, r)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (f *fakeExness) serveTicks(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{exness.Subprotocol}})
	if err != nil {
		f.t.Error(err)
		return
	}
	defer conn.CloseNow()
	_, first, err := conn.Read(r.Context())
	if err != nil {
		return
	}
	f.mu.Lock()
	f.subs = append(f.subs, string(first))
	f.mu.Unlock()
	conn.Write(r.Context(), websocket.MessageText, []byte(`{"id":"ack","code":"200"}`))
	f.conns.Add(1)
	ctx := conn.CloseRead(r.Context()) // done when the client goes
	for {
		select {
		case <-ctx.Done():
			return
		case <-f.drop:
			conn.Close(websocket.StatusGoingAway, "fake drop")
			return
		case m := <-f.ticks:
			if err := conn.Write(ctx, websocket.MessageText, []byte(m)); err != nil {
				return
			}
		}
	}
}

// serveCandles answers flat candles every timeframe from two candles
// before from (an overlap the recorder must drop) up to and including to
// (a candle that may still be forming, which it must drop too).
func (f *fakeExness) serveCandles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	tf := Timeframe(q.Get("timeframe"))
	d, ok := Duration(tf)
	from, err1 := time.Parse(time.RFC3339, q.Get("from"))
	to, err2 := time.Parse(time.RFC3339, q.Get("to"))
	if !ok || err1 != nil || err2 != nil || q.Get("price_type") != "both" {
		f.t.Errorf("candles query %s", r.URL.RawQuery)
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	var out []map[string]any
	for at := from.Add(-2 * d); !at.After(to); at = at.Add(d) {
		p := 2600 + float64(at.Unix()%86400)/60 // minute of the day, so rows differ
		side := func(p float64) map[string]float64 {
			return map[string]float64{"open": p, "high": p + 1, "low": p - 1, "close": p + 0.5}
		}
		out = append(out, map[string]any{"time": at.UTC().Format(time.RFC3339), "bid": side(p), "ask": side(p + 0.2), "volume": 7})
	}
	writeJSON(w, map[string]any{"candles": out})
}

// push sends one tick message on the open connection.
func (f *fakeExness) push(instrument string, bid, ask float64, ts time.Time) {
	f.ticks <- `{"instrument":"` + instrument + `","bid":` + fmtF(bid) + `,"ask":` + fmtF(ask) + `,"timestamp":"` + ts.UTC().Format(time.RFC3339Nano) + `"}`
}

func (f *fakeExness) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

// clock is a settable test clock.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock(t time.Time) *clock { return &clock{t: t} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

// start runs a recorder until the returned stop is called (or the test
// ends); stop waits for Run to return.
func start(t *testing.T, cfg Config) (stop func()) {
	t.Helper()
	if cfg.Backfill == 0 {
		cfg.Backfill = 2 * time.Hour
	}
	if cfg.FlushEvery == 0 {
		cfg.FlushEvery = 20 * time.Millisecond
	}
	if cfg.StatusEvery == 0 {
		cfg.StatusEvery = 20 * time.Millisecond
	}
	if cfg.MinBackoff == 0 {
		cfg.MinBackoff, cfg.MaxBackoff = 10*time.Millisecond, 50*time.Millisecond
	}
	cfg.Logf = t.Logf
	r, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	var once sync.Once
	stop = func() {
		once.Do(func() {
			cancel()
			select {
			case err := <-done:
				if err != nil {
					t.Errorf("Run: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Run did not return after cancel")
			}
		})
	}
	t.Cleanup(stop)
	return stop
}

// waitFor polls cond until it holds or 10 s pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		panic(err)
	}
	return t
}

// statusOf reads status.json, false while it does not exist or is
// being replaced.
func statusOf(dir, instrument string) (Status, bool) {
	s, err := ReadStatus(dir, instrument)
	return s, err == nil
}
