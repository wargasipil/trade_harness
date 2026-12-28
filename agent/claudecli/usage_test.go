package claudecli

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestReadUsage(t *testing.T) {
	data := t.TempDir()
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, time.Local)
	if u := ReadUsage(data, now); u.Calls != 0 || u.Day != "2026-12-28" {
		t.Fatalf("missing file: %+v", u)
	}
	if _, err := os.Stat(filepath.Join(data, "claude")); !os.IsNotExist(err) {
		t.Fatal("ReadUsage created the claude dir")
	}
	os.MkdirAll(filepath.Join(data, "claude"), 0o755)
	until := now.Add(time.Minute).UTC()
	os.WriteFile(filepath.Join(data, "claude", "usage.json"), []byte(`{"day":"2026-12-28","calls":7,"cooldown_until":"`+
		until.Format(time.RFC3339)+`","last_limit":"429"}`), 0o644)
	u := ReadUsage(data, now)
	if u.Calls != 7 || !u.CooldownUntil.Equal(until) || u.LastLimit != "429" {
		t.Fatalf("today: %+v", u)
	}
	if u := ReadUsage(data, now.AddDate(0, 0, 1)); u.Calls != 0 || u.Day != "2026-12-29" {
		t.Fatalf("next day: %+v", u)
	}
}
