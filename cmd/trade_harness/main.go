// Command trade_harness is the CLI of the trade_harness agent harness.
// Each subcommand lives in its own file and registers itself with
// register, so features can be added without editing each other's files.
//
// It never places orders: the only broker is the simulator.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"

	"github.com/urfave/cli/v3"
)

var version = "dev"

// commands is filled by each command file's init.
var commands []*cli.Command

// register adds a subcommand. Call it from an init func.
func register(c *cli.Command) { commands = append(commands, c) }

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := app(os.Stdin, os.Stdout, os.Stderr).Run(ctx, os.Args); err != nil {
		fmt.Fprintln(os.Stderr, "trade_harness:", err)
		os.Exit(1)
	}
}

// io of the running command (tests swap them).
type stdio struct {
	in       io.Reader
	out, err io.Writer
}

var std stdio

func app(in io.Reader, out, errw io.Writer) *cli.Command {
	std = stdio{in: in, out: out, err: errw}
	cmds := append([]*cli.Command(nil), commands...)
	sort.Slice(cmds, func(i, j int) bool { return cmds[i].Name < cmds[j].Name })
	return &cli.Command{
		Name:      "trade_harness",
		Usage:     "AI agent harness for trading (operator, not predictor); never places real orders",
		Version:   version,
		Writer:    out,
		ErrWriter: errw,
		Reader:    in,
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "data", Usage: "data dir (default " + defaultDataHint() + ")", Sources: cli.EnvVars("TRADE_HARNESS_DATA")},
		},
		Commands: cmds,
	}
}

// dataDir is --data, else %LOCALAPPDATA%/trade_harness on Windows and
// ~/.local/share/trade_harness elsewhere. It is created if missing.
func dataDir(cmd *cli.Command) (string, error) {
	d := cmd.String("data")
	if d == "" {
		d = defaultData()
	}
	if d == "" {
		return "", fmt.Errorf("no data dir: set --data")
	}
	abs, err := filepath.Abs(d)
	if err != nil {
		return "", err
	}
	return abs, os.MkdirAll(abs, 0o755)
}

func defaultData() string {
	if runtime.GOOS == "windows" {
		if la := os.Getenv("LOCALAPPDATA"); la != "" {
			return filepath.Join(la, "trade_harness")
		}
	}
	if xdg := os.Getenv("XDG_DATA_HOME"); xdg != "" {
		return filepath.Join(xdg, "trade_harness")
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".local", "share", "trade_harness")
	}
	return ""
}

func defaultDataHint() string {
	if runtime.GOOS == "windows" {
		return `%LOCALAPPDATA%\trade_harness`
	}
	return "~/.local/share/trade_harness"
}
