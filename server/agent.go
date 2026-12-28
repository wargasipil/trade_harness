package server

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"connectrpc.com/connect"

	"github.com/wargasipil/trade_harness/agent"
	"github.com/wargasipil/trade_harness/agent/claudecli"
	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
)

type agentService struct{ s *Server }

// sessionRe is the agent's session id rule (agent.OpenLog).
var sessionRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// sessionsDir is <data>/sessions, where `chat` (and later the loops) log.
func (s *Server) sessionsDir() string { return filepath.Join(s.cfg.Data, "sessions") }

// sessionIDs lists the logged sessions, newest first (ids start with
// their UTC start time, so name order is time order).
func (s *Server) sessionIDs() ([]string, error) {
	ents, err := os.ReadDir(s.sessionsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, e := range ents {
		id, ok := strings.CutSuffix(e.Name(), ".jsonl")
		if ok && !e.IsDir() && sessionRe.MatchString(id) {
			ids = append(ids, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	return ids, nil
}

func (r agentService) ListSessions(_ context.Context, req *connect.Request[pb.ListSessionsRequest]) (*connect.Response[pb.ListSessionsResponse], error) {
	ids, err := r.s.sessionIDs()
	if err != nil {
		return nil, internal(err)
	}
	start, end, next, err := page(len(ids), req.Msg.PageSize, req.Msg.PageToken)
	if err != nil {
		return nil, err
	}
	out := &pb.ListSessionsResponse{NextPageToken: next, Total: int32(len(ids))}
	for _, id := range ids[start:end] {
		evs, err := agent.ReadLog(filepath.Join(r.s.sessionsDir(), id+".jsonl"))
		if err != nil {
			return nil, internal(err)
		}
		out.Sessions = append(out.Sessions, summarize(id, evs))
	}
	return connect.NewResponse(out), nil
}

func (r agentService) GetSession(_ context.Context, req *connect.Request[pb.GetSessionRequest]) (*connect.Response[pb.GetSessionResponse], error) {
	id := req.Msg.Id
	if !sessionRe.MatchString(id) {
		return nil, invalid("session id %q: letters, digits, '_' or '-'", id)
	}
	evs, err := agent.ReadLog(filepath.Join(r.s.sessionsDir(), id+".jsonl"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, notFound("no session %s", id)
	}
	if err != nil {
		return nil, internal(err)
	}
	out := &pb.GetSessionResponse{Summary: summarize(id, evs)}
	for _, e := range evs {
		out.Events = append(out.Events, &pb.SessionEvent{Time: ts(e.Time), Turn: int32(e.Turn), Kind: e.Kind,
			PayloadJson: string(e.Payload), Usage: usagePB(e.Usage)})
	}
	return connect.NewResponse(out), nil
}

func (r agentService) GetUsage(context.Context, *connect.Request[pb.GetUsageRequest]) (*connect.Response[pb.GetUsageResponse], error) {
	out, err := r.s.usage(true)
	if err != nil {
		return nil, internal(err)
	}
	return connect.NewResponse(out), nil
}

// usage reads usage.json; with logged it also sums today's model events
// from the session logs changed today.
func (s *Server) usage(logged bool) (*pb.GetUsageResponse, error) {
	now := s.now()
	u := claudecli.ReadUsage(s.cfg.Data, now)
	out := &pb.GetUsageResponse{Day: u.Day, CallsToday: int32(u.Calls), MaxCallsPerDay: int32(s.cfg.MaxCallsPerDay),
		LastLimit: u.LastLimit}
	if now.Before(u.CooldownUntil) {
		out.CooldownUntil = ts(u.CooldownUntil)
	}
	if !logged {
		return out, nil
	}
	l := now.Local()
	dayStart := time.Date(l.Year(), l.Month(), l.Day(), 0, 0, 0, 0, time.Local)
	ids, err := s.sessionIDs()
	if err != nil {
		return nil, err
	}
	var sum agent.Usage
	var maxD time.Duration
	for _, id := range ids {
		p := filepath.Join(s.sessionsDir(), id+".jsonl")
		if fi, err := os.Stat(p); err != nil || fi.ModTime().Before(dayStart) {
			continue // not written today
		}
		evs, err := agent.ReadLog(p)
		if err != nil {
			return nil, err
		}
		for _, e := range evs {
			if e.Kind != agent.KindModel || e.Usage == nil || e.Time.Before(dayStart) {
				continue
			}
			c := *e.Usage
			if c.Calls == 0 {
				c.Calls = 1
			}
			sum = sum.Add(c)
			maxD = max(maxD, c.Duration)
		}
	}
	out.Logged = usagePB(&sum)
	out.MaxDurationMs = maxD.Milliseconds()
	if sum.Calls > 0 {
		out.AvgDurationMs = (sum.Duration / time.Duration(sum.Calls)).Milliseconds()
	}
	return out, nil
}

// summarize sums up a session's events. Usage counts model events only:
// the final event repeats the run's total.
func summarize(id string, evs []agent.Event) *pb.SessionSummary {
	out := &pb.SessionSummary{Id: id, Events: int32(len(evs))}
	var u agent.Usage
	for i, e := range evs {
		if i == 0 {
			out.Started = ts(e.Time)
		}
		out.Updated = ts(e.Time)
		out.Turns = max(out.Turns, int32(e.Turn))
		switch e.Kind {
		case agent.KindUser:
			out.Questions++
			if out.FirstQuestion == "" {
				out.FirstQuestion = cut(userText(e.Payload), 200)
			}
		case agent.KindError:
			out.Errors++
		case agent.KindModel:
			if e.Usage != nil {
				c := *e.Usage
				if c.Calls == 0 {
					c.Calls = 1
				}
				u = u.Add(c)
			}
		}
	}
	out.Usage = usagePB(&u)
	return out
}

// userText is a user event's text: {"text": "..."} or a bare string.
func userText(p json.RawMessage) string {
	var v struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(p, &v) == nil && v.Text != "" {
		return v.Text
	}
	var s string
	if json.Unmarshal(p, &s) == nil {
		return s
	}
	return string(p)
}

func usagePB(u *agent.Usage) *pb.Usage {
	if u == nil {
		return nil
	}
	return &pb.Usage{Calls: int32(u.Calls), InputTokens: int64(u.InputTokens), OutputTokens: int64(u.OutputTokens),
		DurationMs: u.Duration.Milliseconds(), CostUsd: u.CostUSD}
}
