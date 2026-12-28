package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/wargasipil/trade_harness/agent"
	"github.com/wargasipil/trade_harness/agent/fake"
)

func echoTools(t *testing.T, calls *int) *agent.Registry {
	t.Helper()
	r := agent.NewRegistry()
	r.MustAdd(agent.Tool{
		Name:        "add",
		Description: "Adds two integers.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"a":{"type":"integer"},"b":{"type":"integer"}},"required":["a","b"],"additionalProperties":false}`),
		ReadOnly:    true,
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			*calls++
			var in struct{ A, B int }
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, err
			}
			return map[string]int{"sum": in.A + in.B}, nil
		},
	})
	r.MustAdd(agent.Tool{
		Name:    "boom",
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) { return nil, errors.New("exploded") },
	})
	r.MustAdd(agent.Tool{
		Name:    "panics",
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) { panic("oops") },
	})
	return r
}

func newSession(t *testing.T) *agent.Session {
	t.Helper()
	log, err := agent.OpenLog(t.TempDir(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close() })
	return agent.NewSession("s1", log)
}

func kinds(t *testing.T, s *agent.Session) string {
	t.Helper()
	evs, err := agent.ReadLog(s.Log.Path())
	if err != nil {
		t.Fatal(err)
	}
	var k []string
	for _, e := range evs {
		k = append(k, e.Kind)
	}
	return strings.Join(k, ",")
}

func lastTool(req agent.Request) agent.Message {
	return req.Messages[len(req.Messages)-1]
}

func TestToolCallThenFinal(t *testing.T) {
	var n int
	p := fake.New(fake.Call("add", `{"a":2,"b":3}`), fake.Step{Text: "5"})
	a := &agent.Agent{Provider: p, Tools: echoTools(t, &n), System: "sys"}
	s := newSession(t)
	res, err := a.Run(context.Background(), s, "2+3?")
	if err != nil {
		t.Fatal(err)
	}
	if res.Text != "5" || res.Turns != 2 || res.Usage.Calls != 2 || n != 1 {
		t.Fatalf("res=%+v calls=%d", res, n)
	}
	m := lastTool(p.Requests[1])
	if m.Role != agent.RoleTool || m.IsError || m.Content != `{"sum":5}` || m.ToolCallID != "c1_1" {
		t.Fatalf("tool message: %+v", m)
	}
	if p.Requests[0].System != "sys" || len(p.Requests[0].Tools) != 3 {
		t.Fatalf("request: %+v", p.Requests[0])
	}
	if got := kinds(t, s); got != "user,model,tool_call,tool_result,model,final" {
		t.Fatalf("log kinds: %s", got)
	}
	// A second Run continues the same conversation.
	p.Steps = []fake.Step{{Text: "bye"}}
	if _, err := a.Run(context.Background(), s, "thanks"); err != nil {
		t.Fatal(err)
	}
	if got := len(p.Requests[2].Messages); got != 5 {
		t.Fatalf("second run sees %d messages, want 5", got)
	}
}

func TestErrorResultsGoBackToTheModel(t *testing.T) {
	cases := []struct {
		name, tool, args, want string
	}{
		{"unknown tool", "nope", `{}`, `unknown tool \"nope\"`},
		{"missing arg", "add", `{"a":1}`, `missing required field \"b\"`},
		{"wrong type", "add", `{"a":"1","b":2}`, `args.a: want integer, got string`},
		{"extra field", "add", `{"a":1,"b":2,"c":3}`, `unknown field \"c\"`},
		{"not json", "add", `{a:1`, `bad args`},
		{"handler error", "boom", `{}`, `exploded`},
		{"handler panic", "panics", `{}`, `tool panicked: oops`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var n int
			p := fake.New(fake.Call(c.tool, c.args), fake.Step{Text: "ok"})
			a := &agent.Agent{Provider: p, Tools: echoTools(t, &n)}
			res, err := a.Run(context.Background(), newSession(t), "go")
			if err != nil || res.Text != "ok" {
				t.Fatalf("run: %v %+v", err, res)
			}
			m := lastTool(p.Requests[1])
			if !m.IsError || !strings.Contains(m.Content, c.want) {
				t.Fatalf("tool message %+v, want error containing %s", m, c.want)
			}
			if c.tool == "add" && n != 0 {
				t.Fatal("handler ran on bad args")
			}
		})
	}
}

func TestMaxTurns(t *testing.T) {
	var n int
	var steps []fake.Step
	for i := 0; i < 5; i++ {
		steps = append(steps, fake.Call("add", `{"a":1,"b":1}`))
	}
	a := &agent.Agent{Provider: fake.New(steps...), Tools: echoTools(t, &n), MaxTurns: 3}
	s := newSession(t)
	res, err := a.Run(context.Background(), s, "loop")
	if !errors.Is(err, agent.ErrMaxTurns) || res.Turns != 3 || n != 3 {
		t.Fatalf("err=%v turns=%d calls=%d", err, res.Turns, n)
	}
	if !strings.HasSuffix(kinds(t, s), ",error") {
		t.Fatal("no error event in the log")
	}
}

func TestDefaultMaxTurns(t *testing.T) {
	var n int
	var steps []fake.Step
	for i := 0; i < 20; i++ {
		steps = append(steps, fake.Call("add", `{"a":1,"b":1}`))
	}
	a := &agent.Agent{Provider: fake.New(steps...), Tools: echoTools(t, &n)}
	res, err := a.Run(context.Background(), newSession(t), "loop")
	if !errors.Is(err, agent.ErrMaxTurns) || res.Turns != agent.DefaultMaxTurns {
		t.Fatalf("err=%v turns=%d", err, res.Turns)
	}
}

func TestBudget(t *testing.T) {
	var n int
	b := &agent.Budget{Max: 3}
	a := &agent.Agent{Provider: fake.New(fake.Call("add", `{"a":1,"b":1}`), fake.Step{Text: "a"}, fake.Call("add", `{"a":1,"b":1}`), fake.Step{Text: "b"}), Tools: echoTools(t, &n), Budget: b}
	s := newSession(t)
	if _, err := a.Run(context.Background(), s, "one"); err != nil {
		t.Fatal(err)
	}
	_, err := a.Run(context.Background(), s, "two")
	if !errors.Is(err, agent.ErrBudget) || b.Used() != 3 {
		t.Fatalf("err=%v used=%d", err, b.Used())
	}
}

func TestBeforeToolRefusal(t *testing.T) {
	var n int
	p := fake.New(fake.Call("add", `{"a":1,"b":1}`), fake.Step{Text: "refused, fine"})
	a := &agent.Agent{Provider: p, Tools: echoTools(t, &n),
		BeforeTool: func(ctx context.Context, c agent.ToolCall, tool *agent.Tool) error {
			return fmt.Errorf("risk engine says no to %s", tool.Name)
		}}
	if _, err := a.Run(context.Background(), newSession(t), "go"); err != nil {
		t.Fatal(err)
	}
	m := lastTool(p.Requests[1])
	if n != 0 || !m.IsError || !strings.Contains(m.Content, "refused: risk engine says no to add") {
		t.Fatalf("calls=%d msg=%+v", n, m)
	}
}

func TestProviderErrorAndStructured(t *testing.T) {
	a := &agent.Agent{Provider: fake.New(fake.Step{Err: errors.New("cli down")})}
	s := newSession(t)
	if _, err := a.Run(context.Background(), s, "x"); err == nil || err.Error() != "cli down" {
		t.Fatalf("err=%v", err)
	}
	if kinds(t, s) != "user,error" {
		t.Fatalf("kinds=%s", kinds(t, s))
	}

	a = &agent.Agent{Provider: fake.New(fake.Step{Structured: `{"regime":"range"}`}), FinalSchema: json.RawMessage(`{"type":"object"}`)}
	res, err := a.Run(context.Background(), newSession(t), "x")
	if err != nil || string(res.Structured) != `{"regime":"range"}` {
		t.Fatalf("res=%+v err=%v", res, err)
	}
}

func TestSessionLogFormat(t *testing.T) {
	var n int
	p := fake.New(fake.Call("add", `{"a":2,"b":2}`), fake.Step{Text: "4"})
	a := &agent.Agent{Provider: p, Tools: echoTools(t, &n)}
	s := newSession(t)
	if _, err := a.Run(context.Background(), s, "2+2"); err != nil {
		t.Fatal(err)
	}
	evs, err := agent.ReadLog(s.Log.Path())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range evs {
		if e.Session != "s1" || e.Time.IsZero() || e.Time.Location().String() != "UTC" {
			t.Fatalf("bad event %+v", e)
		}
	}
	var tr struct {
		ID      string          `json:"id"`
		Name    string          `json:"name"`
		Content json.RawMessage `json:"content"`
		IsError bool            `json:"is_error"`
	}
	if err := json.Unmarshal(evs[3].Payload, &tr); err != nil || tr.Name != "add" || string(tr.Content) != `{"sum":4}` {
		t.Fatalf("tool_result payload %s: %v", evs[3].Payload, err)
	}
	var mp struct {
		ToolCalls []agent.ToolCall `json:"tool_calls"`
	}
	if err := json.Unmarshal(evs[1].Payload, &mp); err != nil || len(mp.ToolCalls) != 1 || mp.ToolCalls[0].ID != tr.ID {
		t.Fatalf("model event ids %s vs %s", evs[1].Payload, tr.ID)
	}
	if evs[1].Usage == nil || evs[1].Usage.Calls != 1 || evs[5].Usage.Calls != 2 {
		t.Fatalf("usage: model=%+v final=%+v", evs[1].Usage, evs[5].Usage)
	}
}

func TestRegistry(t *testing.T) {
	r := agent.NewRegistry()
	h := func(ctx context.Context, args json.RawMessage) (any, error) { return nil, nil }
	for _, bad := range []agent.Tool{
		{Name: "", Handler: h},
		{Name: "has space", Handler: h},
		{Name: "nohandler"},
		{Name: "arr", Handler: h, InputSchema: json.RawMessage(`{"type":"array"}`)},
	} {
		if err := r.Add(bad); err == nil {
			t.Errorf("Add(%q) should fail", bad.Name)
		}
	}
	r.MustAdd(agent.Tool{Name: "b", Handler: h})
	r.MustAdd(agent.Tool{Name: "a", Handler: h})
	if err := r.Add(agent.Tool{Name: "a", Handler: h}); err == nil {
		t.Error("duplicate accepted")
	}
	if s := r.Specs(); s[0].Name != "b" || s[1].Name != "a" {
		t.Fatalf("order not kept: %+v", s)
	}
}

func TestValidateArgsEnum(t *testing.T) {
	s := json.RawMessage(`{"type":"object","properties":{"side":{"type":"string","enum":["long","short"]},"n":{"type":"number"},"tags":{"type":"array","items":{"type":"string"}}}}`)
	if err := agent.ValidateArgs(s, json.RawMessage(`{"side":"long","n":1.5,"tags":["a"]}`)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{`{"side":"buy"}`, `{"n":"x"}`, `{"tags":[1]}`, `[]`} {
		if err := agent.ValidateArgs(s, json.RawMessage(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}
