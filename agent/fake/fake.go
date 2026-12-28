// Package fake is a scripted agent.Provider for tests: each Complete
// returns the next scripted step and records the request it got.
package fake

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/wargasipil/trade_harness/agent"
)

// Step is one scripted model turn. Set exactly one of Err, Calls,
// Structured or Text; Fn, when set, decides the response from the request.
type Step struct {
	Text       string
	Calls      []agent.ToolCall
	Structured string
	Err        error
	Fn         func(agent.Request) (agent.Response, error)
}

// ErrNoMoreSteps is returned when the script has run out.
var ErrNoMoreSteps = errors.New("fake: no more scripted steps")

// Provider replays Steps in order.
type Provider struct {
	mu       sync.Mutex
	Steps    []Step
	Requests []agent.Request // every request received, in order
}

// New returns a provider that replays steps.
func New(steps ...Step) *Provider { return &Provider{Steps: steps} }

// Call is a helper for a tool call step.
func Call(name, args string) Step {
	return Step{Calls: []agent.ToolCall{{Name: name, Args: json.RawMessage(args)}}}
}

// Complete returns the next step.
func (p *Provider) Complete(ctx context.Context, req agent.Request) (agent.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	// Copy the messages: the loop keeps appending to the session's slice.
	req.Messages = append([]agent.Message(nil), req.Messages...)
	p.Requests = append(p.Requests, req)
	if err := ctx.Err(); err != nil {
		return agent.Response{}, err
	}
	if len(p.Steps) == 0 {
		return agent.Response{}, ErrNoMoreSteps
	}
	s := p.Steps[0]
	p.Steps = p.Steps[1:]
	u := agent.Usage{Calls: 1}
	switch {
	case s.Fn != nil:
		r, err := s.Fn(req)
		if r.Usage.Calls == 0 {
			r.Usage = u
		}
		return r, err
	case s.Err != nil:
		return agent.Response{}, s.Err
	case len(s.Calls) > 0:
		return agent.Response{ToolCalls: s.Calls, Usage: u}, nil
	case s.Structured != "":
		return agent.Response{Structured: json.RawMessage(s.Structured), Usage: u}, nil
	}
	return agent.Response{Text: s.Text, Usage: u}, nil
}
