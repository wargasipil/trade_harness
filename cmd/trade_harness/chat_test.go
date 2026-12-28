package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wargasipil/trade_harness/agent"
	"github.com/wargasipil/trade_harness/agent/claudecli"
	"github.com/wargasipil/trade_harness/agent/fake"
)

func withFake(t *testing.T, p *fake.Provider) {
	t.Helper()
	old := newProvider
	newProvider = func(cfg claudecli.Config) (agent.Provider, error) {
		if cfg.DataDir == "" {
			t.Fatal("no data dir passed to the provider")
		}
		return p, nil
	}
	t.Cleanup(func() { newProvider = old })
}

func runCLI(t *testing.T, stdin string, args ...string) (string, string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	err := app(strings.NewReader(stdin), &out, &errb).Run(context.Background(), append([]string{"trade_harness"}, args...))
	return out.String(), errb.String(), err
}

func TestChatOneShot(t *testing.T) {
	p := fake.New(fake.Call("clock", `{}`), fake.Step{Fn: func(r agent.Request) (agent.Response, error) {
		last := r.Messages[len(r.Messages)-1]
		var now struct {
			WIBClock string `json:"wib_clock"`
		}
		_ = json.Unmarshal([]byte(last.Content), &now)
		return agent.Response{Text: "It is " + now.WIBClock + " WIB."}, nil
	}})
	withFake(t, p)
	data := t.TempDir()
	out, errOut, err := runCLI(t, "", "--data", data, "chat", "-p", "What time is it in WIB?")
	if err != nil {
		t.Fatal(err, errOut)
	}
	if !strings.HasPrefix(out, "It is ") || !strings.HasSuffix(strings.TrimSpace(out), " WIB.") || len(out) < 15 {
		t.Fatalf("out %q", out)
	}
	if p.Requests[0].Tools[0].Name != "clock" {
		t.Fatal("clock tool not offered")
	}
	logs, _ := filepath.Glob(filepath.Join(data, "sessions", "*.jsonl"))
	if len(logs) != 1 || !strings.Contains(errOut, logs[0]) {
		t.Fatalf("logs %v, stderr %q", logs, errOut)
	}
	evs, _ := agent.ReadLog(logs[0])
	if len(evs) != 6 || evs[2].Kind != agent.KindToolCall {
		t.Fatalf("events %+v", evs)
	}
}

func TestChatInteractive(t *testing.T) {
	p := fake.New(fake.Step{Text: "one"}, fake.Step{Text: "two"})
	withFake(t, p)
	out, errOut, err := runCLI(t, "first\nsecond\nexit\nnever\n", "--data", t.TempDir(), "chat")
	if err != nil {
		t.Fatal(err, errOut)
	}
	if out != "one\ntwo\n" || len(p.Requests) != 2 || len(p.Requests[1].Messages) != 3 {
		t.Fatalf("out %q requests %d", out, len(p.Requests))
	}
	if !strings.Contains(errOut, "session: 2 call(s)") {
		t.Fatalf("stderr %q", errOut)
	}
}

func TestDefaultDataNotInRepo(t *testing.T) {
	d := defaultData()
	wd, _ := os.Getwd()
	if d == "" || strings.HasPrefix(d, filepath.Dir(filepath.Dir(wd))) {
		t.Fatalf("default data dir %q is inside the repo", d)
	}
}
