package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/urfave/cli/v3"
	bt "github.com/wargasipil/san_backtest"
	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/broker/sim"
	"github.com/wargasipil/trade_harness/recorder"
)

func init() {
	register(&cli.Command{
		Name:  "sim",
		Usage: "simulated accounts (the only broker): create, list, show, replay a playbook into one",
		Commands: []*cli.Command{
			{
				Name:      "new",
				Usage:     "create a simulated account",
				ArgsUsage: "<account>",
				Flags: []cli.Flag{
					&cli.FloatFlag{Name: "balance", Value: 1000, Usage: "starting balance"},
					&cli.StringFlag{Name: "currency", Value: "USD", Usage: "account currency"},
					&cli.IntFlag{Name: "leverage", Value: 200, Usage: "leverage (1:N)"},
					&cli.StringFlag{Name: "mode", Value: sim.ModeCandle, Usage: "candle (playbook replays, san_backtest fills) or tick (tick fills with latency and slippage)"},
					&cli.StringFlag{Name: "note", Usage: "what the account is for (e.g. \"A: learning agent\")"},
					&cli.BoolFlag{Name: "force", Usage: "replace an existing account and delete its history"},
				},
				Action: runSimNew,
			},
			{Name: "ls", Usage: "list the simulated accounts", Action: runSimLs},
			{
				Name:      "show",
				Usage:     "show an account: state, runs and the last trades",
				ArgsUsage: "<account>",
				Flags: []cli.Flag{
					&cli.IntFlag{Name: "trades", Value: 10, Usage: "how many of the last trades to list"},
					&cli.BoolFlag{Name: "json", Usage: "print account.json as it is"},
				},
				Action: runSimShow,
			},
			{
				Name:      "replay",
				Usage:     "run a playbook over recorded or CSV candles into a candle-mode account (san_backtest's fills)",
				ArgsUsage: "<account>",
				Flags: []cli.Flag{
					&cli.StringFlag{Name: "playbook", Aliases: []string{"p"}, Required: true, Usage: "playbook name (trade_harness sim playbooks)"},
					&cli.StringFlag{Name: "tf", Usage: "timeframes, step first (e.g. M15 or M15,H1); default the playbook's own"},
					&cli.StringFlag{Name: "from", Required: true, Usage: "start, UTC (2026-01-02, 2026-01-02T15:04 or RFC 3339)"},
					&cli.StringFlag{Name: "to", Usage: "end, UTC, exclusive (default now)"},
					&cli.StringFlag{Name: "instrument", Aliases: []string{"i"}, Value: recorder.DefaultInstrument, Usage: "instrument name"},
					&cli.StringFlag{Name: "csv", Usage: "read candles from this folder (san_backtest CSV: <instrument>_<TF>.csv) instead of the recorder's files"},
					&cli.StringFlag{Name: "instrument-file", Usage: "instrument conditions (san_backtest Instrument as JSON); default <csv>/<instrument>.json, else the built-in XAUUSD ones"},
					&cli.FloatFlag{Name: "risk", Value: 1, Usage: "percent of the balance risked per trade"},
					&cli.IntFlag{Name: "max-open", Usage: "positions open at once (0 = the playbook's own, else 1)"},
					&cli.FloatFlag{Name: "spread", Value: -1, Usage: "fixed spread in price instead of each candle's ask - bid"},
					&cli.FloatFlag{Name: "commission", Value: -1, Usage: "commission per lot per side instead of the instrument's"},
					&cli.StringFlag{Name: "swap", Usage: "LONG,SHORT swap per lot per night in money instead of the instrument's"},
					&cli.FloatFlag{Name: "slippage", Usage: "price added against you on every market fill"},
				},
				Action: runSimReplay,
			},
			{Name: "playbooks", Usage: "list the playbooks replay can run", Action: runSimPlaybooks},
		},
	})
}

func simStore(cmd *cli.Command) (*sim.Store, string, error) {
	data, err := dataDir(cmd)
	if err != nil {
		return nil, "", err
	}
	return sim.NewStore(filepath.Join(data, "sim")), data, nil
}

func oneArg(cmd *cli.Command) (string, error) {
	if cmd.Args().Len() != 1 {
		return "", fmt.Errorf("give one account id")
	}
	id := cmd.Args().First()
	return id, sim.ValidID(id)
}

func runSimNew(_ context.Context, cmd *cli.Command) error {
	id, err := oneArg(cmd)
	if err != nil {
		return err
	}
	st, _, err := simStore(cmd)
	if err != nil {
		return err
	}
	s := sim.State{ID: id, Mode: cmd.String("mode"), Currency: strings.ToUpper(cmd.String("currency")), Leverage: int(cmd.Int("leverage")),
		Balance: cmd.Float("balance"), Note: cmd.String("note")}
	if err := st.Create(s, cmd.Bool("force")); err != nil {
		return err
	}
	fmt.Fprintf(std.out, "created %s account %s: %s %.2f, 1:%d (%s)\n", s.Mode, id, s.Currency, s.Balance, s.Leverage, filepath.Join(st.Dir, id))
	return nil
}

func runSimLs(_ context.Context, cmd *cli.Command) error {
	st, _, err := simStore(cmd)
	if err != nil {
		return err
	}
	all, err := st.List()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Fprintf(std.out, "no simulated accounts under %s: create one with trade_harness sim new <account> --balance 1000\n", st.Dir)
		return nil
	}
	w := tabwriter.NewWriter(std.out, 2, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ACCOUNT\tMODE\tCCY\tSTART\tBALANCE\tEQUITY\tOPEN\tTRADES\tNET\tDATA TO\tNOTE")
	for _, a := range all {
		last := "-"
		if !a.Last.IsZero() {
			last = a.Last.UTC().Format("2006-01-02 15:04")
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%.2f\t%.2f\t%.2f\t%d\t%d\t%+.2f\t%s\t%s\n", a.ID, a.Mode, a.Currency, a.StartBalance, a.Balance, a.Equity, a.Open,
			a.Trades, a.NetProfit, last, a.Note)
	}
	return w.Flush()
}

func runSimShow(_ context.Context, cmd *cli.Command) error {
	id, err := oneArg(cmd)
	if err != nil {
		return err
	}
	st, _, err := simStore(cmd)
	if err != nil {
		return err
	}
	a, err := st.Load(id)
	if err != nil {
		return err
	}
	if cmd.Bool("json") {
		b, _ := json.MarshalIndent(a, "", "  ")
		fmt.Fprintln(std.out, string(b))
		return nil
	}
	fmt.Fprintf(std.out, "account %s (%s mode)  %s\n", a.ID, a.Mode, a.Note)
	fmt.Fprintf(std.out, "  balance %.2f %s (start %.2f, net %+.2f over %d trades), equity %.2f, 1:%d\n", a.Balance, a.Currency, a.StartBalance,
		a.NetProfit, a.Trades, a.Equity, a.Leverage)
	if !a.Last.IsZero() {
		fmt.Fprintf(std.out, "  data up to %s UTC\n", a.Last.UTC().Format("2006-01-02 15:04"))
	}
	if a.StoppedOut {
		fmt.Fprintln(std.out, "  STOPPED OUT")
	}
	fmt.Fprintf(std.out, "  folder %s\n", filepath.Join(st.Dir, id))
	runs, err := sim.Read[sim.Run](st, id, sim.FileRuns)
	if err != nil {
		return err
	}
	if len(runs) > 0 {
		fmt.Fprintln(std.out, "\nruns:")
		w := tabwriter.NewWriter(std.out, 2, 4, 2, ' ', 0)
		fmt.Fprintln(w, "  PLAYBOOK\tINSTRUMENT\tTF\tFROM\tTO\tTRADES\tNET\tBALANCE\tDATA")
		for _, r := range runs {
			fmt.Fprintf(w, "  %s\t%s\t%s\t%s\t%s\t%d\t%+.2f\t%.2f\t%s\n", r.Playbook, r.Instrument, strings.Join(r.Timeframes, ","),
				r.From.Format("2006-01-02 15:04"), r.To.Format("2006-01-02 15:04"), r.Trades, r.NetProfit, r.EndBalance, r.Data)
		}
		w.Flush()
	}
	trades, err := sim.Read[broker.Trade](st, id, sim.FileTrades)
	if err != nil {
		return err
	}
	if n := int(cmd.Int("trades")); n > 0 && len(trades) > 0 {
		if len(trades) > n {
			trades = trades[len(trades)-n:]
		}
		fmt.Fprintf(std.out, "\nlast %d trades:\n", len(trades))
		w := tabwriter.NewWriter(std.out, 2, 4, 2, ' ', 0)
		fmt.Fprintln(w, "  CLOSE (UTC)\tSIDE\tLOTS\tENTRY\tEXIT\tNET\tR\tREASON")
		for _, t := range trades {
			fmt.Fprintf(w, "  %s\t%s\t%.2f\t%.3f\t%.3f\t%+.2f\t%+.2f\t%s\n", t.CloseTime.Format("2006-01-02 15:04"), t.Side, t.Lots, t.Entry, t.Exit, t.Net, t.R, t.Reason)
		}
		w.Flush()
	}
	return nil
}

func runSimPlaybooks(context.Context, *cli.Command) error {
	r := sim.Playbooks()
	for _, n := range r.Names() {
		s, err := r.New(n)
		if err != nil {
			continue
		}
		fmt.Fprintf(std.out, "%-28s %s\n", n, strings.Join(s.Timeframes(), ","))
	}
	fmt.Fprintln(std.out, "\nResearch subjects and samples, not proven strategies.")
	return nil
}

func parseWhen(s string) (time.Time, error) {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04", "2006-01-02"} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC(), nil
		}
	}
	return time.Time{}, fmt.Errorf("time %q: use 2026-01-02, 2026-01-02T15:04 or RFC 3339 (UTC)", s)
}

func runSimReplay(ctx context.Context, cmd *cli.Command) error {
	id, err := oneArg(cmd)
	if err != nil {
		return err
	}
	st, data, err := simStore(cmd)
	if err != nil {
		return err
	}
	acc, err := st.Load(id)
	if err != nil {
		return err
	}
	if acc.Mode != sim.ModeCandle {
		return fmt.Errorf("account %s is in %s mode: replay runs playbooks on candles, into candle-mode accounts (sim new <account> --mode candle)", id, acc.Mode)
	}
	from, err := parseWhen(cmd.String("from"))
	if err != nil {
		return err
	}
	to := time.Now().UTC().Truncate(time.Minute)
	if s := cmd.String("to"); s != "" {
		if to, err = parseWhen(s); err != nil {
			return err
		}
	}
	if !to.After(from) {
		return fmt.Errorf("--to must be after --from")
	}
	if !acc.Last.IsZero() && from.Before(acc.Last) {
		return fmt.Errorf("account %s already has data up to %s UTC: replay from there or later, or start over with sim new %s --force",
			id, acc.Last.Format("2006-01-02T15:04"), id)
	}
	if acc.Balance <= 0 {
		return fmt.Errorf("account %s has no balance left", id)
	}
	reg := sim.Playbooks()
	strat, err := reg.New(cmd.String("playbook"))
	if err != nil {
		return fmt.Errorf("%w (see trade_harness sim playbooks)", err)
	}
	name := cmd.String("instrument")
	insts := map[string]bt.Instrument{}
	if f := cmd.String("instrument-file"); f != "" {
		in, err := sim.LoadInstrument(f)
		if err != nil {
			return err
		}
		in.Name = name
		insts[name] = in
	}
	var src bt.DataSource
	label := "recorded"
	if dir := cmd.String("csv"); dir != "" {
		label = "csv:" + filepath.Base(dir)
		if _, err := os.Stat(filepath.Join(dir, name+".json")); len(insts) == 0 && err != nil {
			in, err := sim.DefaultInstrument(name)
			if err != nil {
				return err
			}
			insts[name] = in
		}
		src = &bt.CSV{Dir: dir, Instruments: insts}
	} else {
		src = &sim.Recorded{Store: recorder.Open(data), Instruments: insts}
	}
	var tfs []string
	if s := cmd.String("tf"); s != "" {
		for _, x := range strings.Split(s, ",") {
			tf, err := bt.ParseTimeframe(x)
			if err != nil {
				return err
			}
			tfs = append(tfs, tf)
		}
	}
	costs := bt.Costs{Slippage: cmd.Float("slippage")}
	if v := cmd.Float("spread"); v >= 0 {
		costs.Spread = &v
	}
	if v := cmd.Float("commission"); v >= 0 {
		costs.Commission = &v
	}
	if s := cmd.String("swap"); s != "" {
		l, sh, ok := strings.Cut(s, ",")
		a, e1 := strconv.ParseFloat(strings.TrimSpace(l), 64)
		b, e2 := strconv.ParseFloat(strings.TrimSpace(sh), 64)
		if !ok || e1 != nil || e2 != nil {
			return fmt.Errorf("--swap %q: want LONG,SHORT", s)
		}
		costs.Swap = &[2]float64{a, b}
	}
	cfg := bt.Config{Strategy: strat, Instrument: name, Data: src, From: from, To: to, Balance: acc.Balance, Currency: acc.Currency, Leverage: acc.Leverage,
		Risk: cmd.Float("risk"), MaxOpen: int(cmd.Int("max-open")), Costs: costs, Cache: "off", Timeframes: tfs}
	res, err := sim.Replay(ctx, sim.ReplayConfig{Config: cfg})
	if err != nil && label == "recorded" {
		return fmt.Errorf("%w (recorded candles are read from %s: run trade_harness record first, or replay a CSV folder with --csv)",
			err, filepath.Join(data, "market", name))
	}
	if err != nil {
		return err
	}
	return saveReplay(st, acc, res, cmd.String("playbook"), label, cfg)
}

// saveReplay appends a replay's trades, fills, equity and run line to the
// account and moves its balance on.
func saveReplay(st *sim.Store, acc sim.State, res *bt.Result, playbook, label string, cfg bt.Config) error {
	trades := sim.TradesOf(res)
	net := 0.0
	for _, t := range trades {
		net += t.Net
	}
	end := acc.Balance + net
	if n := len(res.Equity); n > 0 && math.Abs(res.Equity[n-1].Balance-end) > 1e-6 {
		return fmt.Errorf("replay: the trades add up to %.6f but the engine's balance is %.6f", end, res.Equity[n-1].Balance)
	}
	eq := make([]sim.EquityPoint, 0, len(res.Equity))
	for _, p := range res.Equity {
		eq = append(eq, sim.EquityPoint{Time: p.Time, Balance: p.Balance, Equity: p.Equity})
	}
	run := sim.Run{Playbook: playbook, Instrument: cfg.Instrument, Timeframes: res.Run.Legs[0].Timeframes, From: res.Range.From, To: res.Range.To, Data: label,
		Risk: cfg.Risk, StartBalance: acc.Balance, EndBalance: end, Trades: len(trades), Missed: len(res.Missed), NetProfit: net,
		Notes: res.Range.Notes, RanAt: time.Now().UTC()}
	if err := sim.Append(st, acc.ID, sim.FileTrades, trades...); err != nil {
		return err
	}
	if err := sim.Append(st, acc.ID, sim.FileFills, sim.FillsOf(res)...); err != nil {
		return err
	}
	if err := sim.Append(st, acc.ID, sim.FileEquity, eq...); err != nil {
		return err
	}
	if err := sim.Append(st, acc.ID, sim.FileRuns, run); err != nil {
		return err
	}
	acc.Balance, acc.Equity, acc.Margin, acc.Open = end, end, 0, 0
	acc.Trades += len(trades)
	acc.NetProfit += net
	acc.Last = res.Range.To
	if err := st.Save(acc); err != nil {
		return err
	}
	pf := res.Stats.ProfitFactor
	fmt.Fprintf(std.out, "%s on %s %s, %s .. %s UTC (%s)\n", playbook, cfg.Instrument, strings.Join(run.Timeframes, ","),
		run.From.Format("2006-01-02 15:04"), run.To.Format("2006-01-02 15:04"), label)
	fmt.Fprintf(std.out, "  %d trades, %d missed, net %+.2f, profit factor %.2f, win rate %.0f%%, max drawdown %.1f%%\n", len(trades), len(res.Missed), net, pf,
		res.Stats.WinRate, res.Stats.MaxDrawdownPct)
	for _, n := range res.Range.Notes {
		fmt.Fprintf(std.out, "  note: %s\n", n)
	}
	fmt.Fprintf(std.out, "account %s: balance %.2f -> %.2f\n", acc.ID, run.StartBalance, end)
	return nil
}
