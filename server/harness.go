package server

import (
	"context"
	"time"

	"connectrpc.com/connect"

	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
	"github.com/wargasipil/trade_harness/risk"
)

type harnessService struct{ s *Server }

// Watch intervals.
const (
	defaultWatch = 2 * time.Second
	maxWatch     = time.Minute
)

func (h harnessService) GetInfo(context.Context, *connect.Request[pb.GetInfoRequest]) (*connect.Response[pb.GetInfoResponse], error) {
	web := h.s.cfg.WebKind
	if h.s.cfg.Web == nil {
		web = "none"
	}
	return connect.NewResponse(&pb.GetInfoResponse{Version: h.s.cfg.Version, Started: ts(h.s.started), DataDir: h.s.cfg.Data,
		Remote: h.s.cfg.Remote, Web: web}), nil
}

// WatchStatus sends a snapshot at once, then one per interval until the
// client goes or the server stops. A file that cannot be read is named in
// the snapshot's errors instead of ending the stream.
func (h harnessService) WatchStatus(ctx context.Context, req *connect.Request[pb.WatchStatusRequest], stream *connect.ServerStream[pb.WatchStatusResponse]) error {
	inst, err := instrumentOf(req.Msg.Instrument)
	if err != nil {
		return err
	}
	every := defaultWatch
	if req.Msg.IntervalMs > 0 {
		every = time.Duration(req.Msg.IntervalMs) * time.Millisecond
	}
	every = min(max(every, h.s.cfg.minInterval), maxWatch)
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		if err := stream.Send(h.s.snapshot(inst)); err != nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
		}
	}
}

// snapshot is one WatchStatus message.
func (s *Server) snapshot(inst string) *pb.WatchStatusResponse {
	out := &pb.WatchStatusResponse{Time: ts(s.now())}
	if rec, err := s.recorderStatus(inst); err != nil {
		out.Errors = append(out.Errors, "recorder: "+err.Error())
	} else {
		out.Recorder = rec
	}
	dir := s.riskDir()
	if st, _, err := readRiskState(dir); err != nil {
		out.Errors = append(out.Errors, "risk: "+err.Error())
	} else {
		out.Risk = st
	}
	if k, err := risk.ReadKill(dir); err != nil {
		out.Errors = append(out.Errors, "risk: "+err.Error())
	} else {
		out.Kill = killPB(k)
	}
	if u, err := s.usage(false); err == nil {
		out.CallsToday, out.MaxCallsPerDay = u.CallsToday, u.MaxCallsPerDay
	}
	return out
}
