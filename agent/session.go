package agent

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

// Event kinds in a session log.
const (
	KindUser       = "user"
	KindModel      = "model"
	KindToolCall   = "tool_call"
	KindToolResult = "tool_result"
	KindFinal      = "final"
	KindError      = "error"
)

// Event is one line of a session log (JSONL). The format is documented in
// docs/agent.md; the UI reads it.
type Event struct {
	Time    time.Time       `json:"time"`
	Session string          `json:"session"`
	Turn    int             `json:"turn"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Usage   *Usage          `json:"usage,omitempty"`
}

// Log appends events to one JSONL file per session. A nil *Log drops
// everything, so logging stays optional.
type Log struct {
	mu   sync.Mutex
	f    *os.File
	path string
}

var sessionID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)

// OpenLog opens (or creates) <dir>/<session>.jsonl for appending.
func OpenLog(dir, session string) (*Log, error) {
	if !sessionID.MatchString(session) {
		return nil, fmt.Errorf("agent: bad session id %q", session)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	p := filepath.Join(dir, session+".jsonl")
	f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &Log{f: f, path: p}, nil
}

// Path of the log file ("" for a nil log).
func (l *Log) Path() string {
	if l == nil {
		return ""
	}
	return l.path
}

// Write appends one event. Each event is one write of one line, so a
// reader never sees half a line from this process.
func (l *Log) Write(e Event) error {
	if l == nil {
		return nil
	}
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err = l.f.Write(b)
	return err
}

// Close closes the file.
func (l *Log) Close() error {
	if l == nil {
		return nil
	}
	return l.f.Close()
}

// ReadLog reads every event of a session log file. A torn last line (the
// writer crashed mid-write) is skipped.
func ReadLog(path string) ([]Event, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []Event
	for _, line := range splitLines(b) {
		var e Event
		if err := json.Unmarshal(line, &e); err != nil {
			continue
		}
		out = append(out, e)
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

// NewSessionID returns a sortable id: UTC time plus 4 random bytes, e.g.
// 20261228-041500-9f3a01bc.
func NewSessionID(now time.Time) string {
	var r [4]byte
	_, _ = rand.Read(r[:])
	return now.UTC().Format("20060102-150405") + "-" + hex.EncodeToString(r[:])
}

// Session is one conversation: its messages, its log and the usage so far.
// Run appends to it, so several Runs on one session continue the same
// conversation (the interactive chat does that).
type Session struct {
	ID       string
	Messages []Message
	Usage    Usage
	Log      *Log
	turn     int
}

// NewSession returns an empty session that logs to log (nil = no log).
func NewSession(id string, log *Log) *Session { return &Session{ID: id, Log: log} }

// Budget caps model calls across runs (for example per session or per
// experiment). A nil *Budget allows everything.
type Budget struct {
	mu   sync.Mutex
	Max  int
	used int
}

// ErrBudget is returned when the call budget is spent.
var ErrBudget = errors.New("agent: call budget spent")

// Take uses one call or returns ErrBudget.
func (b *Budget) Take() error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.Max > 0 && b.used >= b.Max {
		return ErrBudget
	}
	b.used++
	return nil
}

// Used returns the calls taken so far.
func (b *Budget) Used() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.used
}
