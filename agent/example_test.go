package agent_test

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/wargasipil/trade_harness/agent"
	"github.com/wargasipil/trade_harness/agent/fake"
)

// A run with one tool call, using the scripted fake provider. Swap the
// provider for claudecli.New(...) to use the Claude Code CLI.
func ExampleAgent_Run() {
	tools := agent.NewRegistry()
	tools.MustAdd(agent.Tool{
		Name:        "spread",
		Description: "Current spread of a symbol in points.",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"symbol":{"type":"string","enum":["XAUUSD"]}},"required":["symbol"],"additionalProperties":false}`),
		ReadOnly:    true,
		Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
			return map[string]int{"points": 16}, nil
		},
	})
	provider := fake.New(
		fake.Call("spread", `{"symbol":"XAUUSD"}`),
		fake.Step{Text: "The XAUUSD spread is 16 points."},
	)
	a := &agent.Agent{Provider: provider, Tools: tools, System: "You watch market conditions."}
	res, err := a.Run(context.Background(), agent.NewSession("demo", nil), "How wide is the gold spread?")
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(res.Text, res.Turns)
	// Output: The XAUUSD spread is 16 points. 2
}
