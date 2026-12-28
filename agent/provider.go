// Package agent is a small, generic agent loop: a Provider (the model), a
// tool Registry, and Run, which calls the model and executes the tools it
// asks for until it gives a final answer.
//
// The package knows nothing about trading. Trading code plugs in through
// tools and the BeforeTool hook (the risk engine and approvals later).
//
// Providers:
//   - agent/claudecli runs the Claude Code CLI (`claude -p`) once per model
//     turn and emulates tool calls with a JSON schema.
//   - agent/fake replays scripted responses for tests.
package agent

import (
	"context"
	"encoding/json"
	"time"
)

// Provider is one model backend. Each Complete is one model turn: it gets
// the whole conversation so far and answers with either text, tool calls or
// a structured final answer.
type Provider interface {
	Complete(ctx context.Context, req Request) (Response, error)
}

// Role of a Message in the conversation.
type Role string

// Message roles.
const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
	RoleTool      Role = "tool" // a tool result
)

// Message is one entry of the conversation sent to the provider.
type Message struct {
	Role Role `json:"role"`
	// Content is the text of a user or assistant message, or the result
	// (usually JSON) of a tool call.
	Content string `json:"content,omitempty"`
	// ToolCalls are the calls an assistant message asked for.
	ToolCalls []ToolCall `json:"tool_calls,omitempty"`
	// ToolCallID and ToolName tie a RoleTool message to its call.
	ToolCallID string `json:"tool_call_id,omitempty"`
	ToolName   string `json:"tool_name,omitempty"`
	// IsError marks a tool result that is an error (unknown tool, bad
	// args, refused, handler error).
	IsError bool `json:"is_error,omitempty"`
}

// ToolCall is one call the model asked for.
type ToolCall struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Args json.RawMessage `json:"args"`
}

// ToolSpec describes a tool to the model.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// Request is one model turn.
type Request struct {
	System   string
	Messages []Message
	Tools    []ToolSpec
	// FinalSchema, when set, is the JSON schema the final answer must
	// match; the provider returns it in Response.Structured. Constrain
	// every closed set with an enum: models invent option names otherwise.
	FinalSchema json.RawMessage
}

// Response is the model's answer for one turn. Exactly one of these holds:
// ToolCalls (the loop runs them and calls again), Structured (a final
// answer that matches FinalSchema) or Text (a final text answer).
type Response struct {
	Text       string
	ToolCalls  []ToolCall
	Structured json.RawMessage
	Usage      Usage
	// Raw is the provider's own output (for the claudecli provider, the
	// CLI's JSON), kept for debugging.
	Raw json.RawMessage
}

// Final reports whether the response ends the run.
func (r Response) Final() bool { return len(r.ToolCalls) == 0 }

// Usage of one or more model calls.
type Usage struct {
	Calls        int           `json:"calls"`
	InputTokens  int           `json:"input_tokens,omitempty"`
	OutputTokens int           `json:"output_tokens,omitempty"`
	Duration     time.Duration `json:"duration_ns,omitempty"`
	CostUSD      float64       `json:"cost_usd,omitempty"`
}

// Add returns u plus o.
func (u Usage) Add(o Usage) Usage {
	u.Calls += o.Calls
	u.InputTokens += o.InputTokens
	u.OutputTokens += o.OutputTokens
	u.Duration += o.Duration
	u.CostUSD += o.CostUSD
	return u
}
