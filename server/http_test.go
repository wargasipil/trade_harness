package server

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
	"github.com/wargasipil/trade_harness/risk"
)

func TestAgentService(t *testing.T) {
	h := newHarness(t, fixture(t))
	ctx := context.Background()

	ls, err := h.agent.ListSessions(ctx, req(&pb.ListSessionsRequest{PageSize: 2}))
	if err != nil {
		t.Fatal(err)
	}
	m := ls.Msg
	if m.Total != 3 || len(m.Sessions) != 2 || m.NextPageToken != "2" || m.Sessions[0].Id != fixtureSessions[2] {
		t.Fatalf("ListSessions %+v", m)
	}
	s := m.Sessions[0]
	if s.Events != 6 || s.Turns != 2 || s.Questions != 1 || s.FirstQuestion != "question 2" || s.Usage.Calls != 2 ||
		s.Usage.DurationMs != 10000 || s.Usage.InputTokens != 100 || s.Usage.OutputTokens != 20 {
		t.Fatalf("summary %+v", s)
	}
	ls, _ = h.agent.ListSessions(ctx, req(&pb.ListSessionsRequest{PageSize: 2, PageToken: "2"}))
	if len(ls.Msg.Sessions) != 1 || ls.Msg.Sessions[0].Errors != 1 || ls.Msg.NextPageToken != "" {
		t.Fatalf("second page %+v", ls.Msg)
	}

	gs, err := h.agent.GetSession(ctx, req(&pb.GetSessionRequest{Id: fixtureSessions[0]}))
	if err != nil {
		t.Fatal(err)
	}
	ev := gs.Msg.Events
	if len(ev) != 7 || ev[0].Kind != "user" || ev[6].Kind != "error" || !strings.Contains(ev[3].PayloadJson, "17:00 WIB") ||
		ev[1].Usage.DurationMs != 4000 {
		t.Fatalf("GetSession %d events", len(ev))
	}
	_, err = h.agent.GetSession(ctx, req(&pb.GetSessionRequest{Id: "20990101-000000-ffffffff"}))
	wantCode(t, err, connect.CodeNotFound)
	_, err = h.agent.GetSession(ctx, req(&pb.GetSessionRequest{Id: "../risk/kill"}))
	wantCode(t, err, connect.CodeInvalidArgument)

	u, err := h.agent.GetUsage(ctx, req(&pb.GetUsageRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	// Two sessions are from the clock's local day (2026-12-28); the first
	// one is from the day before.
	g := u.Msg
	if g.CallsToday != 7 || g.MaxCallsPerDay != 300 || g.Logged.Calls != 4 || g.MaxDurationMs != 6000 || g.AvgDurationMs != 5000 ||
		g.CooldownUntil != nil {
		t.Fatalf("GetUsage %+v", g)
	}
}

func TestWatchStatus(t *testing.T) {
	h := newHarness(t, fixture(t))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	st, err := h.harness.WatchStatus(ctx, req(&pb.WatchStatusRequest{IntervalMs: 1}))
	if err != nil {
		t.Fatal(err)
	}
	var got []*pb.WatchStatusResponse
	for st.Receive() {
		got = append(got, st.Msg())
		if len(got) == 1 {
			if err := risk.Trip(risk.Dir(h.data), "watch test", "test", now); err != nil {
				t.Fatal(err)
			}
		}
		if len(got) == 3 {
			break
		}
	}
	if err := st.Err(); err != nil {
		t.Fatal(err)
	}
	cancel()
	st.Close()
	if len(got) != 3 {
		t.Fatalf("%d snapshots", len(got))
	}
	first, last := got[0], got[2]
	if !first.Recorder.Found || first.Risk.DayLoss != 10 || first.Kill.Tripped || first.CallsToday != 7 || len(first.Errors) != 0 {
		t.Fatalf("first snapshot %+v", first)
	}
	if !last.Kill.Tripped || last.Kill.Reason != "watch test" {
		t.Fatalf("last snapshot did not see the trip: %+v", last.Kill)
	}

	// A broken state.json is reported in the snapshot, not by ending it.
	writeFile(t, risk.Dir(h.data)+"/"+risk.FileState, "{broken")
	snap := h.srv.snapshot(inst)
	if len(snap.Errors) != 1 || !strings.HasPrefix(snap.Errors[0], "risk: ") || snap.Recorder == nil {
		t.Fatalf("snapshot errors %v", snap.Errors)
	}
}

func TestHTTP(t *testing.T) {
	h := newHarness(t, fixture(t))

	// Connect JSON, as curl or the browser sends it.
	resp, err := http.Post(h.http.URL+"/trade_harness.v1.SimService/ListAccounts", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	var la struct {
		Accounts []struct {
			ID      string  `json:"id"`
			Balance float64 `json:"balance"`
		} `json:"accounts"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(b, &la) != nil || len(la.Accounts) != 2 || la.Accounts[0].Balance != 1100 {
		t.Fatalf("JSON ListAccounts: %d %s", resp.StatusCode, b)
	}

	// A form post (what a foreign page can send without a preflight) is
	// refused.
	resp, _ = http.Post(h.http.URL+"/trade_harness.v1.RiskService/TripKillSwitch", "text/plain", strings.NewReader(`{"reason":"x"}`))
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Fatalf("text/plain trip: HTTP %d", resp.StatusCode)
	}

	// Host check (DNS rebinding).
	r, _ := http.NewRequest("POST", h.http.URL+"/trade_harness.v1.HarnessService/GetInfo", strings.NewReader("{}"))
	r.Header.Set("Content-Type", "application/json")
	r.Host = "evil.example:7496"
	resp, err = http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("foreign host: HTTP %d", resp.StatusCode)
	}
	for _, host := range []string{"localhost:7496", "127.0.0.1", "[::1]:7496"} {
		if !h.srv.hostAllowed(host) {
			t.Errorf("host %s refused", host)
		}
	}

	// The placeholder page, also for the app's own routes.
	for _, p := range []string{"/", "/accounts/A"} {
		resp, err := http.Get(h.http.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(b), "trade_harness") {
			t.Fatalf("GET %s: %d", p, resp.StatusCode)
		}
	}
	resp, _ = http.Get(h.http.URL + "/missing.js")
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing asset: HTTP %d", resp.StatusCode)
	}

	info, err := h.harness.GetInfo(context.Background(), req(&pb.GetInfoRequest{}))
	if err != nil || info.Msg.Version != "test" || info.Msg.Web != "placeholder" || info.Msg.Remote {
		t.Fatalf("GetInfo %+v %v", info, err)
	}
}

func TestListen(t *testing.T) {
	for _, a := range []string{"0.0.0.0:0", ":0", "192.168.1.5:7496", "example.com:7496"} {
		if _, _, err := Listen(a, false, 0); err == nil || !strings.Contains(err.Error(), "non-loopback") {
			t.Errorf("Listen(%q) = %v, want a refusal", a, err)
		}
	}
	if _, _, err := Listen("127.0.0.1", false, 0); err == nil {
		t.Error("an address without a port was accepted")
	}

	// A taken port moves to the next free one.
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	ln, remote, err := Listen(net.JoinHostPort("localhost", itoa(port)), false, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	got := ln.Addr().(*net.TCPAddr)
	if remote || got.Port == port || got.Port > port+10 || !got.IP.IsLoopback() {
		t.Fatalf("listening on %v (busy %d)", got, port)
	}
	if _, _, err := Listen(net.JoinHostPort("127.0.0.1", itoa(port)), false, 0); err == nil {
		t.Fatal("a taken port with no tries was accepted")
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestServeStops(t *testing.T) {
	data := fixture(t)
	srv, err := New(Config{Data: data})
	if err != nil {
		t.Fatal(err)
	}
	ln, _, err := Listen("127.0.0.1:0", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ctx, ln) }()

	// An open stream must not hold the shutdown.
	url := "http://" + ln.Addr().String()
	r, _ := http.NewRequest("POST", url+"/trade_harness.v1.HarnessService/WatchStatus", strings.NewReader("\x00\x00\x00\x00\x02{}"))
	r.Header.Set("Content-Type", "application/connect+json")
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	buf := make([]byte, 5)
	if _, err := io.ReadFull(resp.Body, buf); err != nil {
		t.Fatalf("no first stream message: %v", err)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(4 * time.Second):
		t.Fatal("Serve did not stop with a stream open")
	}
}
