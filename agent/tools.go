package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
)

// Handler runs a tool. args has already been checked against the tool's
// InputSchema. The returned value is marshalled to JSON and shown to the
// model; a returned error is shown to the model as an error result.
type Handler func(ctx context.Context, args json.RawMessage) (any, error)

// Tool is one tool the model may call.
type Tool struct {
	Name        string
	Description string
	// InputSchema is a JSON schema for the args (an object). Use enums
	// for every closed set.
	InputSchema json.RawMessage
	Handler     Handler
	// ReadOnly marks tools that change nothing (a clock, a quote). Hooks
	// and the UI can treat the others with more care.
	ReadOnly bool
}

var toolName = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)

// Registry holds tools in the order they were added. The order is kept so
// prompts render the same way every time.
type Registry struct {
	tools []*Tool
	by    map[string]*Tool
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{by: map[string]*Tool{}} }

// Add registers a tool. It refuses duplicate or malformed names, a nil
// handler and an input schema that is not a JSON object schema.
func (r *Registry) Add(t Tool) error {
	if !toolName.MatchString(t.Name) {
		return fmt.Errorf("agent: bad tool name %q (letters, digits, _; starts with a letter)", t.Name)
	}
	if _, dup := r.by[t.Name]; dup {
		return fmt.Errorf("agent: tool %q added twice", t.Name)
	}
	if t.Handler == nil {
		return fmt.Errorf("agent: tool %q has no handler", t.Name)
	}
	if len(t.InputSchema) == 0 {
		t.InputSchema = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
	}
	var s Schema
	if err := json.Unmarshal(t.InputSchema, &s); err != nil {
		return fmt.Errorf("agent: tool %q input schema: %w", t.Name, err)
	}
	if s.Type != "object" {
		return fmt.Errorf("agent: tool %q input schema must have type object", t.Name)
	}
	tt := t
	r.tools = append(r.tools, &tt)
	r.by[t.Name] = &tt
	return nil
}

// MustAdd is Add that panics, for tools defined in code.
func (r *Registry) MustAdd(t Tool) {
	if err := r.Add(t); err != nil {
		panic(err)
	}
}

// Get returns the tool with that name.
func (r *Registry) Get(name string) (*Tool, bool) {
	if r == nil {
		return nil, false
	}
	t, ok := r.by[name]
	return t, ok
}

// Specs lists the tools for a Request, in registration order.
func (r *Registry) Specs() []ToolSpec {
	if r == nil {
		return nil
	}
	out := make([]ToolSpec, 0, len(r.tools))
	for _, t := range r.tools {
		out = append(out, ToolSpec{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema})
	}
	return out
}
