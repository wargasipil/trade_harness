package risk

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// writes are the names an agent tool would need to change the limits, the
// kill switch or the counters.
var writes = regexp.MustCompile(`\brisk\.(WriteJSONAtomic|AppendJSONL|FileConfig|FileKill|FileState|FileDecisions|FileKillLog|FileNews)\b|"(kill|state)\.json"|"risk/|risk", "config\.json"`)

// TestAgentCannotWriteRisk: no agent or tool package may write under the
// risk dir. Agent tools may read the state (later) and trip the switch
// (risk.Trip), nothing more.
func TestAgentCannotWriteRisk(t *testing.T) {
	checked := 0
	for _, root := range []string{filepath.Join("..", "agent"), filepath.Join("..", "tools")} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			checked++
			if m := writes.FindString(string(b)); m != "" {
				t.Errorf("%s names %s: agent tools get no write access to the risk dir", p, m)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if checked == 0 {
		t.Fatal("no agent or tool sources found")
	}
}
