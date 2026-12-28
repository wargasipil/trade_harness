package risk

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Kill is kill.json: the kill switch. Once tripped, every entry is refused
// until a human runs `trade_harness risk reset`. Modifications that only
// tighten a stop and closes stay allowed.
type Kill struct {
	Tripped bool      `json:"tripped"`
	Reason  string    `json:"reason,omitempty"`
	By      string    `json:"by,omitempty"` // "auto:daily_loss", "cli", "ui", ...
	At      time.Time `json:"at,omitzero"`
	// The last reset (written by `risk reset` only).
	ResetAt   time.Time `json:"reset_at,omitzero"`
	ResetBy   string    `json:"reset_by,omitempty"`
	ResetNote string    `json:"reset_note,omitempty"`
}

// KillEvent is one line of kill_log.jsonl.
type KillEvent struct {
	Event  string    `json:"event"` // "trip" or "reset"
	Time   time.Time `json:"time"`
	By     string    `json:"by"`
	Reason string    `json:"reason"`
}

// ReadKill reads <dir>/kill.json. A missing file is an untripped switch.
func ReadKill(dir string) (Kill, error) {
	var k Kill
	b, err := os.ReadFile(filepath.Join(dir, FileKill))
	if errors.Is(err, os.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return k, err
	}
	if err := json.Unmarshal(b, &k); err != nil {
		return k, fmt.Errorf("risk: %s: %w", FileKill, err)
	}
	return k, nil
}

// Trip trips the kill switch in dir and logs it. Anyone may trip it (the
// CLI, the UI, the engine itself); a switch already tripped keeps its first
// reason and the new trip is only logged. There is deliberately no function
// here that clears it: that is `trade_harness risk reset`.
func Trip(dir, reason, by string, at time.Time) error {
	if reason == "" {
		return fmt.Errorf("risk: a trip needs a reason")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	k, err := ReadKill(dir)
	if err != nil {
		k = Kill{} // an unreadable file is replaced by a tripped one
	}
	if !k.Tripped {
		k.Tripped, k.Reason, k.By, k.At = true, reason, by, at.UTC()
		if err := WriteJSONAtomic(filepath.Join(dir, FileKill), k); err != nil {
			return err
		}
	}
	return AppendJSONL(filepath.Join(dir, FileKillLog), KillEvent{Event: "trip", Time: at.UTC(), By: by, Reason: reason})
}

// State is state.json, rewritten after every check. The UI reads it.
type State struct {
	Updated time.Time `json:"updated"`
	// Day is the local date (config offset) of the trading day DayStart
	// began; DayStartEquity is the equity the daily loss counts from.
	Day            string    `json:"day"`
	DayStart       time.Time `json:"day_start"`
	DayStartEquity float64   `json:"day_start_equity"`
	Equity         float64   `json:"equity"`   // at the last check
	DayLoss        float64   `json:"day_loss"` // DayStartEquity - Equity, floating included
	MaxDailyLoss   float64   `json:"max_daily_loss"`
	// EntriesToday counts the entries allowed and accepted by the broker.
	EntriesToday int `json:"entries_today"`
	// Sessions holds per-track session counters (tracks with a window).
	Sessions map[string]SessionState `json:"sessions"`
	Kill     Kill                    `json:"kill"`
}

// SessionState is a track's counters for its current (or last) session.
type SessionState struct {
	Key               string    `json:"key"` // local start, "2006-01-02T15:04"
	Start             time.Time `json:"start"`
	Trades            int       `json:"trades"`             // entries accepted this session
	ConsecutiveLosses int       `json:"consecutive_losses"` // at the last check
	Stopped           bool      `json:"stopped"`            // the session stop was reached
}

// ReadState reads <dir>/state.json (zero State when missing).
func ReadState(dir string) (State, error) {
	var s State
	b, err := os.ReadFile(filepath.Join(dir, FileState))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("risk: %s: %w", FileState, err)
	}
	return s, nil
}

// ReadDecisions reads decisions.jsonl; a torn last line is skipped.
func ReadDecisions(dir string) ([]Decision, error) {
	return readJSONL[Decision](filepath.Join(dir, FileDecisions))
}

// ReadKillLog reads kill_log.jsonl.
func ReadKillLog(dir string) ([]KillEvent, error) {
	return readJSONL[KillEvent](filepath.Join(dir, FileKillLog))
}

func readJSONL[T any](path string) ([]T, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []T
	for _, line := range splitLines(b) {
		var v T
		if json.Unmarshal(line, &v) == nil {
			out = append(out, v)
		}
	}
	return out, nil
}

func splitLines(b []byte) [][]byte {
	var out [][]byte
	start := 0
	for i, c := range b {
		if c == '\n' {
			if i > start {
				out = append(out, b[start:i])
			}
			start = i + 1
		}
	}
	if start < len(b) {
		out = append(out, b[start:])
	}
	return out
}

// WriteJSONAtomic writes v as indented JSON to path through a temp file
// and a rename, so a reader never sees half a file.
func WriteJSONAtomic(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return nil
}

// AppendJSONL appends v as one JSON line (one write per line).
func AppendJSONL(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(b, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
