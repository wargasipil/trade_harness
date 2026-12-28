package claudecli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/wargasipil/trade_harness/agent"
)

// mode is how one call's answer is shaped.
type mode int

const (
	modeText       mode = iota // no tools, no final schema: plain text
	modeStructured             // no tools, a final schema: --json-schema is the final schema
	modeSteps                  // tools: the step schema (tool call or final answer)
)

// stepSchema picks the mode and builds the --json-schema value.
//
// With tools the schema is
//
//	{"type":"object","required":["step"],"properties":{"step":{"anyOf":[
//	  {"action":"tool","tool":"<name>","args":<that tool's input schema>}, ...one per tool,
//	  {"action":"final","final":<final schema, or a string>}]}}}
//
// where action and tool are one-value enums, so the model can only name a
// registered tool and its args are checked against that tool's schema by
// the CLI. The root is an object because the CLI hands the schema to the
// model as a tool input schema.
func stepSchema(req agent.Request) (mode, json.RawMessage, error) {
	final := req.FinalSchema
	if len(req.Tools) == 0 {
		if len(final) == 0 {
			return modeText, nil, nil
		}
		if !isObjectSchema(final) {
			return 0, nil, fmt.Errorf("claudecli: FinalSchema must be an object schema")
		}
		return modeStructured, json.RawMessage(compact(final)), nil
	}
	var variants []json.RawMessage
	for _, t := range req.Tools {
		in := t.InputSchema
		if len(in) == 0 {
			in = json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)
		}
		v := fmt.Sprintf(`{"type":"object","properties":{"action":{"type":"string","enum":["tool"]},"tool":{"type":"string","enum":[%s]},"args":%s},"required":["action","tool","args"],"additionalProperties":false}`,
			mustJSON(t.Name), compact(in))
		variants = append(variants, json.RawMessage(v))
	}
	if len(final) == 0 {
		final = json.RawMessage(`{"type":"string"}`)
	}
	variants = append(variants, json.RawMessage(fmt.Sprintf(
		`{"type":"object","properties":{"action":{"type":"string","enum":["final"]},"final":%s},"required":["action","final"],"additionalProperties":false}`,
		compact(final))))
	s := `{"type":"object","properties":{"step":{"anyOf":[` + joinRaw(variants) + `]}},"required":["step"],"additionalProperties":false}`
	if !json.Valid([]byte(s)) {
		return 0, nil, fmt.Errorf("claudecli: a tool or final schema is not valid JSON")
	}
	return modeSteps, json.RawMessage(s), nil
}

// renderSystem is the caller's system prompt plus, with tools, how to
// call them.
func renderSystem(req agent.Request, m mode) string {
	var b strings.Builder
	b.WriteString(strings.TrimSpace(req.System))
	if m != modeSteps {
		return b.String()
	}
	if b.Len() > 0 {
		b.WriteString("\n\n")
	}
	b.WriteString("# Tools\n")
	b.WriteString("You answer one step at a time through the structured output.\n")
	b.WriteString(`- To call a tool: step = {"action":"tool","tool":<name>,"args":<object matching its input schema>}. Call one tool per step; its result comes back in the next message.` + "\n")
	b.WriteString(`- When you have what you need: step = {"action":"final","final":<your answer>}.` + "\n")
	b.WriteString("- Never invent tool results; call the tool.\n\n")
	b.WriteString("Available tools:\n")
	for _, t := range req.Tools {
		in := t.InputSchema
		if len(in) == 0 {
			in = json.RawMessage(`{}`)
		}
		fmt.Fprintf(&b, "- %s: %s Input schema: %s\n", t.Name, strings.TrimSpace(t.Description), compact(in))
	}
	return strings.TrimRight(b.String(), "\n")
}

// renderPrompt renders the conversation for stdin. It is compact and
// deterministic: the same messages give the same bytes.
//
//	=== user
//	What time is it?
//	=== tool_call c1_1 clock
//	{}
//	=== tool_result c1_1 clock
//	{"utc":"..."}
//	=== next
//	Give the next step: call one tool, or the final answer.
func renderPrompt(req agent.Request, m mode) string {
	if m == modeText && len(req.Messages) == 1 && req.Messages[0].Role == agent.RoleUser {
		return req.Messages[0].Content
	}
	var b strings.Builder
	b.WriteString("Conversation so far, oldest first:\n")
	for _, msg := range req.Messages {
		switch msg.Role {
		case agent.RoleUser:
			b.WriteString("=== user\n")
			b.WriteString(msg.Content)
			b.WriteString("\n")
		case agent.RoleAssistant:
			if strings.TrimSpace(msg.Content) != "" {
				b.WriteString("=== assistant\n")
				b.WriteString(msg.Content)
				b.WriteString("\n")
			}
			for _, c := range msg.ToolCalls {
				fmt.Fprintf(&b, "=== tool_call %s %s\n%s\n", c.ID, c.Name, compact(c.Args))
			}
		case agent.RoleTool:
			kind := "tool_result"
			if msg.IsError {
				kind = "tool_error"
			}
			fmt.Fprintf(&b, "=== %s %s %s\n%s\n", kind, msg.ToolCallID, msg.ToolName, msg.Content)
		}
	}
	b.WriteString("=== next\n")
	switch m {
	case modeSteps:
		b.WriteString("Give the next step: call one tool, or the final answer.")
	default:
		b.WriteString("Answer the last user message.")
	}
	return b.String()
}

// parseStep fills resp from the CLI result.
func parseStep(m mode, req agent.Request, r cliResult, resp *agent.Response) error {
	switch m {
	case modeText:
		resp.Text = r.Result
		return nil
	case modeStructured:
		if len(r.StructuredOutput) == 0 || string(r.StructuredOutput) == "null" {
			return fmt.Errorf("%w: no structured_output in the answer", ErrCLI)
		}
		resp.Structured = r.StructuredOutput
		return nil
	}
	var out struct {
		Step struct {
			Action string          `json:"action"`
			Tool   string          `json:"tool"`
			Args   json.RawMessage `json:"args"`
			Final  json.RawMessage `json:"final"`
		} `json:"step"`
	}
	if len(r.StructuredOutput) == 0 || json.Unmarshal(r.StructuredOutput, &out) != nil {
		return fmt.Errorf("%w: structured_output is not a step: %s", ErrCLI, snippet(string(r.StructuredOutput)))
	}
	switch out.Step.Action {
	case "tool":
		resp.ToolCalls = []agent.ToolCall{{Name: out.Step.Tool, Args: out.Step.Args}}
	case "final":
		if len(req.FinalSchema) > 0 {
			resp.Structured = out.Step.Final
		} else {
			var s string
			if err := json.Unmarshal(out.Step.Final, &s); err != nil {
				s = string(out.Step.Final)
			}
			resp.Text = s
		}
	default:
		return fmt.Errorf("%w: unknown step action %q", ErrCLI, out.Step.Action)
	}
	return nil
}

func isObjectSchema(s json.RawMessage) bool {
	var v struct {
		Type string `json:"type"`
	}
	return json.Unmarshal(s, &v) == nil && v.Type == "object"
}

func compact(b json.RawMessage) string {
	var buf bytes.Buffer
	if err := json.Compact(&buf, b); err != nil {
		return string(b)
	}
	return buf.String()
}

func mustJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func joinRaw(rs []json.RawMessage) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		parts[i] = string(r)
	}
	return strings.Join(parts, ",")
}
