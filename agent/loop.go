package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// DefaultMaxTurns is used when Agent.MaxTurns is 0.
const DefaultMaxTurns = 10

// ErrMaxTurns is returned when the model still asks for tools after
// MaxTurns model calls in one Run.
var ErrMaxTurns = errors.New("agent: max turns reached without a final answer")

// BeforeTool may refuse a tool call by returning an error. The refusal is
// shown to the model as an error result; the run goes on. This is where
// the risk engine and human approvals plug in.
type BeforeTool func(ctx context.Context, call ToolCall, tool *Tool) error

// Agent runs a conversation against a Provider with a set of tools.
type Agent struct {
	Provider Provider
	Tools    *Registry // may be nil: no tools
	System   string
	// FinalSchema, when set, makes the final answer a JSON object that
	// matches it (Result.Structured).
	FinalSchema json.RawMessage
	// MaxTurns caps model calls per Run (default DefaultMaxTurns).
	MaxTurns int
	// Budget caps model calls across runs (nil = no cap).
	Budget     *Budget
	BeforeTool BeforeTool
	// Now is the clock for log times (default time.Now).
	Now func() time.Time
}

// Result of one Run.
type Result struct {
	Text       string
	Structured json.RawMessage
	Turns      int   // model calls in this run
	Usage      Usage // usage of this run
}

// Run adds input as a user message and loops: call the model, run the tool
// calls it asks for, call again, until a final answer, MaxTurns or the
// budget. Unknown tools, bad args, refusals and handler errors go back to
// the model as error results; they never end the run.
func (a *Agent) Run(ctx context.Context, s *Session, input string) (Result, error) {
	if a.Provider == nil {
		return Result{}, errors.New("agent: no provider")
	}
	maxTurns := a.MaxTurns
	if maxTurns <= 0 {
		maxTurns = DefaultMaxTurns
	}
	var res Result
	s.Messages = append(s.Messages, Message{Role: RoleUser, Content: input})
	a.log(s, KindUser, map[string]string{"text": input}, nil)

	for res.Turns < maxTurns {
		if err := ctx.Err(); err != nil {
			return res, a.fail(s, err)
		}
		if err := a.Budget.Take(); err != nil {
			return res, a.fail(s, err)
		}
		s.turn++
		res.Turns++
		resp, err := a.Provider.Complete(ctx, Request{
			System:      a.System,
			Messages:    s.Messages,
			Tools:       a.Tools.Specs(),
			FinalSchema: a.FinalSchema,
		})
		if resp.Usage.Calls == 0 && err == nil {
			resp.Usage.Calls = 1
		}
		res.Usage = res.Usage.Add(resp.Usage)
		s.Usage = s.Usage.Add(resp.Usage)
		if err != nil {
			return res, a.fail(s, err)
		}
		// Give calls their ids before logging, so the model event and the
		// tool events name the same ids.
		for i := range resp.ToolCalls {
			if resp.ToolCalls[i].ID == "" {
				resp.ToolCalls[i].ID = fmt.Sprintf("c%d_%d", s.turn, i+1)
			}
			if len(resp.ToolCalls[i].Args) == 0 {
				resp.ToolCalls[i].Args = json.RawMessage(`{}`)
			}
		}
		u := resp.Usage
		a.log(s, KindModel, modelPayload(resp), &u)

		if resp.Final() {
			s.Messages = append(s.Messages, Message{Role: RoleAssistant, Content: finalText(resp)})
			res.Text = resp.Text
			res.Structured = resp.Structured
			fp := map[string]any{"text": resp.Text}
			if len(resp.Structured) > 0 {
				fp["structured"] = resp.Structured
			}
			a.log(s, KindFinal, fp, &res.Usage)
			return res, nil
		}

		calls := resp.ToolCalls
		s.Messages = append(s.Messages, Message{Role: RoleAssistant, Content: resp.Text, ToolCalls: calls})
		for _, c := range calls {
			a.log(s, KindToolCall, c, nil)
			out, isErr := a.runTool(ctx, c)
			s.Messages = append(s.Messages, Message{Role: RoleTool, ToolCallID: c.ID, ToolName: c.Name, Content: out, IsError: isErr})
			a.log(s, KindToolResult, map[string]any{"id": c.ID, "name": c.Name, "content": json.RawMessage(out), "is_error": isErr}, nil)
		}
	}
	return res, a.fail(s, ErrMaxTurns)
}

// runTool runs one call and returns its JSON result and whether it is an
// error result.
func (a *Agent) runTool(ctx context.Context, c ToolCall) (string, bool) {
	t, ok := a.Tools.Get(c.Name)
	if !ok {
		return errJSON(fmt.Sprintf("unknown tool %q", c.Name)), true
	}
	if err := ValidateArgs(t.InputSchema, c.Args); err != nil {
		return errJSON("bad args: " + err.Error()), true
	}
	if a.BeforeTool != nil {
		if err := a.BeforeTool(ctx, c, t); err != nil {
			return errJSON("refused: " + err.Error()), true
		}
	}
	v, err := safeCall(ctx, t.Handler, c.Args)
	if err != nil {
		return errJSON(err.Error()), true
	}
	b, err := json.Marshal(v)
	if err != nil {
		return errJSON("result is not JSON: " + err.Error()), true
	}
	return string(b), false
}

func safeCall(ctx context.Context, h Handler, args json.RawMessage) (v any, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("tool panicked: %v", r)
		}
	}()
	return h(ctx, args)
}

func errJSON(msg string) string {
	b, _ := json.Marshal(map[string]string{"error": msg})
	return string(b)
}

func finalText(r Response) string {
	if len(r.Structured) > 0 {
		return string(r.Structured)
	}
	return r.Text
}

func modelPayload(r Response) map[string]any {
	p := map[string]any{}
	if r.Text != "" {
		p["text"] = r.Text
	}
	if len(r.ToolCalls) > 0 {
		p["tool_calls"] = r.ToolCalls
	}
	if len(r.Structured) > 0 {
		p["structured"] = r.Structured
	}
	return p
}

func (a *Agent) fail(s *Session, err error) error {
	a.log(s, KindError, map[string]string{"error": err.Error()}, nil)
	return err
}

func (a *Agent) log(s *Session, kind string, payload any, u *Usage) {
	if s.Log == nil {
		return
	}
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	b, err := json.Marshal(payload)
	if err != nil {
		b, _ = json.Marshal(map[string]string{"error": "payload: " + err.Error()})
	}
	_ = s.Log.Write(Event{Time: now().UTC(), Session: s.ID, Turn: s.turn, Kind: kind, Payload: b, Usage: u})
}
