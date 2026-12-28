package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// forbidden are san_exness's trading methods. No package of this module
// that imports san_exness may name them in its non-test source: the
// harness never places, changes or closes a real order.
var forbidden = regexp.MustCompile(`\b(OpenPosition|PlaceOrder|ModifyOrder|CancelOrder|ClosePosition)\b`)

func TestNoExnessOrders(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("module root not found at %s", root)
	}
	srcs := map[string][]string{} // dir -> non-test .go files
	err = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "node_modules" || d.Name() == "bin" || strings.HasPrefix(d.Name(), ".")) && p != root {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			srcs[filepath.Dir(p)] = append(srcs[filepath.Dir(p)], p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	checked := 0
	for dir, files := range srcs {
		var all strings.Builder
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			all.Write(b)
		}
		src := all.String()
		if !strings.Contains(src, `"github.com/wargasipil/san_exness`) {
			continue
		}
		checked++
		if m := forbidden.FindString(src); m != "" {
			t.Errorf("%s imports san_exness and names %s: the harness must never trade", dir, m)
		}
	}
	t.Logf("%d package(s) import san_exness", checked)
}
