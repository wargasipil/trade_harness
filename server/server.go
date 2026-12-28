// Package server is trade_harness's own UI server: Connect RPC services
// (connect-go, generated from protos/trade_harness/v1) over the files the
// other packages write under a data dir, plus the web app.
//
// It is read-only except for one safe action, RiskService.TripKillSwitch.
// No RPC resets the kill switch, writes the risk limits, sends an order or
// starts an agent: those stay with the CLI and the loops. Each service
// reads through the reader API of the package that owns the files
// (recorder.Open, sim.Store, risk.Read*, agent.ReadLog,
// claudecli.ReadUsage), so the formats are defined in one place.
//
// docs/api.md lists every RPC, the stream, the errors and the loopback
// stance.
package server

import (
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/wargasipil/trade_harness/agent/claudecli"
	"github.com/wargasipil/trade_harness/gen/trade_harness/v1/trade_harnessv1connect"
)

// Config sets up a Server.
type Config struct {
	// Data is the data dir (the CLI's --data). Required.
	Data string
	// Version is reported by HarnessService.GetInfo.
	Version string
	// MaxCallsPerDay is the Claude CLI call cap reported next to today's
	// count (usage.json holds the count, not the cap). 0 means
	// claudecli.DefaultMaxCallsPerDay; negative means no cap.
	MaxCallsPerDay int
	// Web is the web app's files (web.FS()); nil serves only the API.
	// WebKind names it for GetInfo ("embedded", "dir", "placeholder").
	Web     fs.FS
	WebKind string
	// Remote is reported by GetInfo; the listener decides it (Listen).
	Remote bool
	// AllowedHosts, when not empty, are the only Host header names
	// accepted (DNS-rebinding guard); empty accepts loopback names only
	// (127.0.0.1, ::1, localhost). Set AnyHost to accept every host
	// (serve --allow-remote).
	AllowedHosts []string
	AnyHost      bool
	// Now is the clock (default time.Now).
	Now func() time.Time

	// minInterval is WatchStatus's lowest interval (tests lower it).
	minInterval time.Duration
}

// Server holds the services. Make one with New.
type Server struct {
	cfg     Config
	started time.Time
}

// New checks cfg and fills its defaults.
func New(cfg Config) (*Server, error) {
	if cfg.Data == "" {
		return nil, errors.New("server: Data is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.MaxCallsPerDay == 0 {
		cfg.MaxCallsPerDay = claudecli.DefaultMaxCallsPerDay
	}
	if cfg.minInterval <= 0 {
		cfg.minInterval = time.Second
	}
	if cfg.Version == "" {
		cfg.Version = "dev"
	}
	return &Server{cfg: cfg, started: cfg.Now().UTC()}, nil
}

// maxRequestBytes bounds a request body; every request here is small.
const maxRequestBytes = 1 << 20

// Handler is the whole HTTP handler: the five services under
// /trade_harness.v1.<Service>/<Method> and the web app at every other
// path, behind the Host check.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	opts := []connect.HandlerOption{connect.WithReadMaxBytes(maxRequestBytes)}
	mux.Handle(trade_harnessv1connect.NewHarnessServiceHandler(harnessService{s}, opts...))
	mux.Handle(trade_harnessv1connect.NewRecorderServiceHandler(recorderService{s}, opts...))
	mux.Handle(trade_harnessv1connect.NewSimServiceHandler(simService{s}, opts...))
	mux.Handle(trade_harnessv1connect.NewRiskServiceHandler(riskService{s}, opts...))
	mux.Handle(trade_harnessv1connect.NewAgentServiceHandler(agentService{s}, opts...))
	if s.cfg.Web != nil {
		mux.Handle("/", webHandler(s.cfg.Web))
	}
	return s.hostCheck(mux)
}

func (s *Server) now() time.Time { return s.cfg.Now() }

// ts is a Timestamp, nil for the zero time.
func ts(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}

// tsOr is the request's time, or def when it is not set.
func tsOr(t *timestamppb.Timestamp, def time.Time) time.Time {
	if t == nil {
		return def
	}
	return t.AsTime()
}

// Paging: page_token is the offset of the page's first item in the
// (newest first) list, as a decimal string.
const (
	defaultPageSize = 50
	maxPageSize     = 500
)

// page cuts [start, end) out of total items and returns the next token
// ("" on the last page).
func page(total int, size int32, token string) (start, end int, next string, err error) {
	n := int(size)
	if n <= 0 {
		n = defaultPageSize
	}
	if n > maxPageSize {
		n = maxPageSize
	}
	if token != "" {
		start, err = strconv.Atoi(token)
		if err != nil || start < 0 {
			return 0, 0, "", invalid("page_token %q: use the next_page_token of the previous page", token)
		}
	}
	if start > total {
		start = total
	}
	end = min(start+n, total)
	if end < total {
		next = strconv.Itoa(end)
	}
	return start, end, next, nil
}

// clamp keeps n in [1, max], with def for n <= 0.
func clamp(n int32, def, max int) int {
	if n <= 0 {
		return def
	}
	return min(int(n), max)
}

func invalid(format string, a ...any) error {
	return connect.NewError(connect.CodeInvalidArgument, fmt.Errorf(format, a...))
}

func notFound(format string, a ...any) error {
	return connect.NewError(connect.CodeNotFound, fmt.Errorf(format, a...))
}

func internal(err error) error { return connect.NewError(connect.CodeInternal, err) }

// reversed returns a copy of xs, newest (last) first.
func reversed[T any](xs []T) []T {
	out := make([]T, len(xs))
	for i, x := range xs {
		out[len(xs)-1-i] = x
	}
	return out
}

// cut shortens s to n runes, adding "..." when cut.
func cut(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= n {
		return string(r)
	}
	return string(r[:n]) + "..."
}
