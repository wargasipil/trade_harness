package server

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
	"github.com/wargasipil/trade_harness/recorder"
)

type recorderService struct{ s *Server }

// staleAfter: a running recorder rewrites status.json every 2 s; one not
// rewritten for this long is probably gone.
const staleAfter = 30 * time.Second

// Look-back limits of LastTicks (days) and Candles (months).
const (
	tickLookbackDays    = 10
	candleLookbackMonth = 24
)

var instrumentRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

func instrumentOf(name string) (string, error) {
	if name == "" {
		return recorder.DefaultInstrument, nil
	}
	if !instrumentRe.MatchString(name) || name == ".." {
		return "", invalid("instrument %q: letters, digits, '.', '_' or '-'", name)
	}
	return name, nil
}

// marketDir is <data>/market, taken from the recorder's own path helper.
func (s *Server) marketDir() string {
	return filepath.Dir(filepath.Dir(recorder.StatusPath(s.cfg.Data, "x")))
}

func (r recorderService) ListInstruments(context.Context, *connect.Request[pb.ListInstrumentsRequest]) (*connect.Response[pb.ListInstrumentsResponse], error) {
	ents, err := os.ReadDir(r.s.marketDir())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, internal(err)
	}
	out := &pb.ListInstrumentsResponse{}
	for _, e := range ents {
		if e.IsDir() && instrumentRe.MatchString(e.Name()) {
			out.Instruments = append(out.Instruments, e.Name())
		}
	}
	sort.Strings(out.Instruments)
	return connect.NewResponse(out), nil
}

func (r recorderService) GetStatus(_ context.Context, req *connect.Request[pb.GetStatusRequest]) (*connect.Response[pb.GetStatusResponse], error) {
	inst, err := instrumentOf(req.Msg.Instrument)
	if err != nil {
		return nil, err
	}
	out, err := r.s.recorderStatus(inst)
	if err != nil {
		return nil, internal(err)
	}
	return connect.NewResponse(out), nil
}

// recorderStatus reads status.json; a missing one is found=false.
func (s *Server) recorderStatus(inst string) (*pb.GetStatusResponse, error) {
	st, err := recorder.ReadStatus(s.cfg.Data, inst)
	if errors.Is(err, os.ErrNotExist) {
		return &pb.GetStatusResponse{}, nil
	}
	if err != nil {
		return nil, err
	}
	age := s.now().Sub(st.Updated)
	return &pb.GetStatusResponse{Found: true, Status: statusPB(st), Stale: st.Running && age > staleAfter, AgeMs: age.Milliseconds()}, nil
}

func (r recorderService) ListGaps(_ context.Context, req *connect.Request[pb.ListGapsRequest]) (*connect.Response[pb.ListGapsResponse], error) {
	inst, err := instrumentOf(req.Msg.Instrument)
	if err != nil {
		return nil, err
	}
	from := tsOr(req.Msg.From, time.Time{})
	to := tsOr(req.Msg.To, time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC))
	var all []recorder.Gap
	for g, err := range recorder.Open(r.s.cfg.Data).Gaps(inst, from, to) {
		if err != nil {
			return nil, internal(err)
		}
		all = append(all, g)
	}
	all = reversed(all)
	start, end, next, err := page(len(all), req.Msg.PageSize, req.Msg.PageToken)
	if err != nil {
		return nil, err
	}
	out := &pb.ListGapsResponse{NextPageToken: next, Total: int32(len(all))}
	for _, g := range all[start:end] {
		out.Gaps = append(out.Gaps, gapPB(g))
	}
	return connect.NewResponse(out), nil
}

func (r recorderService) LastTicks(_ context.Context, req *connect.Request[pb.LastTicksRequest]) (*connect.Response[pb.LastTicksResponse], error) {
	inst, err := instrumentOf(req.Msg.Instrument)
	if err != nil {
		return nil, err
	}
	n := clamp(req.Msg.N, 100, 5000)
	before := tsOr(req.Msg.Before, r.s.now()).UTC()
	store := recorder.Open(r.s.cfg.Data)
	// Walk back one UTC day at a time (the files are per arrival day),
	// keeping the newest n.
	var got []recorder.Tick
	day := time.Date(before.Year(), before.Month(), before.Day(), 0, 0, 0, 0, time.UTC)
	for i := 0; i < tickLookbackDays && len(got) < n; i++ {
		to := day.AddDate(0, 0, 1)
		if to.After(before) {
			to = before
		}
		var dayTicks []recorder.Tick
		for t, err := range store.Ticks(inst, day, to) {
			if err != nil {
				return nil, internal(err)
			}
			dayTicks = append(dayTicks, t)
			if len(dayTicks) > 2*n { // keep memory bounded on busy days
				dayTicks = append(dayTicks[:0], dayTicks[len(dayTicks)-n:]...)
			}
		}
		got = append(dayTicks, got...)
		day = day.AddDate(0, 0, -1)
	}
	if len(got) > n {
		got = got[len(got)-n:]
	}
	out := &pb.LastTicksResponse{}
	for _, t := range got {
		out.Ticks = append(out.Ticks, tickPB(&t))
	}
	return connect.NewResponse(out), nil
}

func (r recorderService) Candles(_ context.Context, req *connect.Request[pb.CandlesRequest]) (*connect.Response[pb.CandlesResponse], error) {
	inst, err := instrumentOf(req.Msg.Instrument)
	if err != nil {
		return nil, err
	}
	tf := recorder.Timeframe(req.Msg.Timeframe)
	if tf == "" {
		tf = recorder.M15
	}
	if _, ok := recorder.Duration(tf); !ok {
		return nil, invalid("timeframe %q: one the recorder stores (M1, M15, H1, ...)", req.Msg.Timeframe)
	}
	n := clamp(req.Msg.N, 200, 5000)
	before := tsOr(req.Msg.Before, r.s.now()).UTC()
	store := recorder.Open(r.s.cfg.Data)
	var got []recorder.Candle
	month := time.Date(before.Year(), before.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < candleLookbackMonth && len(got) < n; i++ {
		to := month.AddDate(0, 1, 0)
		if to.After(before) {
			to = before
		}
		var cs []recorder.Candle
		for c, err := range store.Candles(inst, tf, month, to) {
			if err != nil {
				return nil, internal(err)
			}
			cs = append(cs, c)
		}
		got = append(cs, got...)
		month = month.AddDate(0, -1, 0)
	}
	if len(got) > n {
		got = got[len(got)-n:]
	}
	out := &pb.CandlesResponse{}
	for _, c := range got {
		out.Candles = append(out.Candles, &pb.Candle{Time: ts(c.Time), Volume: c.Volume,
			Bid: &pb.OHLC{Open: c.Bid.Open, High: c.Bid.High, Low: c.Bid.Low, Close: c.Bid.Close},
			Ask: &pb.OHLC{Open: c.Ask.Open, High: c.Ask.High, Low: c.Ask.Low, Close: c.Ask.Close}})
	}
	return connect.NewResponse(out), nil
}

func tickPB(t *recorder.Tick) *pb.Tick {
	if t == nil {
		return nil
	}
	return &pb.Tick{Time: ts(t.Time), Arrival: ts(t.Arrival), Bid: t.Bid, Ask: t.Ask}
}

func gapPB(g recorder.Gap) *pb.Gap {
	return &pb.Gap{Instrument: g.Instrument, Start: ts(g.Start), End: ts(g.End), Seconds: g.Seconds, OpenSeconds: g.OpenSeconds,
		Reason: g.Reason, Detail: g.Detail}
}

func statusPB(st recorder.Status) *pb.RecorderStatus {
	out := &pb.RecorderStatus{Instrument: st.Instrument, Updated: ts(st.Updated), Started: ts(st.Started), Pid: int32(st.PID),
		Running: st.Running, Connected: st.Connected, ConnectedSince: ts(st.ConnectedSince), MarketOpen: st.MarketOpen,
		HoursKnown: st.HoursKnown, HoursNote: st.HoursNote, LastTick: tickPB(st.LastTick), Day: st.Day, TicksToday: st.TicksToday,
		GapsToday: int32(st.GapsToday), LastError: st.LastError, LastErrorAt: ts(st.LastErrorAt)}
	if len(st.LastCandle) > 0 {
		out.LastCandle = map[string]*timestamppb.Timestamp{}
		for k, v := range st.LastCandle {
			out.LastCandle[k] = ts(v)
		}
	}
	if st.OpenGap != nil {
		out.OpenGap = gapPB(*st.OpenGap)
	}
	return out
}
