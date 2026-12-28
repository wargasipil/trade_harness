package recorder

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The recorder reads market data only. This package imports san_exness,
// so its non-test source may not name any of san_exness's trading methods
// (the module-wide guard in cmd/trade_harness checks the same).
func TestNoTradingCalls(t *testing.T) {
	forbidden := regexp.MustCompile(`\b(OpenPosition|PlaceOrder|ModifyOrder|CancelOrder|ClosePosition)\b`)
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		checked++
		if m := forbidden.Find(b); m != nil {
			t.Errorf("%s names %s: the recorder must never trade", f, m)
		}
	}
	if checked < 5 {
		t.Fatalf("only %d source files found", checked)
	}
}
