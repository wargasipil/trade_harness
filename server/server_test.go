package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
)

func req[T any](m *T) *connect.Request[T] { return connect.NewRequest(m) }

// wantCode fails unless err is a Connect error with code c.
func wantCode(t *testing.T, err error, c connect.Code) {
	t.Helper()
	var ce *connect.Error
	if !errors.As(err, &ce) || ce.Code() != c {
		t.Fatalf("error %v, want code %s", err, c)
	}
}

func TestRecorderService(t *testing.T) {
	h := newHarness(t, fixture(t))
	ctx := context.Background()

	insts, err := h.recorder.ListInstruments(ctx, req(&pb.ListInstrumentsRequest{}))
	if err != nil || len(insts.Msg.Instruments) != 1 || insts.Msg.Instruments[0] != inst {
		t.Fatalf("ListInstruments %v %v", insts, err)
	}

	st, err := h.recorder.GetStatus(ctx, req(&pb.GetStatusRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	s := st.Msg
	if !s.Found || s.Stale || s.AgeMs != 5000 || s.Status.Pid != 4242 || s.Status.TicksToday != nTicksToday || !s.Status.Connected ||
		s.Status.LastTick == nil || s.Status.LastCandle["M15"] == nil {
		t.Fatalf("GetStatus %+v", s)
	}
	none, err := h.recorder.GetStatus(ctx, req(&pb.GetStatusRequest{Instrument: "EURUSDm"}))
	if err != nil || none.Msg.Found {
		t.Fatalf("missing instrument: %+v %v", none, err)
	}
	_, err = h.recorder.GetStatus(ctx, req(&pb.GetStatusRequest{Instrument: "../risk"}))
	wantCode(t, err, connect.CodeInvalidArgument)

	// Gaps: newest first, paged 3 at a time.
	var seen []string
	token := ""
	for range 5 {
		g, err := h.recorder.ListGaps(ctx, req(&pb.ListGapsRequest{PageSize: 3, PageToken: token}))
		if err != nil {
			t.Fatal(err)
		}
		if g.Msg.Total != nGaps {
			t.Fatalf("total %d", g.Msg.Total)
		}
		for _, x := range g.Msg.Gaps {
			seen = append(seen, x.Detail)
		}
		if token = g.Msg.NextPageToken; token == "" {
			break
		}
	}
	if len(seen) != nGaps || seen[0] != "gap 6" || seen[nGaps-1] != "gap 0" {
		t.Fatalf("gaps %v", seen)
	}
	g, err := h.recorder.ListGaps(ctx, req(&pb.ListGapsRequest{From: timestamppb.New(now.Add(-150 * time.Minute))}))
	if err != nil || len(g.Msg.Gaps) != 2 {
		t.Fatalf("gaps from: %v %v", g, err)
	}
	_, err = h.recorder.ListGaps(ctx, req(&pb.ListGapsRequest{PageToken: "x"}))
	wantCode(t, err, connect.CodeInvalidArgument)

	// LastTicks crosses the day files and returns oldest first.
	tk, err := h.recorder.LastTicks(ctx, req(&pb.LastTicksRequest{N: 35}))
	if err != nil {
		t.Fatal(err)
	}
	ticks := tk.Msg.Ticks
	if len(ticks) != 35 || ticks[0].Arrival.AsTime().Day() != 27 || ticks[34].Arrival.AsTime().Day() != 28 {
		t.Fatalf("LastTicks %d", len(ticks))
	}
	for i := 1; i < len(ticks); i++ {
		if !ticks[i].Arrival.AsTime().After(ticks[i-1].Arrival.AsTime()) {
			t.Fatalf("ticks out of order at %d", i)
		}
	}
	all, _ := h.recorder.LastTicks(ctx, req(&pb.LastTicksRequest{}))
	if len(all.Msg.Ticks) != nTicksToday+nTicksYesterday {
		t.Fatalf("default n: %d ticks", len(all.Msg.Ticks))
	}
	early, _ := h.recorder.LastTicks(ctx, req(&pb.LastTicksRequest{N: 5, Before: timestamppb.New(now.Add(-time.Hour))}))
	if len(early.Msg.Ticks) != 5 || early.Msg.Ticks[4].Arrival.AsTime().Day() != 27 {
		t.Fatalf("before: %v", early.Msg.Ticks)
	}

	// Candles cross the month files.
	cs, err := h.recorder.Candles(ctx, req(&pb.CandlesRequest{Timeframe: "M15", N: 35}))
	if err != nil {
		t.Fatal(err)
	}
	c := cs.Msg.Candles
	if len(c) != 35 || c[0].Time.AsTime().Month() != time.November || c[4].Time.AsTime().Month() != time.November ||
		c[5].Time.AsTime().Month() != time.December || c[34].Bid.Close != 2630 || c[34].Ask.Close-c[34].Bid.Close < 0.19 {
		t.Fatalf("candles %d %v", len(c), c[0])
	}
	cs, _ = h.recorder.Candles(ctx, req(&pb.CandlesRequest{Timeframe: "M15", N: 500}))
	if len(cs.Msg.Candles) != nCandlesNov+nCandlesDec || cs.Msg.Candles[0].Time.AsTime().Month() != time.November {
		t.Fatalf("all candles %d", len(cs.Msg.Candles))
	}
	_, err = h.recorder.Candles(ctx, req(&pb.CandlesRequest{Timeframe: "D1"}))
	wantCode(t, err, connect.CodeInvalidArgument)
}

func TestSimService(t *testing.T) {
	h := newHarness(t, fixture(t))
	ctx := context.Background()

	ls, err := h.sim.ListAccounts(ctx, req(&pb.ListAccountsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if a := ls.Msg.Accounts; len(a) != 2 || a[0].Id != "A" || a[0].Balance != 1100 || a[0].Trades != nTrades || a[1].Mode != "tick" {
		t.Fatalf("ListAccounts %v", a)
	}

	ga, err := h.sim.GetAccount(ctx, req(&pb.GetAccountRequest{Id: "T"}))
	if err != nil {
		t.Fatal(err)
	}
	m := ga.Msg
	if len(m.Positions) != 2 || m.Positions[0].Tag != "m15/pullback" || !m.Positions[1].Closing || len(m.Orders) != 1 ||
		len(m.Quotes) != 1 || m.Quotes[0].Ask != 2650.2 || m.Account.Open != 2 {
		t.Fatalf("GetAccount T %+v", m)
	}
	ga, err = h.sim.GetAccount(ctx, req(&pb.GetAccountRequest{Id: "A"}))
	if err != nil || len(ga.Msg.Runs) != 1 || ga.Msg.Runs[0].Playbook != "moving_average" || len(ga.Msg.Positions) != 0 {
		t.Fatalf("GetAccount A %v %v", ga, err)
	}
	_, err = h.sim.GetAccount(ctx, req(&pb.GetAccountRequest{Id: "nope"}))
	wantCode(t, err, connect.CodeNotFound)
	_, err = h.sim.GetAccount(ctx, req(&pb.GetAccountRequest{Id: "../risk"}))
	wantCode(t, err, connect.CodeInvalidArgument)

	// Trades: newest first, 50 + 50 + 20.
	var sizes []int
	var first, last int64
	token := ""
	for {
		tr, err := h.sim.ListTrades(ctx, req(&pb.ListTradesRequest{Id: "A", PageToken: token}))
		if err != nil {
			t.Fatal(err)
		}
		if token == "" {
			first = tr.Msg.Trades[0].PositionId
		}
		last = tr.Msg.Trades[len(tr.Msg.Trades)-1].PositionId
		sizes = append(sizes, len(tr.Msg.Trades))
		if token = tr.Msg.NextPageToken; token == "" {
			break
		}
	}
	if len(sizes) != 3 || sizes[0] != 50 || sizes[2] != 20 || first != nTrades || last != 1 {
		t.Fatalf("trade pages %v first %d last %d", sizes, first, last)
	}
	tr, _ := h.sim.ListTrades(ctx, req(&pb.ListTradesRequest{Id: "A", PageSize: 1000, PageToken: "115"}))
	if len(tr.Msg.Trades) != 5 || tr.Msg.NextPageToken != "" {
		t.Fatalf("capped page: %d", len(tr.Msg.Trades))
	}
	tr, _ = h.sim.ListTrades(ctx, req(&pb.ListTradesRequest{Id: "T"}))
	if len(tr.Msg.Trades) != 0 || tr.Msg.Total != 0 {
		t.Fatalf("no trades: %v", tr.Msg)
	}

	eq, err := h.sim.EquityCurve(ctx, req(&pb.EquityCurveRequest{Id: "A"}))
	if err != nil {
		t.Fatal(err)
	}
	p := eq.Msg.Points
	if eq.Msg.Total != nEquity || len(p) != 500 || p[0].Equity != 1000 || p[499].Equity != 1000+nEquity-1 {
		t.Fatalf("equity %d of %d, %v..%v", len(p), eq.Msg.Total, p[0], p[len(p)-1])
	}
	eq, _ = h.sim.EquityCurve(ctx, req(&pb.EquityCurveRequest{Id: "A", MaxPoints: 5000}))
	if len(eq.Msg.Points) != nEquity {
		t.Fatalf("unthinned %d", len(eq.Msg.Points))
	}
}

func TestThin(t *testing.T) {
	xs := make([]int, 10)
	for i := range xs {
		xs[i] = i
	}
	got := thin(xs, 4)
	if len(got) != 4 || got[0] != 0 || got[3] != 9 {
		t.Fatalf("thin %v", got)
	}
	if len(thin(xs, 10)) != 10 || len(thin(xs, 1)) != 10 {
		t.Fatal("no thinning expected")
	}
}

func TestPage(t *testing.T) {
	for _, c := range []struct {
		total     int
		size      int32
		token     string
		start, en int
		next      string
		bad       bool
	}{
		{0, 0, "", 0, 0, "", false},
		{120, 0, "", 0, 50, "50", false},
		{120, 0, "100", 100, 120, "", false},
		{120, 600, "", 0, 120, "", false},
		{10, 3, "9", 9, 10, "", false},
		{10, 3, "99", 10, 10, "", false},
		{10, 3, "-1", 0, 0, "", true},
		{10, 3, "abc", 0, 0, "", true},
	} {
		s, e, n, err := page(c.total, c.size, c.token)
		if (err != nil) != c.bad || (!c.bad && (s != c.start || e != c.en || n != c.next)) {
			t.Errorf("page(%d,%d,%q) = %d %d %q %v", c.total, c.size, c.token, s, e, n, err)
		}
	}
}
