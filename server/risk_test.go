package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/reflect/protoreflect"

	pb "github.com/wargasipil/trade_harness/gen/trade_harness/v1"
	"github.com/wargasipil/trade_harness/risk"
)

func TestRiskReads(t *testing.T) {
	h := newHarness(t, fixture(t))
	ctx := context.Background()

	cfg, err := h.risk.GetConfig(ctx, req(&pb.GetConfigRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	c := cfg.Msg.Config
	def := risk.Defaults()
	if cfg.Msg.FromFile || c.MaxLot != def.MaxLot || c.MaxDailyLoss != def.MaxDailyLoss || c.Tracks["scalp"].SessionStart != "20:00" ||
		c.Tracks["scalp"].SessionStopLosses != 3 || len(c.Instruments) != len(def.Instruments) {
		t.Fatalf("GetConfig %+v", cfg.Msg)
	}

	st, err := h.risk.GetState(ctx, req(&pb.GetStateRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	s := st.Msg
	if !s.Found || s.State.DayLoss != 10 || s.State.EntriesToday != 4 || s.State.Sessions["scalp"].ConsecutiveLosses != 2 ||
		s.Kill.Tripped || len(s.KillLog) != 0 {
		t.Fatalf("GetState %+v", s)
	}

	// Filters and paging, newest first.
	list := func(f pb.DecisionFilter, kind, rule string, size int32) []*pb.Decision {
		t.Helper()
		var out []*pb.Decision
		token := ""
		for {
			r, err := h.risk.ListDecisions(ctx, req(&pb.ListDecisionsRequest{Filter: f, Kind: kind, Rule: rule, PageSize: size, PageToken: token}))
			if err != nil {
				t.Fatal(err)
			}
			out = append(out, r.Msg.Decisions...)
			if token = r.Msg.NextPageToken; token == "" {
				if int(r.Msg.Total) != len(out) {
					t.Fatalf("total %d, got %d", r.Msg.Total, len(out))
				}
				return out
			}
		}
	}
	all := list(pb.DecisionFilter_DECISION_FILTER_UNSPECIFIED, "", "", 7)
	if len(all) != nDecisions || !all[0].Time.AsTime().After(all[1].Time.AsTime()) {
		t.Fatalf("all decisions %d", len(all))
	}
	allowed := list(pb.DecisionFilter_DECISION_FILTER_ALLOWED, "", "", 4)
	refused := list(pb.DecisionFilter_DECISION_FILTER_REFUSED, "", "", 0)
	if len(allowed) != 15 || len(refused) != 15 {
		t.Fatalf("allowed %d refused %d", len(allowed), len(refused))
	}
	for _, d := range allowed {
		if !d.Allowed || d.Rule != "ok" {
			t.Fatalf("allowed filter let %+v through", d)
		}
	}
	for _, d := range refused {
		if d.Allowed || d.Rule != risk.CodeKill {
			t.Fatalf("refused filter let %+v through", d)
		}
	}
	opens := list(pb.DecisionFilter_DECISION_FILTER_UNSPECIFIED, risk.KindOpen, "", 0)
	if len(opens) != 10 || opens[0].Track != "m15" || opens[0].Playbook != "pullback" || opens[0].Sl != 2600 || opens[0].Ask != 2610.2 ||
		!strings.Contains(opens[0].Json, `"proposal"`) {
		t.Fatalf("open decisions %d %+v", len(opens), opens[0])
	}
	if n := len(list(pb.DecisionFilter_DECISION_FILTER_REFUSED, risk.KindOpen, risk.CodeKill, 0)); n != 5 {
		t.Fatalf("refused opens by kill_switch: %d", n)
	}

	// A broken config.json is reported, as the engine would refuse it.
	writeFile(t, filepath.Join(risk.Dir(h.data), risk.FileConfig), `{"max_lot": "lots"}`)
	_, err = h.risk.GetConfig(ctx, req(&pb.GetConfigRequest{}))
	wantCode(t, err, connect.CodeFailedPrecondition)
	writeFile(t, filepath.Join(risk.Dir(h.data), risk.FileConfig), `{"max_lot": 0.05}`)
	cfg, err = h.risk.GetConfig(ctx, req(&pb.GetConfigRequest{}))
	if err != nil || !cfg.Msg.FromFile || cfg.Msg.Config.MaxLot != 0.05 {
		t.Fatalf("config file: %v %v", cfg, err)
	}
}

func TestTripKillSwitch(t *testing.T) {
	h := newHarness(t, fixture(t))
	ctx := context.Background()
	dir := risk.Dir(h.data)

	_, err := h.risk.TripKillSwitch(ctx, req(&pb.TripKillSwitchRequest{Reason: "   "}))
	wantCode(t, err, connect.CodeInvalidArgument)
	_, err = h.risk.TripKillSwitch(ctx, req(&pb.TripKillSwitchRequest{Reason: strings.Repeat("x", maxReason+1)}))
	wantCode(t, err, connect.CodeInvalidArgument)
	if _, err := os.Stat(filepath.Join(dir, risk.FileKill)); !os.IsNotExist(err) {
		t.Fatal("a refused trip wrote kill.json")
	}

	r, err := h.risk.TripKillSwitch(ctx, req(&pb.TripKillSwitchRequest{Reason: " spike on NFP "}))
	if err != nil {
		t.Fatal(err)
	}
	if !r.Msg.Kill.Tripped || r.Msg.Kill.Reason != "spike on NFP" || r.Msg.Kill.By != tripBy || r.Msg.AlreadyTripped ||
		!r.Msg.Kill.At.AsTime().Equal(now) {
		t.Fatalf("trip %+v", r.Msg)
	}
	k, err := risk.ReadKill(dir)
	if err != nil || !k.Tripped || k.By != "ui" || k.Reason != "spike on NFP" {
		t.Fatalf("kill.json %+v %v", k, err)
	}
	log, _ := risk.ReadKillLog(dir)
	if len(log) != 1 || log[0].Event != "trip" || log[0].By != "ui" {
		t.Fatalf("kill_log %+v", log)
	}

	// A second trip keeps the first reason and is only logged.
	r, err = h.risk.TripKillSwitch(ctx, req(&pb.TripKillSwitchRequest{Reason: "again"}))
	if err != nil || !r.Msg.AlreadyTripped || r.Msg.Kill.Reason != "spike on NFP" {
		t.Fatalf("second trip %+v %v", r, err)
	}
	if log, _ = risk.ReadKillLog(dir); len(log) != 2 || log[1].Reason != "again" {
		t.Fatalf("kill_log after second trip %+v", log)
	}
	st, err := h.risk.GetState(ctx, req(&pb.GetStateRequest{KillLog: 1}))
	if err != nil || !st.Msg.Kill.Tripped || len(st.Msg.KillLog) != 1 || st.Msg.KillLog[0].Reason != "again" {
		t.Fatalf("GetState after trip %+v %v", st, err)
	}
}

// The API's only write is TripKillSwitch: no RPC may reset the kill switch,
// write the risk limits, or change anything else.
func TestOnlyWriteIsTrip(t *testing.T) {
	writeRe := regexp.MustCompile(`(?i)reset|clear|untrip|set|update|write|put|delete|remove|create|save|edit|order|market|close|modify|start|run|send`)
	var methods []string
	files := []protoreflect.FileDescriptor{pb.File_trade_harness_v1_harness_proto, pb.File_trade_harness_v1_recorder_proto,
		pb.File_trade_harness_v1_sim_proto, pb.File_trade_harness_v1_risk_proto, pb.File_trade_harness_v1_agent_proto}
	for _, f := range files {
		for i := range f.Services().Len() {
			s := f.Services().Get(i)
			for j := range s.Methods().Len() {
				m := s.Methods().Get(j)
				full := string(s.Name()) + "/" + string(m.Name())
				methods = append(methods, full)
				if full != "RiskService/TripKillSwitch" && writeRe.MatchString(string(m.Name())) {
					t.Errorf("%s looks like a write: only RiskService/TripKillSwitch may write", full)
				}
			}
		}
	}
	sort.Strings(methods)
	want := []string{"AgentService/GetSession", "AgentService/GetUsage", "AgentService/ListSessions", "HarnessService/GetInfo",
		"HarnessService/WatchStatus", "RecorderService/Candles", "RecorderService/GetStatus", "RecorderService/LastTicks",
		"RecorderService/ListGaps", "RecorderService/ListInstruments", "RiskService/GetConfig", "RiskService/GetState",
		"RiskService/ListDecisions", "RiskService/TripKillSwitch", "SimService/EquityCurve", "SimService/GetAccount",
		"SimService/ListAccounts", "SimService/ListTrades"}
	if strings.Join(methods, ",") != strings.Join(want, ",") {
		t.Fatalf("RPCs changed:\n got %v\nwant %v\nA new RPC must be read-only; update this list on purpose.", methods, want)
	}

	// Call every read RPC on a tripped switch with a config file: the data
	// dir must be byte for byte the same afterwards.
	h := newHarness(t, fixture(t))
	ctx := context.Background()
	dir := risk.Dir(h.data)
	if err := risk.Trip(dir, "test", "test", now); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, risk.FileConfig), `{"max_lot": 0.05}`+"\n")
	before := hashTree(t, h.data)
	calls := []func() error{
		func() error { _, e := h.harness.GetInfo(ctx, req(&pb.GetInfoRequest{})); return e },
		func() error { _, e := h.recorder.ListInstruments(ctx, req(&pb.ListInstrumentsRequest{})); return e },
		func() error { _, e := h.recorder.GetStatus(ctx, req(&pb.GetStatusRequest{})); return e },
		func() error { _, e := h.recorder.ListGaps(ctx, req(&pb.ListGapsRequest{})); return e },
		func() error { _, e := h.recorder.LastTicks(ctx, req(&pb.LastTicksRequest{})); return e },
		func() error { _, e := h.recorder.Candles(ctx, req(&pb.CandlesRequest{})); return e },
		func() error { _, e := h.sim.ListAccounts(ctx, req(&pb.ListAccountsRequest{})); return e },
		func() error { _, e := h.sim.GetAccount(ctx, req(&pb.GetAccountRequest{Id: "T"})); return e },
		func() error { _, e := h.sim.ListTrades(ctx, req(&pb.ListTradesRequest{Id: "A"})); return e },
		func() error { _, e := h.sim.EquityCurve(ctx, req(&pb.EquityCurveRequest{Id: "A"})); return e },
		func() error { _, e := h.risk.GetConfig(ctx, req(&pb.GetConfigRequest{})); return e },
		func() error { _, e := h.risk.GetState(ctx, req(&pb.GetStateRequest{})); return e },
		func() error { _, e := h.risk.ListDecisions(ctx, req(&pb.ListDecisionsRequest{})); return e },
		func() error { _, e := h.agent.ListSessions(ctx, req(&pb.ListSessionsRequest{})); return e },
		func() error {
			_, e := h.agent.GetSession(ctx, req(&pb.GetSessionRequest{Id: fixtureSessions[0]}))
			return e
		},
		func() error { _, e := h.agent.GetUsage(ctx, req(&pb.GetUsageRequest{})); return e },
	}
	for i, c := range calls {
		if err := c(); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if after := hashTree(t, h.data); !bytes.Equal(before, after) {
		t.Fatal("a read RPC changed the data dir")
	}

	// Methods that do not exist are 404, whatever the body says.
	for _, p := range []string{"/trade_harness.v1.RiskService/ResetKillSwitch", "/trade_harness.v1.RiskService/SetConfig",
		"/trade_harness.v1.RiskService/UpdateConfig"} {
		resp, err := http.Post(h.http.URL+p, "application/json", strings.NewReader(`{"note":"x"}`))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s: HTTP %d", p, resp.StatusCode)
		}
	}
	if k, _ := risk.ReadKill(dir); !k.Tripped {
		t.Fatal("the kill switch was reset")
	}
}

// hashTree hashes every file's path and bytes under dir.
func hashTree(t *testing.T, dir string) []byte {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		h.Write([]byte(rel + "\x00"))
		h.Write(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return h.Sum(nil)
}

// No source file of the server may reset the kill switch, write risk
// files other than through risk.Trip, or reach a broker or san_exness.
func TestNoWritesInSource(t *testing.T) {
	forbidden := regexp.MustCompile(`\b(OpenPosition|PlaceOrder|ModifyOrder|CancelOrder|ClosePosition|san_exness|WriteJSONAtomic|AppendJSONL|broker\.Broker|os\.WriteFile|os\.Create|os\.Remove)\b|ResetAt\s*=|Tripped\s*=\s*false`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		if m := forbidden.Find(b); m != nil {
			t.Errorf("%s names %s: the UI server only reads, and trips the switch through risk.Trip", f, m)
		}
	}
	if checked < 6 {
		t.Fatalf("only %d source files found", checked)
	}
}
