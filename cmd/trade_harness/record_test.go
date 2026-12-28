package main

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/urfave/cli/v3"
	exness "github.com/wargasipil/san_exness"
	"github.com/wargasipil/trade_harness/recorder"
)

// quietSource is a market with no ticks: the stream waits until it is
// closed or the read context ends.
type quietSource struct{}

func (quietSource) Instrument(ctx context.Context, name string) (exness.InstrumentCondition, error) {
	return exness.InstrumentCondition{Instrument: name}, nil
}

func (quietSource) Candles(ctx context.Context, q exness.CandleQuery) ([]exness.Candle, error) {
	return nil, nil
}

func (quietSource) Ticks(ctx context.Context) (recorder.TickStream, error) {
	return &quietStream{}, nil
}

type quietStream struct{}

func (*quietStream) Subscribe(ctx context.Context, id string, sub exness.Subscription) error {
	return nil
}
func (*quietStream) Next(ctx context.Context) (exness.Message, error) {
	<-ctx.Done()
	return exness.Message{}, ctx.Err()
}
func (*quietStream) Close() error { return nil }

func TestRecordRunsAndStatus(t *testing.T) {
	old := newSource
	newSource = func(*cli.Command) (recorder.Source, error) { return quietSource{}, nil }
	t.Cleanup(func() { newSource = old })
	data := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	var out, errb bytes.Buffer
	done := make(chan error, 1)
	go func() {
		done <- app(strings.NewReader(""), &out, &errb).Run(ctx, []string{"trade_harness", "--data", data, "record", "-i", "XAUUSDm", "--backfill", "1h"})
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if s, err := recorder.ReadStatus(data, "XAUUSDm"); err == nil && s.Connected {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no connected status; stderr %s", errb.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errb.String(), "stopped; files flushed") {
		t.Fatalf("stderr %s", errb.String())
	}
	sout, serr, err := runCLI(t, "", "--data", data, "record", "status")
	if err != nil {
		t.Fatal(err, serr)
	}
	var s recorder.Status
	if err := json.Unmarshal([]byte(sout), &s); err != nil || s.Instrument != "XAUUSDm" || s.Running || s.Connected {
		t.Fatalf("status %s (%v)", sout, err)
	}
}

func TestRecordNeedsCredentials(t *testing.T) {
	for _, k := range []string{"EXN_API_KEY", "EXN_PRIVATE_KEY", "EXN_PRIVATE_KEY_FILE", "EXN_ACCOUNT_ID"} {
		t.Setenv(k, "")
	}
	_, _, err := runCLI(t, "", "--data", t.TempDir(), "record")
	if err == nil || !strings.Contains(err.Error(), "EXN_API_KEY") {
		t.Fatalf("err = %v", err)
	}
	_, _, err = runCLI(t, "", "--data", t.TempDir(), "record", "status")
	if err == nil || !strings.Contains(err.Error(), "nothing recorded") {
		t.Fatalf("status err = %v", err)
	}
}
