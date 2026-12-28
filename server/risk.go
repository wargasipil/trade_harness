package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect"

	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
	"github.com/wargasipil/trade_harness/risk"
)

type riskService struct{ s *Server }

// tripBy is who a trip from the UI is logged as.
const tripBy = "ui"

// maxReason bounds a trip reason (runes).
const maxReason = 500

func (s *Server) riskDir() string { return risk.Dir(s.cfg.Data) }

func (r riskService) GetConfig(context.Context, *connect.Request[pb.GetConfigRequest]) (*connect.Response[pb.GetConfigResponse], error) {
	dir := r.s.riskDir()
	cfg, err := risk.LoadConfig(dir)
	if err != nil {
		// A broken config.json: the engine refuses to start on it too.
		return nil, connect.NewError(connect.CodeFailedPrecondition, err)
	}
	_, statErr := os.Stat(filepath.Join(dir, risk.FileConfig))
	out := &pb.RiskConfig{Currency: cfg.Currency, UtcOffset: cfg.UTCOffset, DayStart: cfg.DayStart, RiskPercent: cfg.RiskPercent,
		MaxLot: cfg.MaxLot, MaxOpenTotal: int32(cfg.MaxOpenTotal), MaxDailyLoss: cfg.MaxDailyLoss, MaxQuoteAge: cfg.MaxQuoteAge,
		News:   &pb.NewsConfig{File: cfg.News.File, BeforeMin: int32(cfg.News.BeforeMin), AfterMin: int32(cfg.News.AfterMin)},
		Tracks: map[string]*pb.RiskTrack{}}
	for _, in := range cfg.Instruments {
		out.Instruments = append(out.Instruments, &pb.RiskInstrument{Name: in.Name, ContractSize: in.ContractSize, LotStep: in.LotStep,
			LotMin: in.LotMin})
	}
	for name, t := range cfg.Tracks {
		pt := &pb.RiskTrack{MaxOpen: int32(t.MaxOpen), MaxSpread: t.MaxSpread, SessionStopLosses: int32(t.SessionStopLosses),
			MaxTradesPerSession: int32(t.MaxTradesPerSession)}
		if t.Session != nil {
			pt.SessionStart, pt.SessionEnd = t.Session.Start, t.Session.End
		}
		out.Tracks[name] = pt
	}
	return connect.NewResponse(&pb.GetConfigResponse{Config: out, FromFile: statErr == nil}), nil
}

func (r riskService) GetState(_ context.Context, req *connect.Request[pb.GetStateRequest]) (*connect.Response[pb.GetStateResponse], error) {
	dir := r.s.riskDir()
	st, found, err := readRiskState(dir)
	if err != nil {
		return nil, internal(err)
	}
	kill, err := risk.ReadKill(dir)
	if err != nil {
		return nil, internal(err)
	}
	log, err := risk.ReadKillLog(dir)
	if err != nil {
		return nil, internal(err)
	}
	log = reversed(log)
	if n := clamp(req.Msg.KillLog, 20, 500); len(log) > n {
		log = log[:n]
	}
	out := &pb.GetStateResponse{State: st, Kill: killPB(kill), Found: found}
	for _, e := range log {
		out.KillLog = append(out.KillLog, &pb.KillEvent{Event: e.Event, Time: ts(e.Time), By: e.By, Reason: e.Reason})
	}
	return connect.NewResponse(out), nil
}

// readRiskState reads state.json; found is false when it does not exist.
func readRiskState(dir string) (*pb.RiskState, bool, error) {
	_, err := os.Stat(filepath.Join(dir, risk.FileState))
	if errors.Is(err, os.ErrNotExist) {
		return &pb.RiskState{}, false, nil
	}
	st, err := risk.ReadState(dir)
	if err != nil {
		return nil, false, err
	}
	out := &pb.RiskState{Updated: ts(st.Updated), Day: st.Day, DayStart: ts(st.DayStart), DayStartEquity: st.DayStartEquity,
		Equity: st.Equity, DayLoss: st.DayLoss, MaxDailyLoss: st.MaxDailyLoss, EntriesToday: int32(st.EntriesToday),
		Kill: killPB(st.Kill), Sessions: map[string]*pb.RiskSession{}}
	for k, v := range st.Sessions {
		out.Sessions[k] = &pb.RiskSession{Key: v.Key, Start: ts(v.Start), Trades: int32(v.Trades),
			ConsecutiveLosses: int32(v.ConsecutiveLosses), Stopped: v.Stopped}
	}
	return out, true, nil
}

func (r riskService) ListDecisions(_ context.Context, req *connect.Request[pb.ListDecisionsRequest]) (*connect.Response[pb.ListDecisionsResponse], error) {
	m := req.Msg
	all, err := risk.ReadDecisions(r.s.riskDir())
	if err != nil {
		return nil, internal(err)
	}
	var match []risk.Decision
	for i := len(all) - 1; i >= 0; i-- { // newest first
		d := all[i]
		switch {
		case m.Filter == pb.DecisionFilter_DECISION_FILTER_ALLOWED && !d.Allowed,
			m.Filter == pb.DecisionFilter_DECISION_FILTER_REFUSED && d.Allowed,
			m.Kind != "" && d.Kind != m.Kind,
			m.Rule != "" && d.Rule != m.Rule:
			continue
		}
		match = append(match, d)
	}
	start, end, next, err := page(len(match), m.PageSize, m.PageToken)
	if err != nil {
		return nil, err
	}
	out := &pb.ListDecisionsResponse{NextPageToken: next, Total: int32(len(match))}
	for _, d := range match[start:end] {
		out.Decisions = append(out.Decisions, decisionPB(d))
	}
	return connect.NewResponse(out), nil
}

// TripKillSwitch is the API's only write. It goes through risk.Trip, the
// same function the CLI and the engine use (kill.json + kill_log.jsonl).
func (r riskService) TripKillSwitch(_ context.Context, req *connect.Request[pb.TripKillSwitchRequest]) (*connect.Response[pb.TripKillSwitchResponse], error) {
	reason := strings.TrimSpace(req.Msg.Reason)
	if reason == "" {
		return nil, invalid("reason is required: say why the kill switch is tripped")
	}
	if utf8.RuneCountInString(reason) > maxReason {
		return nil, invalid("reason is longer than %d characters", maxReason)
	}
	dir := r.s.riskDir()
	before, err := risk.ReadKill(dir)
	already := err == nil && before.Tripped
	if err := risk.Trip(dir, reason, tripBy, r.s.now()); err != nil {
		return nil, internal(err)
	}
	k, err := risk.ReadKill(dir)
	if err != nil {
		return nil, internal(err)
	}
	return connect.NewResponse(&pb.TripKillSwitchResponse{Kill: killPB(k), AlreadyTripped: already}), nil
}

func killPB(k risk.Kill) *pb.KillSwitch {
	return &pb.KillSwitch{Tripped: k.Tripped, Reason: k.Reason, By: k.By, At: ts(k.At), ResetAt: ts(k.ResetAt), ResetBy: k.ResetBy,
		ResetNote: k.ResetNote}
}

func decisionPB(d risk.Decision) *pb.Decision {
	out := &pb.Decision{Time: ts(d.Time), Kind: d.Kind, Allowed: d.Allowed, Rule: d.Rule, Reason: d.Reason, Lots: d.Lots,
		Sl: d.SL, Tp: d.TP, Position: d.Position, OrderId: d.OrderID, BrokerError: d.BrokerError, Equity: d.Equity,
		DayLoss: d.DayLoss}
	if p := d.Proposal; p != nil {
		out.Track, out.Playbook, out.Instrument, out.Side = p.Track, p.Playbook, p.Instrument, string(p.Side)
		if out.Lots == 0 {
			out.Lots = p.Lots
		}
		if out.Sl == 0 {
			out.Sl = p.SL
		}
		if out.Tp == 0 {
			out.Tp = p.TP
		}
	}
	if q := d.Quote; q != nil {
		out.Bid, out.Ask = q.Bid, q.Ask
		if out.Instrument == "" {
			out.Instrument = q.Instrument
		}
	}
	if b, err := json.Marshal(d); err == nil {
		out.Json = string(b)
	}
	return out
}
