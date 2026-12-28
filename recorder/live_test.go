package recorder

import (
	"context"
	"os"
	"testing"
	"time"

	exness "github.com/wargasipil/san_exness"
)

// TestLive records the real market for 45 s into a temp dir. It only
// reads (instrument conditions, candles, the ticks stream) and runs only
// with TH_LIVE=1 and the EXN_* variables set:
//
//	$env:TH_LIVE = "1"; go test -run TestLive -v -timeout 5m ./recorder/
func TestLive(t *testing.T) {
	if os.Getenv("TH_LIVE") != "1" {
		t.Skip("set TH_LIVE=1 and the EXN_* variables to record the live market")
	}
	key := os.Getenv("EXN_PRIVATE_KEY")
	if p := os.Getenv("EXN_PRIVATE_KEY_FILE"); p != "" {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		key = string(b)
	}
	c, err := exness.New(exness.Config{APIKey: os.Getenv("EXN_API_KEY"), PrivateKey: key, AccountID: os.Getenv("EXN_ACCOUNT_ID"),
		Gateway: os.Getenv("EXN_DISCOVERY_BASE_URL"), AccessPoint: os.Getenv("EXN_API_BASE_URL")})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	r, err := New(Config{Source: FromClient(c), Dir: dir, Backfill: 2 * time.Hour, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	if err := r.Run(ctx); err != nil {
		t.Fatal(err)
	}
	s, err := ReadStatus(dir, DefaultInstrument)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("status: market open %v, hours known %v, ticks %d, last candles %v, last error %q",
		s.MarketOpen, s.HoursKnown, s.TicksToday, s.LastCandle, s.LastError)
	if !s.HoursKnown {
		t.Errorf("trade sessions not read: %s", s.HoursNote)
	}
	if s.MarketOpen && s.TicksToday == 0 {
		t.Error("market open but no tick in 45 s")
	}
	n := 0
	for _, err := range Open(dir).Candles(DefaultInstrument, M1, time.Now().Add(-3*time.Hour), time.Now()) {
		if err != nil {
			t.Fatal(err)
		}
		n++
	}
	t.Logf("%d M1 candles stored", n)
}
