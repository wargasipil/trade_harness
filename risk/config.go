package risk

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wargasipil/trade_harness/permission"
)

// Files under the risk dir (<data>/risk).
const (
	FileConfig    = "config.json"     // the limits; written by a human only
	FileKill      = "kill.json"       // the kill switch
	FileKillLog   = "kill_log.jsonl"  // every trip and reset
	FileState     = "state.json"      // today's loss, session counters, kill state
	FileDecisions = "decisions.jsonl" // every check, allowed or refused
	FileNews      = "news.json"       // default news blackout file
)

// Dir is the risk dir under a data dir.
func Dir(data string) string { return filepath.Join(data, "risk") }

// Config is the risk limits (<dir>/config.json). Zero values in the file
// keep the defaults only where noted; see Defaults and docs/risk.md.
type Config struct {
	// Currency is the account currency the money limits are in. An
	// account in another currency is refused (code "currency").
	Currency string `json:"currency"`
	// UTCOffset is the fixed offset of the clock the day boundary and the
	// session windows are written in, e.g. "+07:00" (WIB).
	UTCOffset string `json:"utc_offset"`
	// DayStart is the local time ("HH:MM") a trading day begins; the
	// daily loss counts from the equity at that moment.
	DayStart string `json:"day_start"`
	// RiskPercent of equity is risked per trade (at the stop-loss),
	// before the permission's size_mult.
	RiskPercent float64 `json:"risk_percent"`
	// MaxLot caps every entry's size.
	MaxLot float64 `json:"max_lot"`
	// MaxOpenTotal caps open positions plus open orders on their way,
	// across all tracks (untagged positions included).
	MaxOpenTotal int `json:"max_open_total"`
	// MaxDailyLoss in account currency: when the day's loss (day-start
	// equity - equity now, floating included) reaches it, the kill switch
	// trips.
	MaxDailyLoss float64 `json:"max_daily_loss"`
	// MaxQuoteAge refuses an entry whose newest quote is older than this
	// (a Go duration, e.g. "60s"); the spread filter and the size need a
	// fresh price.
	MaxQuoteAge string `json:"max_quote_age"`
	// News is the news blackout.
	News NewsConfig `json:"news"`
	// Instruments are the instruments entries may use, with what sizing
	// needs. Profit must be in the account currency (XAUUSD in a USD
	// account).
	Instruments []Instrument `json:"instruments"`
	// Tracks holds the per-track limits. An entry for a track missing
	// here is refused.
	Tracks map[string]Track `json:"tracks"`

	// Dir is the risk dir this config was loaded from (LoadConfig sets
	// it). Empty: the Guard keeps the kill switch and state in memory
	// only, has no news file and writes no audit log (tests).
	Dir string `json:"-"`
}

// NewsConfig is where the blackout events come from.
type NewsConfig struct {
	// File holds the events (see NewsFile); relative paths are in the
	// risk dir. A missing file means no events; a broken one refuses
	// every entry (code "news_file").
	File string `json:"file"`
	// BeforeMin and AfterMin are the default window around an event that
	// gives none.
	BeforeMin int `json:"before_min"`
	AfterMin  int `json:"after_min"`
}

// Instrument is what sizing needs to know about an instrument.
type Instrument struct {
	Name         string  `json:"name"`
	ContractSize float64 `json:"contract_size"` // units per lot (XAUUSD: 100 oz)
	LotStep      float64 `json:"lot_step"`
	LotMin       float64 `json:"lot_min"`
}

// Track is one track's limits. The scalp track must set every field.
type Track struct {
	// MaxOpen caps the track's open positions plus open orders on their way.
	MaxOpen int `json:"max_open"`
	// MaxSpread refuses an entry when ask - bid is above it (price units);
	// 0 = no filter.
	MaxSpread float64 `json:"max_spread,omitempty"`
	// Session is the window entries may open in; empty = any time.
	Session *Window `json:"session,omitempty"`
	// SessionStopLosses stops the session after this many losing trades
	// in a row; 0 = off. Needs Session.
	SessionStopLosses int `json:"session_stop_losses,omitempty"`
	// MaxTradesPerSession caps the entries per session; 0 = off. Needs
	// Session.
	MaxTradesPerSession int `json:"max_trades_per_session,omitempty"`
}

// Window is a daily time window in the config's offset, "HH:MM" to
// "HH:MM" ("24:00" is midnight at the end of the day). An end at or before
// the start runs past midnight.
type Window struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

// Defaults are the limits used when config.json is missing, and the base a
// config file's fields override.
func Defaults() Config {
	return Config{
		Currency:     "USD",
		UTCOffset:    "+07:00",
		DayStart:     "00:00",
		RiskPercent:  0.5,
		MaxLot:       0.10,
		MaxOpenTotal: 2,
		MaxDailyLoss: 30,
		MaxQuoteAge:  "60s",
		News:         NewsConfig{File: FileNews, BeforeMin: 15, AfterMin: 15},
		Instruments: []Instrument{
			{Name: "XAUUSD", ContractSize: 100, LotStep: 0.01, LotMin: 0.01},
			{Name: "XAUUSDm", ContractSize: 100, LotStep: 0.01, LotMin: 0.01},
		},
		Tracks: map[string]Track{
			permission.TrackM15: {MaxOpen: 1},
			permission.TrackScalp: {MaxOpen: 1, MaxSpread: 0.35, Session: &Window{Start: "20:00", End: "24:00"},
				SessionStopLosses: 3, MaxTradesPerSession: 10},
		},
	}
}

// LoadConfig reads <dir>/config.json over the Defaults and validates it.
// A missing file gives the Defaults. Unknown fields are refused, so a typo
// cannot drop a limit silently. A track in the file starts from that
// track's default and changes only the fields it names. Every wrong field
// is named in the error. The returned Config has Dir set.
func LoadConfig(dir string) (Config, error) {
	cfg := Defaults()
	b, err := os.ReadFile(filepath.Join(dir, FileConfig))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return Config{}, fmt.Errorf("risk: config: %w", err)
	default:
		if cfg, err = ParseConfig(b); err != nil {
			return Config{}, err
		}
	}
	cfg.Dir = dir
	return cfg, cfg.Validate()
}

// ParseConfig parses config JSON over the Defaults (see LoadConfig). It
// does not validate.
func ParseConfig(b []byte) (Config, error) {
	cfg := Defaults()
	var raw struct {
		Tracks map[string]json.RawMessage `json:"tracks"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Config{}, fmt.Errorf("risk: config: %w", err)
	}
	// Everything but tracks, straight over the defaults.
	var top map[string]json.RawMessage
	if err := json.Unmarshal(b, &top); err != nil {
		return Config{}, fmt.Errorf("risk: config: %w", err)
	}
	delete(top, "tracks")
	rest, _ := json.Marshal(top)
	defTracks := cfg.Tracks
	if err := strictDecode(rest, &cfg); err != nil {
		return Config{}, fmt.Errorf("risk: config: %w", err)
	}
	cfg.Tracks = defTracks
	if raw.Tracks != nil {
		tracks := map[string]Track{}
		for name, rt := range raw.Tracks {
			tr := defTracks[name]
			if tr.Session != nil {
				w := *tr.Session
				tr.Session = &w
			}
			if string(bytes.TrimSpace(rt)) == "null" {
				continue // a track set to null is removed
			}
			if err := strictDecode(rt, &tr); err != nil {
				return Config{}, fmt.Errorf("risk: config: tracks.%s: %w", name, err)
			}
			tracks[name] = tr
		}
		// Tracks the file does not name keep their defaults.
		for name, tr := range defTracks {
			if _, named := raw.Tracks[name]; !named {
				tracks[name] = tr
			}
		}
		cfg.Tracks = tracks
	}
	return cfg, nil
}

func strictDecode(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

var trackRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)

// Validate checks every field and names each wrong one.
func (c Config) Validate() error {
	var errs []error
	bad := func(field, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", field, fmt.Sprintf(format, a...)))
	}
	finite := func(x float64) bool { return !math.IsNaN(x) && !math.IsInf(x, 0) }
	if !regexp.MustCompile(`^[A-Z]{3,4}$`).MatchString(c.Currency) {
		bad("currency", "%q is not a currency code such as USD", c.Currency)
	}
	if _, err := parseOffset(c.UTCOffset); err != nil {
		bad("utc_offset", "%v", err)
	}
	if m, err := parseClock(c.DayStart); err != nil || m >= 24*60 {
		bad("day_start", "%q is not HH:MM between 00:00 and 23:59", c.DayStart)
	}
	if !finite(c.RiskPercent) || c.RiskPercent <= 0 || c.RiskPercent > 5 {
		bad("risk_percent", "%v must be above 0 and at most 5", c.RiskPercent)
	}
	if !finite(c.MaxLot) || c.MaxLot <= 0 || c.MaxLot > 100 {
		bad("max_lot", "%v must be above 0 and at most 100", c.MaxLot)
	}
	if c.MaxOpenTotal < 1 || c.MaxOpenTotal > 100 {
		bad("max_open_total", "%d must be 1..100", c.MaxOpenTotal)
	}
	if !finite(c.MaxDailyLoss) || c.MaxDailyLoss <= 0 {
		bad("max_daily_loss", "%v must be above 0 (account currency)", c.MaxDailyLoss)
	}
	if d, err := time.ParseDuration(c.MaxQuoteAge); err != nil || d <= 0 {
		bad("max_quote_age", "%q is not a positive Go duration such as 60s", c.MaxQuoteAge)
	}
	if c.News.File == "" {
		bad("news.file", "is empty")
	}
	if c.News.BeforeMin < 0 || c.News.BeforeMin > 24*60 {
		bad("news.before_min", "%d must be 0..1440", c.News.BeforeMin)
	}
	if c.News.AfterMin < 0 || c.News.AfterMin > 24*60 {
		bad("news.after_min", "%d must be 0..1440", c.News.AfterMin)
	}
	if len(c.Instruments) == 0 {
		bad("instruments", "is empty: no instrument could be traded")
	}
	seen := map[string]bool{}
	for i, in := range c.Instruments {
		f := fmt.Sprintf("instruments[%d]", i)
		if in.Name == "" {
			bad(f+".name", "is empty")
		} else if seen[in.Name] {
			bad(f+".name", "%q is listed twice", in.Name)
		}
		seen[in.Name] = true
		if !finite(in.ContractSize) || in.ContractSize <= 0 {
			bad(f+".contract_size", "%v must be above 0", in.ContractSize)
		}
		if !finite(in.LotStep) || in.LotStep <= 0 {
			bad(f+".lot_step", "%v must be above 0", in.LotStep)
		}
		if !finite(in.LotMin) || in.LotMin <= 0 {
			bad(f+".lot_min", "%v must be above 0", in.LotMin)
		}
	}
	if len(c.Tracks) == 0 {
		bad("tracks", "is empty: no track could trade")
	}
	names := make([]string, 0, len(c.Tracks))
	for n := range c.Tracks {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		tr := c.Tracks[n]
		f := "tracks." + n
		if !trackRE.MatchString(n) {
			bad(f, "bad track name (a-z, 0-9, _)")
		}
		if tr.MaxOpen < 1 || tr.MaxOpen > c.MaxOpenTotal && c.MaxOpenTotal >= 1 {
			bad(f+".max_open", "%d must be 1..max_open_total (%d)", tr.MaxOpen, c.MaxOpenTotal)
		}
		if !finite(tr.MaxSpread) || tr.MaxSpread < 0 {
			bad(f+".max_spread", "%v must be 0 (off) or above", tr.MaxSpread)
		}
		if tr.Session != nil {
			if _, _, err := tr.Session.minutes(); err != nil {
				bad(f+".session", "%v", err)
			}
		}
		if tr.SessionStopLosses < 0 {
			bad(f+".session_stop_losses", "%d must be 0 (off) or above", tr.SessionStopLosses)
		}
		if tr.MaxTradesPerSession < 0 {
			bad(f+".max_trades_per_session", "%d must be 0 (off) or above", tr.MaxTradesPerSession)
		}
		if tr.Session == nil && (tr.SessionStopLosses > 0 || tr.MaxTradesPerSession > 0) {
			bad(f+".session", "is required by session_stop_losses and max_trades_per_session")
		}
		if n == permission.TrackScalp {
			// The scalp track always has its fast-loop limits.
			if tr.MaxSpread <= 0 {
				bad(f+".max_spread", "the scalp track needs a spread filter (above 0)")
			}
			if tr.Session == nil {
				bad(f+".session", "the scalp track needs a session window")
			}
			if tr.SessionStopLosses <= 0 {
				bad(f+".session_stop_losses", "the scalp track needs a session stop (above 0)")
			}
			if tr.MaxTradesPerSession <= 0 {
				bad(f+".max_trades_per_session", "the scalp track needs a cap (above 0)")
			}
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("risk: config is invalid:\n  %w", joinIndent(errs))
	}
	return nil
}

func joinIndent(errs []error) error {
	s := make([]string, len(errs))
	for i, e := range errs {
		s[i] = e.Error()
	}
	return errors.New(strings.Join(s, "\n  "))
}

// Location is the config's fixed zone.
func (c Config) Location() *time.Location {
	off, err := parseOffset(c.UTCOffset)
	if err != nil {
		off = 7 * 3600
	}
	return time.FixedZone(c.UTCOffset, off)
}

func (c Config) instrument(name string) (Instrument, bool) {
	for _, in := range c.Instruments {
		if in.Name == name {
			return in, true
		}
	}
	return Instrument{}, false
}

func (c Config) quoteAge() time.Duration {
	d, err := time.ParseDuration(c.MaxQuoteAge)
	if err != nil || d <= 0 {
		return time.Minute
	}
	return d
}

// parseOffset reads "+07:00", "-03:30" or "Z" into seconds east of UTC.
func parseOffset(s string) (int, error) {
	if s == "Z" || s == "+00:00" {
		return 0, nil
	}
	if len(s) != 6 || (s[0] != '+' && s[0] != '-') || s[3] != ':' {
		return 0, fmt.Errorf("%q is not an offset such as +07:00", s)
	}
	h, err1 := strconv.Atoi(s[1:3])
	m, err2 := strconv.Atoi(s[4:6])
	if err1 != nil || err2 != nil || h > 14 || m > 59 {
		return 0, fmt.Errorf("%q is not an offset such as +07:00", s)
	}
	off := h*3600 + m*60
	if s[0] == '-' {
		off = -off
	}
	return off, nil
}

// parseClock reads "HH:MM" (00:00..24:00) into minutes.
func parseClock(s string) (int, error) {
	if len(s) != 5 || s[2] != ':' {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	h, err1 := strconv.Atoi(s[:2])
	m, err2 := strconv.Atoi(s[3:])
	if err1 != nil || err2 != nil || m > 59 || h > 24 || (h == 24 && m != 0) {
		return 0, fmt.Errorf("%q is not HH:MM", s)
	}
	return h*60 + m, nil
}

func (w Window) minutes() (start, end int, err error) {
	if start, err = parseClock(w.Start); err != nil || start >= 24*60 {
		return 0, 0, fmt.Errorf("start %q is not HH:MM between 00:00 and 23:59", w.Start)
	}
	if end, err = parseClock(w.End); err != nil {
		return 0, 0, fmt.Errorf("end %q is not HH:MM between 00:00 and 24:00", w.End)
	}
	if end%(24*60) == start {
		return 0, 0, fmt.Errorf("start and end are the same time")
	}
	return start, end, nil
}
