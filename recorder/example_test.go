package recorder_test

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/wargasipil/trade_harness/recorder"
)

// Replaying recorded ticks by arrival time. The data dir is what the
// recorder was given (trade_harness record --data); here a day file is
// written by hand so the example runs on its own.
func ExampleStore_Ticks() {
	data, _ := os.MkdirTemp("", "recorder-example")
	defer os.RemoveAll(data)
	dir := filepath.Join(data, "market", "XAUUSDm", "ticks")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "2026-12-28.jsonl"), []byte(
		`{"time":"2026-12-28T10:00:00.1Z","arrival":"2026-12-28T10:00:00.25Z","bid":2650.1,"ask":2650.35}`+"\n"+
			`{"time":"2026-12-28T10:00:01Z","arrival":"2026-12-28T10:00:01.2Z","bid":2650.2,"ask":2650.45}`+"\n"), 0o644)

	from := time.Date(2026, 12, 28, 10, 0, 0, 0, time.UTC)
	for t, err := range recorder.Open(data).Ticks("XAUUSDm", from, from.Add(time.Hour)) {
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Printf("%s bid %.2f ask %.2f\n", t.Arrival.Format("15:04:05.000"), t.Bid, t.Ask)
	}
	// Output:
	// 10:00:00.250 bid 2650.10 ask 2650.35
	// 10:00:01.200 bid 2650.20 ask 2650.45
}
