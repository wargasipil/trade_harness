package claudecli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/wargasipil/trade_harness/agent"
)

// The test binary doubles as a fake `claude`: when TH_FAKE_CLAUDE is set,
// TestMain acts as the CLI instead of running tests.
func TestMain(m *testing.M) {
	if mode := os.Getenv("TH_FAKE_CLAUDE"); mode != "" {
		os.Exit(fakeClaude(mode))
	}
	os.Exit(m.Run())
}

func fakeClaude(mode string) int {
	dir := os.Getenv("TH_FAKE_DIR")
	if mode == "child" { // a grandchild that beats until killed
		for {
			_ = os.WriteFile(filepath.Join(dir, "beat"), []byte(time.Now().Format(time.RFC3339Nano)), 0o644)
			time.Sleep(50 * time.Millisecond)
		}
	}
	stdin, _ := readAll(os.Stdin)
	args, _ := json.Marshal(os.Args[1:])
	wd, _ := os.Getwd()
	_ = os.WriteFile(filepath.Join(dir, "args.json"), args, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "stdin.txt"), stdin, 0o644)
	_ = os.WriteFile(filepath.Join(dir, "cwd.txt"), []byte(wd), 0o644)
	// the system prompt file is deleted after the call; keep a copy
	for i, a := range os.Args {
		if a == "--system-prompt-file" && i+1 < len(os.Args) {
			b, _ := os.ReadFile(os.Args[i+1])
			_ = os.WriteFile(filepath.Join(dir, "system.txt"), b, 0o644)
		}
	}
	ok := func(extra string) {
		fmt.Printf(`{"type":"result","subtype":"success","is_error":false,"duration_ms":6000,"num_turns":2,"total_cost_usd":0.0123,"usage":{"input_tokens":3,"cache_creation_input_tokens":100,"cache_read_input_tokens":50,"output_tokens":40}%s}`, extra)
	}
	switch mode {
	case "text":
		ok(`,"result":"hello there"`)
	case "tool":
		ok(`,"result":"","structured_output":{"step":{"action":"tool","tool":"clock","args":{}}}`)
	case "final":
		ok(`,"result":"","structured_output":{"step":{"action":"final","final":"It is 20:00 WIB."}}`)
	case "final_structured":
		ok(`,"result":"","structured_output":{"step":{"action":"final","final":{"regime":"range"}}}`)
	case "structured":
		ok(`,"result":"","structured_output":{"regime":"range"}`)
	case "is_error":
		fmt.Print(`{"type":"result","subtype":"error_during_execution","is_error":true,"result":"something broke"}`)
	case "rate":
		fmt.Print(`{"type":"result","subtype":"success","is_error":true,"api_error_status":429,"result":"Claude AI usage limit reached|1798420000"}`)
	case "rate_stderr":
		fmt.Fprint(os.Stderr, "Error: You've hit your usage limit. Try again later.")
		return 1
	case "garbage":
		fmt.Print("not json at all")
		fmt.Fprint(os.Stderr, "panic in the CLI")
		return 2
	case "sleep":
		exe, _ := os.Executable()
		child := exec.Command(exe)
		child.Env = append(os.Environ(), "TH_FAKE_CLAUDE=child")
		_ = child.Start()
		_ = os.WriteFile(filepath.Join(dir, "child.pid"), []byte(strconv.Itoa(child.Process.Pid)), 0o644)
		time.Sleep(60 * time.Second)
	}
	return 0
}

func readAll(f *os.File) ([]byte, error) {
	var out []byte
	buf := make([]byte, 4096)
	for {
		n, err := f.Read(buf)
		out = append(out, buf[:n]...)
		if err != nil {
			return out, nil
		}
	}
}

type harness struct {
	p    *Provider
	fake string
	data string
}

func newHarness(t *testing.T, mode string, edit ...func(*Config)) *harness {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	fakeDir := t.TempDir()
	data := t.TempDir()
	cfg := Config{
		Command: exe, DataDir: data,
		Env: []string{"TH_FAKE_CLAUDE=" + mode, "TH_FAKE_DIR=" + fakeDir},
	}
	for _, e := range edit {
		e(&cfg)
	}
	p, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return &harness{p: p, fake: fakeDir, data: data}
}

func (h *harness) read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(h.fake, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func clockReq() agent.Request {
	return agent.Request{
		System:   "You are a test.",
		Messages: []agent.Message{{Role: agent.RoleUser, Content: "What time is it in WIB?"}},
		Tools:    []agent.ToolSpec{{Name: "clock", Description: "Returns the time.", InputSchema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)}},
	}
}

func TestExactFlagsAndStdin(t *testing.T) {
	h := newHarness(t, "tool", func(c *Config) { c.Model = "sonnet" })
	resp, err := h.p.Complete(context.Background(), clockReq())
	if err != nil {
		t.Fatal(err)
	}
	var args []string
	_ = json.Unmarshal([]byte(h.read(t, "args.json")), &args)
	want := []string{"-p", "--tools", "", "--strict-mcp-config", "--no-session-persistence",
		"--setting-sources", "", "--output-format", "json", "--system-prompt-file"}
	if !slices.Equal(args[:len(want)], want) {
		t.Fatalf("args %q", args)
	}
	rest := args[len(want):]
	if len(rest) != 5 || !strings.HasSuffix(filepath.ToSlash(rest[0]), "/claude/tmp/"+filepath.Base(rest[0])) ||
		rest[1] != "--json-schema" || rest[3] != "--model" || rest[4] != "sonnet" {
		t.Fatalf("rest %q", rest)
	}
	if slices.Contains(args, "--bare") || strings.Contains(strings.Join(args, " "), "What time") {
		t.Fatal("--bare used or prompt on the command line")
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(rest[2]), &schema); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if !strings.Contains(rest[2], `"tool":{"type":"string","enum":["clock"]}`) {
		t.Fatalf("schema does not enum the tool: %s", rest[2])
	}
	if _, err := os.Stat(rest[0]); !os.IsNotExist(err) {
		t.Fatal("system prompt file not removed after the call")
	}
	stdin := h.read(t, "stdin.txt")
	if !strings.Contains(stdin, "=== user\nWhat time is it in WIB?\n") || !strings.HasSuffix(stdin, "Give the next step: call one tool, or the final answer.") {
		t.Fatalf("stdin %q", stdin)
	}
	sys := h.read(t, "system.txt")
	if !strings.HasPrefix(sys, "You are a test.\n\n# Tools") || !strings.Contains(sys, "- clock: Returns the time.") {
		t.Fatalf("system %q", sys)
	}
	if got := h.read(t, "cwd.txt"); filepath.Clean(got) != filepath.Join(h.data, "claude", "work") {
		t.Fatalf("cwd %s", got)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != "clock" || string(resp.ToolCalls[0].Args) != "{}" {
		t.Fatalf("resp %+v", resp)
	}
	if resp.Usage.Calls != 1 || resp.Usage.CostUSD != 0.0123 || resp.Usage.InputTokens != 153 || resp.Usage.OutputTokens != 40 || len(resp.Raw) == 0 {
		t.Fatalf("usage %+v", resp.Usage)
	}
	if n, _ := h.p.UsageToday(); n != 1 {
		t.Fatalf("usage today %d", n)
	}
}

func TestModes(t *testing.T) {
	// plain text: no schema, the prompt is the raw user message
	h := newHarness(t, "text")
	resp, err := h.p.Complete(context.Background(), agent.Request{Messages: []agent.Message{{Role: agent.RoleUser, Content: "hi"}}})
	if err != nil || resp.Text != "hello there" {
		t.Fatalf("%+v %v", resp, err)
	}
	if strings.Contains(h.read(t, "args.json"), "--json-schema") || h.read(t, "stdin.txt") != "hi" {
		t.Fatal("text mode sent a schema or a rendered prompt")
	}
	// final text after a tool result
	h = newHarness(t, "final")
	req := clockReq()
	req.Messages = append(req.Messages,
		agent.Message{Role: agent.RoleAssistant, ToolCalls: []agent.ToolCall{{ID: "c1_1", Name: "clock", Args: json.RawMessage(`{}`)}}},
		agent.Message{Role: agent.RoleTool, ToolCallID: "c1_1", ToolName: "clock", Content: `{"wib":"20:00"}`})
	resp, err = h.p.Complete(context.Background(), req)
	if err != nil || resp.Text != "It is 20:00 WIB." || !resp.Final() {
		t.Fatalf("%+v %v", resp, err)
	}
	if !strings.Contains(h.read(t, "stdin.txt"), "=== tool_call c1_1 clock\n{}\n=== tool_result c1_1 clock\n{\"wib\":\"20:00\"}\n") {
		t.Fatalf("stdin %q", h.read(t, "stdin.txt"))
	}
	// structured final with tools
	h = newHarness(t, "final_structured")
	req = clockReq()
	req.FinalSchema = json.RawMessage(`{"type":"object","properties":{"regime":{"type":"string","enum":["range","unclear"]}},"required":["regime"]}`)
	resp, err = h.p.Complete(context.Background(), req)
	if err != nil || string(resp.Structured) != `{"regime":"range"}` {
		t.Fatalf("%+v %v", resp, err)
	}
	// structured without tools: the final schema is passed as is
	h = newHarness(t, "structured")
	req.Tools = nil
	resp, err = h.p.Complete(context.Background(), req)
	if err != nil || string(resp.Structured) != `{"regime":"range"}` {
		t.Fatalf("%+v %v", resp, err)
	}
	if !strings.Contains(h.read(t, "args.json"), `enum\":[\"range\",\"unclear\"]`) {
		t.Fatalf("args %s", h.read(t, "args.json"))
	}
}

func TestErrors(t *testing.T) {
	h := newHarness(t, "is_error")
	_, err := h.p.Complete(context.Background(), clockReq())
	if !errors.Is(err, ErrCLI) || !strings.Contains(err.Error(), "something broke") {
		t.Fatalf("is_error: %v", err)
	}
	h = newHarness(t, "garbage")
	_, err = h.p.Complete(context.Background(), clockReq())
	if !errors.Is(err, ErrCLI) || !strings.Contains(err.Error(), "panic in the CLI") {
		t.Fatalf("garbage: %v", err)
	}
	_, err = newHarnessCmd(t, filepath.Join(t.TempDir(), "no-such-claude")).Complete(context.Background(), clockReq())
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("not found: %v", err)
	}
}

func newHarnessCmd(t *testing.T, cmd string) *Provider {
	p, err := New(Config{Command: cmd, DataDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRateLimitBackoff(t *testing.T) {
	for _, mode := range []string{"rate", "rate_stderr"} {
		t.Run(mode, func(t *testing.T) {
			now := time.Date(2026, 12, 28, 13, 0, 0, 0, time.UTC)
			clock := func() time.Time { return now }
			h := newHarness(t, mode, func(c *Config) { c.Now = clock; c.Backoff = time.Minute; c.MaxBackoff = 3 * time.Minute })
			_, err := h.p.Complete(context.Background(), clockReq())
			if !errors.Is(err, ErrRateLimited) {
				t.Fatalf("first: %v", err)
			}
			// inside the cooldown: refused without starting the CLI
			_ = os.Remove(filepath.Join(h.fake, "args.json"))
			_, err = h.p.Complete(context.Background(), clockReq())
			if !errors.Is(err, ErrRateLimited) || !strings.Contains(err.Error(), "backing off until") {
				t.Fatalf("cooldown: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(h.fake, "args.json")); statErr == nil {
				t.Fatal("CLI started during the cooldown")
			}
			// after it: tried again, limited again, backoff doubles then caps
			for _, want := range []time.Duration{2 * time.Minute, 3 * time.Minute, 3 * time.Minute} {
				now = now.Add(10 * time.Minute)
				_, err = h.p.Complete(context.Background(), clockReq())
				if !errors.Is(err, ErrRateLimited) || !strings.Contains(err.Error(), "backing off "+want.String()) {
					t.Fatalf("want backoff %s: %v", want, err)
				}
			}
		})
	}
}

func TestDailyCap(t *testing.T) {
	h := newHarness(t, "text", func(c *Config) { c.MaxCallsPerDay = 2 })
	req := agent.Request{Messages: []agent.Message{{Role: agent.RoleUser, Content: "hi"}}}
	for i := 0; i < 2; i++ {
		if _, err := h.p.Complete(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.p.Complete(context.Background(), req); !errors.Is(err, ErrDailyCap) {
		t.Fatalf("want daily cap, got %v", err)
	}
	// the count is on disk: a new provider on the same data dir sees it
	p2, _ := New(Config{Command: "unused", DataDir: h.data, MaxCallsPerDay: 2})
	if _, err := p2.Complete(context.Background(), req); !errors.Is(err, ErrDailyCap) {
		t.Fatalf("second provider: %v", err)
	}
}

func TestTimeoutKillsTree(t *testing.T) {
	h := newHarness(t, "sleep", func(c *Config) { c.Timeout = 1500 * time.Millisecond })
	start := time.Now()
	_, err := h.p.Complete(context.Background(), clockReq())
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("want timeout, got %v", err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("took %s", d)
	}
	assertChildDead(t, h)
}

func TestCancelKillsTree(t *testing.T) {
	h := newHarness(t, "sleep")
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		// cancel once the grandchild is up
		for i := 0; i < 200; i++ {
			if _, err := os.Stat(filepath.Join(h.fake, "beat")); err == nil {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		cancel()
	}()
	_, err := h.p.Complete(ctx, clockReq())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("want canceled, got %v", err)
	}
	assertChildDead(t, h)
}

// assertChildDead checks the grandchild's heartbeat file stops changing.
func assertChildDead(t *testing.T, h *harness) {
	t.Helper()
	beat := filepath.Join(h.fake, "beat")
	if _, err := os.Stat(beat); err != nil {
		t.Fatalf("grandchild never started: %v", err)
	}
	time.Sleep(300 * time.Millisecond)
	a, _ := os.ReadFile(beat)
	time.Sleep(500 * time.Millisecond)
	b, _ := os.ReadFile(beat)
	if string(a) != string(b) {
		t.Fatal("grandchild still running after the kill")
	}
}

func TestStepSchemaAndRender(t *testing.T) {
	req := clockReq()
	req.Tools = append(req.Tools, agent.ToolSpec{Name: "quote", Description: "Price.", InputSchema: json.RawMessage(`{"type":"object","properties":{"symbol":{"type":"string","enum":["XAUUSD"]}},"required":["symbol"]}`)})
	m, s, err := stepSchema(req)
	if err != nil || m != modeSteps {
		t.Fatal(m, err)
	}
	var v map[string]any
	if err := json.Unmarshal(s, &v); err != nil {
		t.Fatal(err)
	}
	any := v["properties"].(map[string]any)["step"].(map[string]any)["anyOf"].([]any)
	if len(any) != 3 {
		t.Fatalf("want 2 tool variants + final, got %d", len(any))
	}
	// deterministic rendering
	a, b := renderPrompt(req, m), renderPrompt(req, m)
	if a != b || renderSystem(req, m) != renderSystem(req, m) {
		t.Fatal("rendering is not deterministic")
	}
	if _, _, err := stepSchema(agent.Request{FinalSchema: json.RawMessage(`{"type":"string"}`)}); err == nil {
		t.Fatal("non-object final schema without tools must fail")
	}
}
