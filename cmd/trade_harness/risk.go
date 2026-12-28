package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
	"github.com/wargasipil/trade_harness/risk"
)

// resetWord is what `risk reset` must be given, typed, to clear the kill
// switch.
const resetWord = "RESET"

func init() {
	register(&cli.Command{
		Name:  "risk",
		Usage: "the risk engine: show limits and state, trip or reset the kill switch, dry-run a proposal",
		Commands: []*cli.Command{
			{
				Name:  "show",
				Usage: "print the limits (config.json), the kill switch, today's state and the last decisions",
				Flags: []cli.Flag{
					&cli.IntFlag{Name: "decisions", Aliases: []string{"n"}, Value: 10, Usage: "how many of the last decisions to print"},
					&cli.BoolFlag{Name: "json", Usage: "print config, kill, state and decisions as JSON"},
				},
				Action: runRiskShow,
			},
			{
				Name:  "kill",
				Usage: "trip the kill switch: every entry is refused until `risk reset`",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "reason", Required: true, Usage: "why (kept in kill.json and kill_log.jsonl)"},
				},
				Action: runRiskKill,
			},
			{
				Name:  "reset",
				Usage: "clear a tripped kill switch (a human only: asks you to type " + resetWord + ")",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "note", Required: true, Usage: "why it is safe to trade again (logged)"},
				},
				Action: runRiskReset,
			},
			{
				Name:  "check",
				Usage: "dry-run a proposal against the limits; nothing is sent",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "file", Aliases: []string{"f"}, Required: true, Usage: "proposal JSON (see docs/risk.md)"},
					&cli.StringFlag{Name: "account", Usage: "judge against this tick-mode simulated account instead of the file's snapshot"},
					&cli.StringFlag{Name: "permissions", Usage: "permission dir with menu.json and <track>.json (default <data>/permission)"},
					&cli.BoolFlag{Name: "json", Usage: "print the decision as JSON"},
				},
				Action: runRiskCheck,
			},
		},
	})
}

func riskDir(cmd *cli.Command) (string, string, error) {
	data, err := dataDir(cmd)
	if err != nil {
		return "", "", err
	}
	dir := risk.Dir(data)
	return dir, data, os.MkdirAll(dir, 0o755)
}

func runRiskShow(_ context.Context, cmd *cli.Command) error {
	dir, _, err := riskDir(cmd)
	if err != nil {
		return err
	}
	cfg, cerr := risk.LoadConfig(dir)
	k, kerr := risk.ReadKill(dir)
	st, serr := risk.ReadState(dir)
	ds, derr := risk.ReadDecisions(dir)
	if n := int(cmd.Int("decisions")); len(ds) > n {
		ds = ds[len(ds)-max(n, 0):]
	}
	if cmd.Bool("json") {
		out := map[string]any{"dir": dir, "config": cfg, "kill": k, "state": st, "decisions": ds}
		errs := map[string]string{}
		for name, e := range map[string]error{"config": cerr, "kill": kerr, "state": serr, "decisions": derr} {
			if e != nil {
				errs[name] = e.Error()
			}
		}
		if len(errs) > 0 {
			out["errors"] = errs
		}
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Fprintln(std.out, string(b))
		return nil
	}
	w := std.out
	fmt.Fprintf(w, "risk dir %s\n", dir)
	src := "defaults (no config.json)"
	if _, err := os.Stat(filepath.Join(dir, risk.FileConfig)); err == nil {
		src = risk.FileConfig
	}
	if cerr != nil {
		fmt.Fprintf(w, "\nCONFIG IS INVALID (the engine will not start):\n  %v\n", cerr)
	} else {
		fmt.Fprintf(w, "\nlimits (%s)\n", src)
		fmt.Fprintf(w, "  risk %.2f%% of equity a trade, max lot %v, max open %d, max daily loss %.2f %s\n",
			cfg.RiskPercent, cfg.MaxLot, cfg.MaxOpenTotal, cfg.MaxDailyLoss, cfg.Currency)
		fmt.Fprintf(w, "  day starts %s (UTC%s), quotes older than %s refused\n", cfg.DayStart, cfg.UTCOffset, cfg.MaxQuoteAge)
		events, nerr := risk.LoadNews(newsPath(cfg))
		switch {
		case nerr != nil:
			fmt.Fprintf(w, "  news: %s is BROKEN, every entry is refused: %v\n", cfg.News.File, nerr)
		default:
			fmt.Fprintf(w, "  news: %s, %d event(s), default window %d min before / %d after\n", cfg.News.File, len(events), cfg.News.BeforeMin, cfg.News.AfterMin)
		}
		names := make([]string, 0, len(cfg.Tracks))
		for n := range cfg.Tracks {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			tr := cfg.Tracks[n]
			fmt.Fprintf(w, "  track %s: max open %d", n, tr.MaxOpen)
			if tr.MaxSpread > 0 {
				fmt.Fprintf(w, ", max spread %v", tr.MaxSpread)
			}
			if tr.Session != nil {
				fmt.Fprintf(w, ", session %s-%s", tr.Session.Start, tr.Session.End)
			}
			if tr.SessionStopLosses > 0 {
				fmt.Fprintf(w, ", stop after %d losses in a row", tr.SessionStopLosses)
			}
			if tr.MaxTradesPerSession > 0 {
				fmt.Fprintf(w, ", max %d entries a session", tr.MaxTradesPerSession)
			}
			fmt.Fprintln(w)
		}
	}
	fmt.Fprintln(w)
	switch {
	case kerr != nil:
		fmt.Fprintf(w, "kill switch: UNREADABLE (entries refused): %v\n", kerr)
	case k.Tripped:
		fmt.Fprintf(w, "kill switch: TRIPPED %s by %s: %s\n  clear it with: trade_harness risk reset --note \"...\"\n",
			k.At.Format(time.RFC3339), k.By, k.Reason)
	default:
		fmt.Fprintln(w, "kill switch: off")
		if !k.ResetAt.IsZero() {
			fmt.Fprintf(w, "  last reset %s by %s: %s\n", k.ResetAt.Format(time.RFC3339), k.ResetBy, k.ResetNote)
		}
	}
	if serr != nil {
		fmt.Fprintf(w, "state: UNREADABLE: %v\n", serr)
	} else if st.Day != "" {
		fmt.Fprintf(w, "state (updated %s)\n", st.Updated.Format(time.RFC3339))
		fmt.Fprintf(w, "  day %s: start equity %.2f, equity %.2f, loss %.2f of %.2f, %d entries\n",
			st.Day, st.DayStartEquity, st.Equity, st.DayLoss, st.MaxDailyLoss, st.EntriesToday)
		for n, s := range st.Sessions {
			stop := ""
			if s.Stopped {
				stop = ", STOPPED"
			}
			fmt.Fprintf(w, "  session %s %s: %d entries, %d losses in a row%s\n", n, s.Key, s.Trades, s.ConsecutiveLosses, stop)
		}
	} else {
		fmt.Fprintln(w, "state: no checks yet")
	}
	if derr != nil {
		fmt.Fprintf(w, "decisions: UNREADABLE: %v\n", derr)
	} else if len(ds) > 0 {
		fmt.Fprintln(w, "\nlast decisions")
		for _, d := range ds {
			fmt.Fprintf(w, "  %s  %-7s %s\n", d.Time.UTC().Format("2006-01-02 15:04:05"), d.Kind, decisionLine(d))
		}
	}
	return nil
}

// newsPath is the config's news file, as the engine resolves it.
func newsPath(cfg risk.Config) string {
	if filepath.IsAbs(cfg.News.File) {
		return cfg.News.File
	}
	return filepath.Join(cfg.Dir, cfg.News.File)
}

func decisionLine(d risk.Decision) string {
	var what string
	if p := d.Proposal; p != nil {
		what = fmt.Sprintf("%s/%s %s %s sl %v", p.Track, p.Playbook, p.Side, p.Instrument, p.SL)
	} else if d.Position != 0 {
		what = fmt.Sprintf("position %d", d.Position)
	}
	if d.Allowed {
		s := "ALLOWED " + what
		if d.Lots > 0 {
			s += fmt.Sprintf(" -> %v lots", d.Lots)
		}
		if d.BrokerError != "" {
			s += " (broker: " + d.BrokerError + ")"
		}
		return s
	}
	return fmt.Sprintf("REFUSED (%s) %s: %s", d.Rule, what, d.Reason)
}

func runRiskKill(_ context.Context, cmd *cli.Command) error {
	dir, _, err := riskDir(cmd)
	if err != nil {
		return err
	}
	if err := risk.Trip(dir, cmd.String("reason"), "cli", time.Now()); err != nil {
		return err
	}
	k, _ := risk.ReadKill(dir)
	fmt.Fprintf(std.out, "kill switch TRIPPED (%s by %s: %s); every entry is refused until `trade_harness risk reset`\n",
		k.At.Format(time.RFC3339), k.By, k.Reason)
	return nil
}

// runRiskReset is the only code that clears the kill switch. It asks for
// the reset word on stdin, so it cannot be done by a flag in a script.
func runRiskReset(_ context.Context, cmd *cli.Command) error {
	dir, _, err := riskDir(cmd)
	if err != nil {
		return err
	}
	k, err := risk.ReadKill(dir)
	if err != nil {
		return fmt.Errorf("%w; fix or delete kill.json by hand", err)
	}
	if !k.Tripped {
		fmt.Fprintln(std.out, "the kill switch is not tripped; nothing to reset")
		return nil
	}
	note := strings.TrimSpace(cmd.String("note"))
	if note == "" {
		return errors.New("--note must say why it is safe to trade again")
	}
	fmt.Fprintf(std.out, "kill switch tripped %s by %s: %s\n", k.At.Format(time.RFC3339), k.By, k.Reason)
	if st, err := risk.ReadState(dir); err == nil && st.Day != "" && st.DayLoss >= st.MaxDailyLoss && st.MaxDailyLoss > 0 {
		fmt.Fprintf(std.out, "note: day %s's loss %.2f is still at the limit %.2f; the next check trips it again\n", st.Day, st.DayLoss, st.MaxDailyLoss)
	}
	fmt.Fprintf(std.out, "Type %s to clear it: ", resetWord)
	line, _ := bufio.NewReader(std.in).ReadString('\n')
	if strings.TrimSpace(line) != resetWord {
		return errors.New("not confirmed; the kill switch stays tripped")
	}
	now := time.Now().UTC()
	k.Tripped, k.ResetAt, k.ResetBy, k.ResetNote = false, now, "cli", note
	if err := risk.WriteJSONAtomic(filepath.Join(dir, risk.FileKill), k); err != nil {
		return err
	}
	if err := risk.AppendJSONL(filepath.Join(dir, risk.FileKillLog), risk.KillEvent{Event: "reset", Time: now, By: "cli", Reason: note}); err != nil {
		return err
	}
	fmt.Fprintln(std.out, "kill switch cleared (logged in kill_log.jsonl)")
	return nil
}

func runRiskCheck(ctx context.Context, cmd *cli.Command) error {
	dir, data, err := riskDir(cmd)
	if err != nil {
		return err
	}
	cfg, err := risk.LoadConfig(dir)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(cmd.String("file"))
	if err != nil {
		return err
	}
	var cf risk.CheckFile
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cf); err != nil {
		return fmt.Errorf("%s: %w", cmd.String("file"), err)
	}
	var br broker.Broker = &cf.Snapshot
	now := cf.Now
	if id := cmd.String("account"); id != "" {
		acc, last, err := loadTickAccount(filepath.Join(data, "sim"), id)
		if err != nil {
			return err
		}
		br = acc
		if now.IsZero() {
			now = last
		}
	} else if now.IsZero() {
		for _, q := range cf.Quotes {
			if q.Time.After(now) {
				now = q.Time
			}
		}
	}
	if now.IsZero() {
		now = time.Now()
	}
	pdir := cmd.String("permissions")
	if pdir == "" {
		pdir = risk.PermissionDir(data)
	}
	g, err := risk.Guard(br, cfg, risk.Files{Dir: pdir}, func() time.Time { return now })
	if err != nil {
		return err
	}
	d, cerr := g.Check(ctx, cf.Proposal)
	if cmd.Bool("json") {
		out, _ := json.MarshalIndent(d, "", "  ")
		fmt.Fprintln(std.out, string(out))
	} else {
		fmt.Fprintf(std.out, "%s (dry run at %s)\n", decisionLine(d), now.UTC().Format(time.RFC3339))
	}
	if cerr != nil {
		return errors.New("refused")
	}
	return nil
}

// loadTickAccount opens a tick-mode simulated account read-only (it is
// never saved): its positions, pending orders, quotes and trades.
func loadTickAccount(simDir, id string) (*sim.TickSim, time.Time, error) {
	store := sim.NewStore(simDir)
	st, err := store.Load(id)
	if err != nil {
		return nil, time.Time{}, err
	}
	if st.Mode != sim.ModeTick {
		return nil, time.Time{}, fmt.Errorf("account %s is in %s mode: --account needs a tick-mode account", id, st.Mode)
	}
	if st.Tick == nil {
		return nil, time.Time{}, fmt.Errorf("account %s has seen no quotes yet", id)
	}
	names := map[string]bool{}
	for n := range st.Tick.Quotes {
		names[n] = true
	}
	for _, p := range st.Tick.Positions {
		names[p.Instrument] = true
	}
	var cfg sim.TickConfig
	cfg.Account, cfg.Currency, cfg.Leverage, cfg.State = st.ID, st.Currency, st.Leverage, st.Tick
	for n := range names {
		in, err := sim.DefaultInstrument(n)
		if err != nil {
			return nil, time.Time{}, err
		}
		cfg.Instruments = append(cfg.Instruments, in)
	}
	if len(cfg.Instruments) == 0 {
		return nil, time.Time{}, fmt.Errorf("account %s has seen no quotes yet", id)
	}
	cfg.History.Trades, err = sim.Read[broker.Trade](store, id, sim.FileTrades)
	if err != nil {
		return nil, time.Time{}, err
	}
	acc, err := sim.NewTick(cfg)
	return acc, st.Last, err
}
