package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	"github.com/wargasipil/trade_harness/agent"
	"github.com/wargasipil/trade_harness/agent/claudecli"
	"github.com/wargasipil/trade_harness/tools/clock"
)

// chatSystem is the system prompt of the chat command.
const chatSystem = `You are the trade_harness assistant, running inside a local agent harness.
Answer briefly and plainly. Use the tools you are given when a question needs
data they provide; never guess what a tool would return.`

// newProvider is a seam for tests.
var newProvider = func(cfg claudecli.Config) (agent.Provider, error) { return claudecli.New(cfg) }

func init() {
	register(&cli.Command{
		Name:  "chat",
		Usage: "talk to the agent (Claude Code CLI) with the clock tool; -p for one question",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "prompt", Aliases: []string{"p"}, Usage: "ask one question and exit"},
			&cli.StringFlag{Name: "model", Usage: "model for claude --model (alias or full name); empty = the CLI's default"},
			&cli.StringFlag{Name: "claude", Value: "claude", Usage: "the claude executable"},
			&cli.IntFlag{Name: "max-turns", Value: agent.DefaultMaxTurns, Usage: "model calls per question"},
			&cli.IntFlag{Name: "max-calls", Value: 50, Usage: "model calls per chat session (0 = no cap)"},
			&cli.IntFlag{Name: "max-calls-per-day", Value: claudecli.DefaultMaxCallsPerDay, Usage: "claude calls per day on this data dir (-1 = no cap)"},
			&cli.DurationFlag{Name: "timeout", Value: claudecli.DefaultTimeout, Usage: "timeout per claude call"},
		},
		Action: runChat,
	})
}

func runChat(ctx context.Context, cmd *cli.Command) error {
	data, err := dataDir(cmd)
	if err != nil {
		return err
	}
	prov, err := newProvider(claudecli.Config{
		Command:        cmd.String("claude"),
		Model:          cmd.String("model"),
		DataDir:        data,
		Timeout:        cmd.Duration("timeout"),
		MaxCallsPerDay: int(cmd.Int("max-calls-per-day")),
	})
	if err != nil {
		return err
	}
	tools := agent.NewRegistry()
	tools.MustAdd(clock.Tool(nil))

	id := agent.NewSessionID(time.Now())
	log, err := agent.OpenLog(filepath.Join(data, "sessions"), id)
	if err != nil {
		return err
	}
	defer log.Close()
	sess := agent.NewSession(id, log)
	a := &agent.Agent{
		Provider: prov,
		Tools:    tools,
		System:   chatSystem,
		MaxTurns: int(cmd.Int("max-turns")),
		Budget:   &agent.Budget{Max: int(cmd.Int("max-calls"))},
	}
	fmt.Fprintf(std.err, "session log: %s\n", log.Path())

	ask := func(q string) error {
		res, err := a.Run(ctx, sess, q)
		if err != nil {
			return err
		}
		answer := res.Text
		if answer == "" && len(res.Structured) > 0 {
			answer = string(res.Structured)
		}
		fmt.Fprintln(std.out, answer)
		fmt.Fprintf(std.err, "[%d call(s), %s, $%.4f]\n", res.Usage.Calls, res.Usage.Duration.Round(100*time.Millisecond), res.Usage.CostUSD)
		return nil
	}

	if p := cmd.String("prompt"); p != "" {
		return ask(p)
	}

	fmt.Fprintln(std.err, "chat: type a question, empty line or \"exit\" to quit")
	sc := bufio.NewScanner(std.in)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for {
		fmt.Fprint(std.err, "> ")
		if !sc.Scan() {
			break
		}
		q := strings.TrimSpace(sc.Text())
		if q == "" || q == "exit" || q == "quit" {
			break
		}
		if err := ask(q); err != nil {
			if errors.Is(err, agent.ErrBudget) || errors.Is(err, claudecli.ErrDailyCap) || ctx.Err() != nil {
				return err
			}
			// keep the session going after a failed question
			fmt.Fprintln(std.err, "error:", err)
		}
	}
	fmt.Fprintf(std.err, "session: %d call(s), $%.4f, log %s\n", sess.Usage.Calls, sess.Usage.CostUSD, log.Path())
	return sc.Err()
}
