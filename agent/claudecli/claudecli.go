// Package claudecli is an agent.Provider that runs the Claude Code CLI
// (`claude -p`) once per model turn, on the signed-in Claude account of the
// machine (no API key).
//
// The CLI's own tools are switched off, so tool calls are emulated: every
// turn passes a JSON schema whose answer is either "call tool X with these
// args" or "final answer". See docs/agent.md for the flags and why each one
// is there, the leak findings, the usage guard and the errors.
package claudecli

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/wargasipil/trade_harness/agent"
)

// Defaults.
const (
	DefaultTimeout        = 120 * time.Second
	DefaultMaxCallsPerDay = 300
	DefaultBackoff        = time.Minute
	DefaultMaxBackoff     = 30 * time.Minute
	// maxArgBytes keeps the command line under Windows' limit (32767
	// characters) with room for the other flags and the path.
	maxArgBytes = 30000
	maxOutput   = 16 << 20
)

// Errors. Test them with errors.Is.
var (
	// ErrRateLimited: the CLI reported a usage or rate limit, or the
	// provider is still in the backoff window after one.
	ErrRateLimited = errors.New("claudecli: rate or usage limited")
	// ErrDailyCap: MaxCallsPerDay calls were already made today.
	ErrDailyCap = errors.New("claudecli: daily call cap reached")
	// ErrTimeout: one call ran longer than Timeout and was killed.
	ErrTimeout = errors.New("claudecli: call timed out")
	// ErrCLI: the CLI failed or answered with is_error.
	ErrCLI = errors.New("claudecli: CLI error")
	// ErrNotFound: the claude executable could not be started.
	ErrNotFound = errors.New("claudecli: claude executable not found")
)

// Config of the provider.
type Config struct {
	// Command is the claude executable (default "claude" on PATH).
	Command string
	// Model is passed as --model when set (an alias such as "sonnet" or a
	// full name). Empty uses the CLI's default.
	Model string
	// DataDir is the harness data dir. The provider uses <DataDir>/claude:
	// an empty work dir the CLI runs in, temp prompt files and usage.json.
	DataDir string
	// Timeout per call (default DefaultTimeout).
	Timeout time.Duration
	// MaxCallsPerDay caps calls per local calendar day (default
	// DefaultMaxCallsPerDay; negative = no cap).
	MaxCallsPerDay int
	// Backoff is the first wait after a rate limit; it doubles on each
	// further limit up to MaxBackoff and resets after a success.
	Backoff    time.Duration
	MaxBackoff time.Duration
	// Env is added to the CLI's environment (tests use it).
	Env []string
	// Now is the clock (default time.Now).
	Now func() time.Time
}

// Provider runs `claude -p`. It is safe for concurrent use.
type Provider struct {
	cfg   Config
	dir   string
	guard *guard
}

// New checks the config and prepares <DataDir>/claude.
func New(cfg Config) (*Provider, error) {
	if cfg.DataDir == "" {
		return nil, errors.New("claudecli: DataDir is required")
	}
	if cfg.Command == "" {
		cfg.Command = "claude"
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = DefaultTimeout
	}
	if cfg.MaxCallsPerDay == 0 {
		cfg.MaxCallsPerDay = DefaultMaxCallsPerDay
	}
	if cfg.Backoff <= 0 {
		cfg.Backoff = DefaultBackoff
	}
	if cfg.MaxBackoff <= 0 {
		cfg.MaxBackoff = DefaultMaxBackoff
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	dir := filepath.Join(cfg.DataDir, "claude")
	for _, d := range []string{filepath.Join(dir, "work"), filepath.Join(dir, "tmp")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	return &Provider{cfg: cfg, dir: dir, guard: newGuard(filepath.Join(dir, "usage.json"), cfg)}, nil
}

// UsageToday returns today's call count and the cap.
func (p *Provider) UsageToday() (calls, cap int) {
	return p.guard.today(), p.cfg.MaxCallsPerDay
}

// cliResult is the part of `--output-format json` the provider reads.
type cliResult struct {
	Type             string          `json:"type"`
	Subtype          string          `json:"subtype"`
	IsError          bool            `json:"is_error"`
	DurationMS       int64           `json:"duration_ms"`
	NumTurns         int             `json:"num_turns"`
	TotalCostUSD     float64         `json:"total_cost_usd"`
	Result           string          `json:"result"`
	StructuredOutput json.RawMessage `json:"structured_output"`
	APIErrorStatus   json.RawMessage `json:"api_error_status"`
	Usage            struct {
		InputTokens              int `json:"input_tokens"`
		CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		CacheReadInputTokens     int `json:"cache_read_input_tokens"`
		OutputTokens             int `json:"output_tokens"`
	} `json:"usage"`
}

// Complete runs one `claude -p`.
func (p *Provider) Complete(ctx context.Context, req agent.Request) (agent.Response, error) {
	if err := p.guard.before(); err != nil {
		return agent.Response{}, err
	}
	mode, schema, err := stepSchema(req)
	if err != nil {
		return agent.Response{}, err
	}
	system := renderSystem(req, mode)
	prompt := renderPrompt(req, mode)

	spFile, err := p.writeTemp("system", system)
	if err != nil {
		return agent.Response{}, err
	}
	defer os.Remove(spFile)

	args := Args(spFile, schema, p.cfg.Model)
	n := 0
	for _, a := range args {
		n += len(a) + 3
	}
	if n > maxArgBytes {
		return agent.Response{}, fmt.Errorf("claudecli: schema too large for the command line (%d bytes)", n)
	}

	cctx, cancel := context.WithTimeout(ctx, p.cfg.Timeout)
	defer cancel()
	start := time.Now()
	p.guard.count()
	stdout, stderr, runErr := run(cctx, p.cfg.Command, args, filepath.Join(p.dir, "work"), prompt, p.cfg.Env)
	elapsed := time.Since(start)
	if runErr != nil {
		switch {
		case ctx.Err() != nil:
			return agent.Response{}, ctx.Err()
		case cctx.Err() != nil:
			return agent.Response{}, fmt.Errorf("%w after %s", ErrTimeout, p.cfg.Timeout)
		case errors.Is(runErr, ErrNotFound):
			return agent.Response{}, runErr
		}
	}

	var r cliResult
	if jerr := json.Unmarshal(bytes.TrimSpace(stdout), &r); jerr != nil || r.Type != "result" {
		text := snippet(string(stderr) + " " + string(stdout))
		if looksLimited(text) {
			return agent.Response{}, p.guard.limited(text)
		}
		return agent.Response{}, fmt.Errorf("%w: no result JSON (exit: %v): %s", ErrCLI, runErr, text)
	}
	resp := agent.Response{
		Raw: json.RawMessage(bytes.TrimSpace(stdout)),
		Usage: agent.Usage{
			Calls:        1,
			InputTokens:  r.Usage.InputTokens + r.Usage.CacheCreationInputTokens + r.Usage.CacheReadInputTokens,
			OutputTokens: r.Usage.OutputTokens,
			Duration:     elapsed,
			CostUSD:      r.TotalCostUSD,
		},
	}
	if r.IsError || r.Subtype != "success" {
		text := snippet(r.Result + " " + string(stderr))
		if string(r.APIErrorStatus) == "429" || looksLimited(text) {
			return resp, p.guard.limited(text)
		}
		return resp, fmt.Errorf("%w: %s: %s", ErrCLI, r.Subtype, text)
	}
	p.guard.success()
	if err := parseStep(mode, req, r, &resp); err != nil {
		return resp, err
	}
	return resp, nil
}

// Args returns the CLI arguments for one call (exported for docs and
// tests). The prompt goes on stdin, never on the command line.
func Args(systemPromptFile string, schema json.RawMessage, model string) []string {
	args := []string{
		"-p",
		"--tools", "",
		"--strict-mcp-config",
		"--no-session-persistence",
		"--setting-sources", "",
		"--output-format", "json",
		"--system-prompt-file", systemPromptFile,
	}
	if len(schema) > 0 {
		args = append(args, "--json-schema", string(schema))
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	return args
}

func (p *Provider) writeTemp(prefix, content string) (string, error) {
	var r [6]byte
	_, _ = rand.Read(r[:])
	f := filepath.Join(p.dir, "tmp", prefix+"-"+hex.EncodeToString(r[:])+".txt")
	return f, os.WriteFile(f, []byte(content), 0o600)
}

var limitRE = regexp.MustCompile(`(?i)usage limit|rate[ _-]?limit|hit your (usage )?limit|limit reached|too many requests|\b429\b|overloaded|\b529\b|quota`)

func looksLimited(s string) bool { return limitRE.MatchString(s) }

func snippet(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 400 {
		s = s[:400] + "..."
	}
	return s
}
