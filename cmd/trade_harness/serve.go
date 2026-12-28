package main

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"

	"github.com/urfave/cli/v3"
	"github.com/wargasipil/trade_harness/agent/claudecli"
	"github.com/wargasipil/trade_harness/server"
	"github.com/wargasipil/trade_harness/web"
)

// defaultServeAddr is the UI server's address (127.0.0.1 only by default).
const defaultServeAddr = "127.0.0.1:7496"

func init() {
	register(&cli.Command{
		Name:  "serve",
		Usage: "serve the web UI and its API (read-only except tripping the kill switch) on 127.0.0.1",
		Flags: []cli.Flag{
			&cli.StringFlag{Name: "addr", Value: defaultServeAddr, Usage: "listen address; a loopback host unless --allow-remote"},
			&cli.IntFlag{Name: "port-tries", Value: 10, Usage: "when the port is taken, try this many ports after it (0 = fail instead)"},
			&cli.BoolFlag{Name: "allow-remote", Usage: "allow a non-loopback address: anyone who can reach it sees the accounts and can trip the kill switch (no login)"},
			&cli.StringFlag{Name: "web", Usage: "serve the web app from this folder instead of the embedded one (web development)"},
			&cli.IntFlag{Name: "max-calls-per-day", Value: claudecli.DefaultMaxCallsPerDay, Usage: "the Claude call cap shown next to today's count (use chat's value)"},
		},
		Action: runServe,
	})
}

func runServe(ctx context.Context, cmd *cli.Command) error {
	data, err := dataDir(cmd)
	if err != nil {
		return err
	}
	cfg := server.Config{Data: data, Version: version, MaxCallsPerDay: int(cmd.Int("max-calls-per-day")), Web: web.FS(),
		WebKind: web.Kind()}
	if d := cmd.String("web"); d != "" {
		abs, err := filepath.Abs(d)
		if err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(abs, "index.html")); err != nil {
			return fmt.Errorf("--web %s: no index.html there", abs)
		}
		cfg.Web, cfg.WebKind = os.DirFS(abs), "dir"
	}
	allowRemote := cmd.Bool("allow-remote")
	ln, remote, err := server.Listen(cmd.String("addr"), allowRemote, int(cmd.Int("port-tries")))
	if err != nil {
		return err
	}
	cfg.Remote, cfg.AnyHost = remote, allowRemote
	srv, err := server.New(cfg)
	if err != nil {
		ln.Close()
		return err
	}
	got := ln.Addr().String()
	if _, wantPort, _ := net.SplitHostPort(cmd.String("addr")); wantPort != "0" {
		if _, gotPort, _ := net.SplitHostPort(got); gotPort != wantPort {
			fmt.Fprintf(std.err, "port %s is taken; using %s instead\n", wantPort, gotPort)
		}
	}
	if remote {
		fmt.Fprintf(std.err, "WARNING: listening on %s, reachable from other machines, with no login\n", got)
	}
	fmt.Fprintf(std.out, "trade_harness UI: http://%s/  (data %s, web %s)\n", got, data, cfg.WebKind)
	fmt.Fprintln(std.out, "Ctrl+C stops it.")
	return srv.Serve(ctx, ln)
}
