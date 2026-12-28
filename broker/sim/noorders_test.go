package sim

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// forbidden are san_exness's trading methods. The broker packages are
// the place a real order would be sent from, so they may not name them
// at all (whether or not they import san_exness) and may not import
// san_exness: the only Broker is this simulator.
var forbidden = regexp.MustCompile(`\b(OpenPosition|PlaceOrder|ModifyOrder|CancelOrder|ClosePosition)\b`)

func TestNoTradingCalls(t *testing.T) {
	root, err := filepath.Abs("..") // the broker package and its children
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		n++
		src := string(b)
		if m := forbidden.FindString(src); m != "" {
			t.Errorf("%s names %s: the harness must never trade", p, m)
		}
		if strings.Contains(src, `"github.com/wargasipil/san_exness`) {
			t.Errorf("%s imports san_exness: the broker packages must not reach a real account", p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 5 {
		t.Fatalf("checked only %d files under %s", n, root)
	}
}
