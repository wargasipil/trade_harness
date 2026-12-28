package risk

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/wargasipil/trade_harness/broker"
	"github.com/wargasipil/trade_harness/permission"
)

// Reason codes of a refusal (Refusal.Code, Decision.Rule). The UI and the
// audit log use them; docs/risk.md lists each with its rule and default.
const (
	CodeKill          = "kill_switch"        // the kill switch is tripped
	CodeKillFile      = "kill_unreadable"    // kill.json cannot be read: fail closed
	CodeDailyLoss     = "daily_loss"         // the day's loss reached max_daily_loss (trips the kill switch)
	CodeAccount       = "account_unreadable" // the broker's account or positions cannot be read
	CodeCurrency      = "currency"           // the account is not in the config's currency
	CodeTag           = "tag"                // no "<track>/<playbook>" on the order
	CodeTrack         = "track_unknown"      // the track has no limits in the config
	CodeInstrument    = "instrument_unknown" // the instrument is not in the config
	CodeSide          = "side"               // side is not buy or sell
	CodeSLRequired    = "sl_required"        // the entry has no stop-loss
	CodeSLSide        = "sl_side"            // the stop-loss is on the wrong side of the price
	CodeNoQuote       = "no_quote"           // no price for the instrument
	CodeStaleQuote    = "stale_quote"        // the newest price is older than max_quote_age
	CodePermMissing   = "perm_missing"       // no permission for the track
	CodePermExpired   = "perm_expired"       // the permission expired
	CodePermNoTrade   = "perm_no_trade"      // the permission allows nothing (empty allowed or size_mult 0)
	CodePermPlaybook  = "perm_playbook"      // the playbook is not allowed (not in allowed, or not on the menu)
	CodePermBias      = "perm_bias"          // the side is against the permission's bias
	CodePermInvalid   = "perm_invalid"       // the permission or the menu is broken or out of contract
	CodeNews          = "news_blackout"      // inside a news event's window
	CodeNewsFile      = "news_file"          // the news file cannot be read: fail closed
	CodeSession       = "session_window"     // outside the track's session window
	CodeSpread        = "spread"             // the spread is above max_spread
	CodeMaxOpenTotal  = "max_open_total"     // too many open positions in total
	CodeMaxOpenTrack  = "max_open_track"     // too many open positions on the track
	CodeSessionStop   = "session_stop"       // N losses in a row this session
	CodeSessionTrades = "max_trades_session" // the session's entry cap is used up
	CodeSizeTooSmall  = "size_too_small"     // the risk budget buys less than the minimum lot
	CodeSizeOver      = "size_over_limit"    // asked for more lots than the risk size allows
	CodeSLRemoved     = "modify_sl_removed"  // a modification removes the stop-loss
	CodeSLLooser      = "modify_sl_looser"   // a modification moves the stop-loss away (more risk)
	CodeUnknownPos    = "unknown_position"   // a modification of a position that is not open
)

// ErrRefused matches every *Refusal with errors.Is.
var ErrRefused = errors.New("risk: refused")

// Refusal is the error of a refused entry or modification.
type Refusal struct {
	Code string // one of the Code constants
	Text string // what happened, for people
}

func (r *Refusal) Error() string { return fmt.Sprintf("risk: refused (%s): %s", r.Code, r.Text) }

// Is makes errors.Is(err, ErrRefused) true.
func (r *Refusal) Is(target error) bool { return target == ErrRefused }

// CodeOf returns the reason code of a refusal error, or "".
func CodeOf(err error) string {
	var r *Refusal
	if errors.As(err, &r) {
		return r.Code
	}
	return ""
}

func refuse(code, format string, a ...any) *Refusal {
	return &Refusal{Code: code, Text: fmt.Sprintf(format, a...)}
}

// Proposal is an entry the caller wants: what to trade, on which track
// and playbook, and where the stop-loss is. The Guard sizes it.
type Proposal struct {
	Track      string      `json:"track"`    // "scalp" | "m15"
	Playbook   string      `json:"playbook"` // a playbook name from the menu
	Instrument string      `json:"instrument"`
	Side       broker.Side `json:"side"` // "buy" | "sell"
	// Lots 0 lets the Guard size the entry from risk_percent; a value
	// above the risk size is refused, never trimmed.
	Lots float64 `json:"lots,omitempty"`
	SL   float64 `json:"sl"`
	TP   float64 `json:"tp,omitempty"`
	Note string  `json:"note,omitempty"`
}

// Tag is the order tag the Guard sends: "<track>/<playbook>". Positions
// and trades carry it, which is how the per-track rules count them.
func (p Proposal) Tag() string { return p.Track + "/" + p.Playbook }

// ParseTag splits "<track>/<playbook>[/anything]".
func ParseTag(tag string) (track, playbook string, ok bool) {
	parts := strings.SplitN(tag, "/", 3)
	if len(parts) < 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// trackOf is the track of a tag, "" when it has none.
func trackOf(tag string) string {
	t, _, ok := ParseTag(tag)
	if !ok {
		return ""
	}
	return t
}

// Decision kinds.
const (
	KindOpen    = "open"    // an entry through Market/Open
	KindModify  = "modify"  // a stop-loss/take-profit change
	KindClose   = "close"   // always allowed; logged
	KindDryRun  = "dry_run" // Check: judged, nothing sent
	KindObserve = "observe" // Observe tripped the kill switch
)

// Decision is one line of decisions.jsonl: one check and its outcome.
type Decision struct {
	Time    time.Time `json:"time"` // the Guard's clock
	Kind    string    `json:"kind"`
	Allowed bool      `json:"allowed"`
	// Rule is the reason code of a refusal; "ok" when allowed.
	Rule   string `json:"rule"`
	Reason string `json:"reason,omitempty"`

	Proposal *Proposal `json:"proposal,omitempty"`
	// Lots is what the entry was sized to (allowed entries), or the risk
	// size it was compared with.
	Lots     float64 `json:"lots,omitempty"`
	Position int64   `json:"position,omitempty"` // modify, close
	SL       float64 `json:"sl,omitempty"`       // modify: the new levels
	TP       float64 `json:"tp,omitempty"`
	OrderID  int64   `json:"order_id,omitempty"` // the broker's order of an allowed entry
	// BrokerError is set when the check passed but the broker refused.
	BrokerError string `json:"broker_error,omitempty"`

	Permission *permission.Permission `json:"permission,omitempty"`
	Quote      *broker.Quote          `json:"quote,omitempty"`
	Equity     float64                `json:"equity,omitempty"`
	DayLoss    float64                `json:"day_loss"`
}
