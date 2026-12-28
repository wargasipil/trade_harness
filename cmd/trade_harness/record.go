package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/urfave/cli/v3"
	exness "github.com/wargasipil/san_exness"
	"github.com/wargasipil/trade_harness/recorder"
)

// newSource is a seam for tests: the Exness source from the flags.
var newSource = func(cmd *cli.Command) (recorder.Source, error) {
	c, err := exnessClient(cmd)
	if err != nil {
		return nil, err
	}
	return recorder.FromClient(c), nil
}

func init() {
	instrument := &cli.StringSliceFlag{Name: "instrument", Aliases: []string{"i"}, Value: []string{recorder.DefaultInstrument},
		Usage: "Exness instrument name; repeat for more"}
	register(&cli.Command{
		Name:  "record",
		Usage: "record the live market (ticks with arrival time, M1/M15/H1 candles, gaps) until Ctrl+C; read-only",
		Flags: []cli.Flag{
			instrument,
			&cli.DurationFlag{Name: "quiet", Value: recorder.DefaultQuiet, Usage: "open-market silence that counts as a no_ticks gap"},
			&cli.DurationFlag{Name: "stale", Value: recorder.DefaultStale, Usage: "no message for this long while open: dial the stream again"},
			&cli.DurationFlag{Name: "backfill", Value: recorder.DefaultBackfill, Usage: "how far back candles are fetched when none are stored"},
			&cli.StringFlag{Name: "api-key", Usage: "Exness API key id", Sources: cli.EnvVars("EXN_API_KEY")},
			&cli.StringFlag{Name: "private-key-file", Usage: "file with the private key; or set EXN_PRIVATE_KEY", Sources: cli.EnvVars("EXN_PRIVATE_KEY_FILE")},
			&cli.StringFlag{Name: "account", Usage: "trading account id", Sources: cli.EnvVars("EXN_ACCOUNT_ID")},
			&cli.StringFlag{Name: "gateway", Usage: "Gateway host (https://...)", Sources: cli.EnvVars("EXN_DISCOVERY_BASE_URL")},
			&cli.StringFlag{Name: "access-point", Usage: "the account's Access Point, to skip discovery", Sources: cli.EnvVars("EXN_API_BASE_URL")},
		},
		Action: runRecord,
		Commands: []*cli.Command{{
			Name:   "status",
			Usage:  "print the recorder's status.json of each instrument",
			Flags:  []cli.Flag{&cli.StringSliceFlag{Name: "instrument", Aliases: []string{"i"}, Usage: "instrument (default: every recorded one)"}},
			Action: runRecordStatus,
		}},
	})
}

// exnessClient builds a read-only use of the Exness client from flags and
// the environment. The private key comes only from EXN_PRIVATE_KEY or a
// file, never a flag value (it would show in the process list).
func exnessClient(cmd *cli.Command) (*exness.Client, error) {
	key := os.Getenv("EXN_PRIVATE_KEY")
	if path := cmd.String("private-key-file"); path != "" {
		b, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("private key file: %w", err)
		}
		key = strings.TrimSpace(string(b))
	}
	if cmd.String("api-key") == "" || key == "" || cmd.String("account") == "" {
		return nil, errors.New("Exness credentials missing: set EXN_API_KEY, EXN_PRIVATE_KEY (or EXN_PRIVATE_KEY_FILE), EXN_ACCOUNT_ID and EXN_DISCOVERY_BASE_URL (or EXN_API_BASE_URL)")
	}
	return exness.New(exness.Config{APIKey: cmd.String("api-key"), PrivateKey: key, AccountID: cmd.String("account"),
		Gateway: cmd.String("gateway"), AccessPoint: cmd.String("access-point"), UserAgent: "trade_harness/" + version})
}

func runRecord(ctx context.Context, cmd *cli.Command) error {
	data, err := dataDir(cmd)
	if err != nil {
		return err
	}
	src, err := newSource(cmd)
	if err != nil {
		return err
	}
	logger := log.New(std.err, "", log.LstdFlags)
	r, err := recorder.New(recorder.Config{Source: src, Dir: data, Instruments: cmd.StringSlice("instrument"),
		Quiet: cmd.Duration("quiet"), Stale: cmd.Duration("stale"), Backfill: cmd.Duration("backfill"), Logf: logger.Printf})
	if err != nil {
		return err
	}
	logger.Printf("recording %v into %s (Ctrl+C to stop)", cmd.StringSlice("instrument"), filepath.Join(data, "market"))
	if err := r.Run(ctx); err != nil {
		return err
	}
	logger.Printf("stopped; files flushed")
	return nil
}

func runRecordStatus(ctx context.Context, cmd *cli.Command) error {
	data, err := dataDir(cmd)
	if err != nil {
		return err
	}
	names := cmd.StringSlice("instrument")
	if len(names) == 0 {
		ents, err := os.ReadDir(filepath.Join(data, "market"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		for _, e := range ents {
			if e.IsDir() {
				names = append(names, e.Name())
			}
		}
	}
	if len(names) == 0 {
		return fmt.Errorf("nothing recorded under %s yet: run trade_harness record", filepath.Join(data, "market"))
	}
	for _, n := range names {
		b, err := os.ReadFile(recorder.StatusPath(data, n))
		if err != nil {
			return fmt.Errorf("%s: %w", n, err)
		}
		fmt.Fprint(std.out, string(b))
		if s, err := recorder.ReadStatus(data, n); err == nil && s.Running && time.Since(s.Updated) > 30*time.Second {
			fmt.Fprintf(std.err, "%s: status not updated for %s: the recorder is not running (it stopped without a clean exit)\n",
				n, time.Since(s.Updated).Round(time.Second))
		}
	}
	return nil
}
