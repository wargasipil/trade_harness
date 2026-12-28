package sim

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"

	"github.com/wargasipil/trade_harness/broker"
)

// Store keeps simulated accounts under Dir (the CLI's <data>/sim), one
// folder each:
//
//	<Dir>/<account>/account.json   State, rewritten atomically
//	<Dir>/<account>/trades.jsonl   one broker.Trade per line, close order
//	<Dir>/<account>/fills.jsonl    one broker.Fill per line
//	<Dir>/<account>/equity.jsonl   one EquityPoint per line
//	<Dir>/<account>/runs.jsonl     one Run per line (each replay)
//
// The JSONL files only grow; a torn last line (a crash mid-write) is
// skipped by the readers. docs/broker.md has the field lists.
type Store struct {
	Dir string
	mu  sync.Mutex
}

// NewStore is a Store over dir (created on the first write).
func NewStore(dir string) *Store { return &Store{Dir: dir} }

// SchemaVersion is State.Schema.
const SchemaVersion = 1

// State is account.json.
type State struct {
	Schema       int       `json:"schema"`
	ID           string    `json:"id"`
	Mode         string    `json:"mode"` // ModeCandle or ModeTick
	Currency     string    `json:"currency"`
	Leverage     int       `json:"leverage"`
	StartBalance float64   `json:"start_balance"`
	Balance      float64   `json:"balance"`
	Equity       float64   `json:"equity"`
	Margin       float64   `json:"margin"`
	Open         int       `json:"open"`
	Trades       int       `json:"trades"`
	NetProfit    float64   `json:"net_profit"`
	Created      time.Time `json:"created"`
	Updated      time.Time `json:"updated"`
	// Last is the market time of the newest data the account has seen
	// (the last step candle's close, or the last tick). A replay must
	// start at or after it.
	Last       time.Time  `json:"last,omitzero"`
	StoppedOut bool       `json:"stopped_out,omitempty"`
	Note       string     `json:"note,omitempty"`
	Tick       *TickState `json:"tick,omitempty"` // tick mode: positions, pending orders, quotes
}

// EquityPoint is one line of equity.jsonl.
type EquityPoint struct {
	Time    time.Time `json:"time"`
	Balance float64   `json:"balance"`
	Equity  float64   `json:"equity"`
}

// Run is one line of runs.jsonl: a replay into the account.
type Run struct {
	Playbook     string    `json:"playbook"`
	Instrument   string    `json:"instrument"`
	Timeframes   []string  `json:"timeframes"`
	From         time.Time `json:"from"` // what really ran
	To           time.Time `json:"to"`
	Data         string    `json:"data"` // "csv:<dir>" or "recorded"
	Risk         float64   `json:"risk"`
	StartBalance float64   `json:"start_balance"`
	EndBalance   float64   `json:"end_balance"`
	Trades       int       `json:"trades"`
	Missed       int       `json:"missed"`
	NetProfit    float64   `json:"net_profit"`
	Notes        []string  `json:"notes,omitempty"`
	RanAt        time.Time `json:"ran_at"`
}

// Errors of the Store.
var (
	ErrNoAccount     = errors.New("sim: no such account")
	ErrAccountExists = errors.New("sim: account exists")
	ErrBadAccountID  = errors.New("sim: account id must be 1-64 letters, digits, '.', '_' or '-', starting with a letter or digit")
)

var idRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidID checks an account id (it becomes a folder name).
func ValidID(id string) error {
	if !idRe.MatchString(id) {
		return fmt.Errorf("%w: %q", ErrBadAccountID, id)
	}
	return nil
}

func (s *Store) dir(id string) string { return filepath.Join(s.Dir, id) }

// Create makes a new account. With force an existing one is replaced
// (its history deleted).
func (s *Store) Create(st State, force bool) error {
	if err := ValidID(st.ID); err != nil {
		return err
	}
	if st.Mode != ModeCandle && st.Mode != ModeTick {
		return fmt.Errorf("sim: mode %q (candle or tick)", st.Mode)
	}
	if st.Balance <= 0 || st.Leverage <= 0 || st.Currency == "" {
		return fmt.Errorf("sim: balance and leverage must be above 0 and the currency set")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.dir(st.ID)
	if _, err := os.Stat(d); err == nil {
		if !force {
			return fmt.Errorf("%w: %s (use --force to replace it)", ErrAccountExists, st.ID)
		}
		if err := os.RemoveAll(d); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(d, 0o755); err != nil {
		return err
	}
	now := time.Now().UTC()
	st.Schema, st.Created, st.Updated = SchemaVersion, now, now
	st.StartBalance, st.Equity = st.Balance, st.Balance
	return s.saveLocked(st)
}

// Load reads an account's state.
func (s *Store) Load(id string) (State, error) {
	if err := ValidID(id); err != nil {
		return State{}, err
	}
	b, err := os.ReadFile(filepath.Join(s.dir(id), "account.json"))
	if errors.Is(err, os.ErrNotExist) {
		return State{}, fmt.Errorf("%w: %s", ErrNoAccount, id)
	}
	if err != nil {
		return State{}, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return State{}, fmt.Errorf("sim: %s/account.json: %w", id, err)
	}
	return st, nil
}

// List reads every account, sorted by id.
func (s *Store) List() ([]State, error) {
	ents, err := os.ReadDir(s.Dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []State
	for _, e := range ents {
		if !e.IsDir() || ValidID(e.Name()) != nil {
			continue
		}
		st, err := s.Load(e.Name())
		if errors.Is(err, ErrNoAccount) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Save rewrites account.json (temporary file, fsync, rename).
func (s *Store) Save(st State) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	st.Updated = time.Now().UTC()
	return s.saveLocked(st)
}

func (s *Store) saveLocked(st State) error {
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	p := filepath.Join(s.dir(st.ID), "account.json")
	tmp := p + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// Files of an account folder.
const (
	FileTrades = "trades.jsonl"
	FileFills  = "fills.jsonl"
	FileEquity = "equity.jsonl"
	FileRuns   = "runs.jsonl"
)

// Append writes values as JSON lines to one of the account's files.
func Append[T any](s *Store, id, file string, values ...T) error {
	if len(values) == 0 {
		return nil
	}
	var buf bytes.Buffer
	for _, v := range values {
		b, err := json.Marshal(v)
		if err != nil {
			return err
		}
		buf.Write(b)
		buf.WriteByte('\n')
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(s.dir(id), file), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(buf.Bytes()); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// Read reads one of the account's JSONL files (a torn last line, without
// its newline, is skipped). A missing file is empty.
func Read[T any](s *Store, id, file string) ([]T, error) {
	f, err := os.Open(filepath.Join(s.dir(id), file))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r := bufio.NewReaderSize(f, 64*1024)
	var out []T
	for n := 1; ; n++ {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 && line[len(line)-1] == '\n' {
			var v T
			if e := json.Unmarshal(line, &v); e != nil {
				return out, fmt.Errorf("sim: %s/%s line %d: %w", id, file, n, e)
			}
			out = append(out, v)
		}
		if err != nil {
			break // io.EOF, or a torn last line
		}
	}
	return out, nil
}

// Journal is a tick account's Journal writing to its files.
func (s *Store) Journal(id string) Journal { return storeJournal{s: s, id: id} }

type storeJournal struct {
	s  *Store
	id string
}

func (j storeJournal) Fill(f broker.Fill) error   { return Append(j.s, j.id, FileFills, f) }
func (j storeJournal) Trade(t broker.Trade) error { return Append(j.s, j.id, FileTrades, t) }
