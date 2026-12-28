# permission: the contract between the slow and the fast loop

The slow loop (the LLM, every M15/H1 or before news) writes a
**Permission**: the regime it sees, which playbooks may open trades, in
which direction, at what size and until when. The fast loop (plain Go on
ticks/S15/M1) opens a trade only when `permission.Allows` says yes.

The **Menu** is the approved regime → playbooks table per track. A human
approves it and keeps it in a file; the agent reads it and has no tool to
change it.

## Flow

```
 menu.json (human-approved)        slow loop (LLM)
        |                               |
        v                               v
   LoadMenu  ------------------>  Validate(p, menu, now)
                                        |  ok: becomes the current permission
                                        |  error: refused, logged; the old one
                                        |  expires on its own
                                        v
 fast loop signal (playbook, side) -> Allows(p, playbook, side, now)
                                        |  nil: pass to the risk engine
                                        |  error: no entry (reason logged)
```

No permission, an expired one, or one with empty `Allowed` means no new
entries. A crashed slow loop therefore stops new trades by itself.

## Types

```go
type Permission struct {
    Track      string    `json:"track"`       // "scalp" | "m15"
    Regime     string    `json:"regime"`      // a label from the menu's regime list
    Allowed    []string  `json:"allowed"`     // playbooks from the menu; empty = NO TRADE
    Bias       string    `json:"bias"`        // "long" | "short" | "both"
    SizeMult   float64   `json:"size_mult"`   // 0..1, scales the risk engine's size
    ValidUntil time.Time `json:"valid_until"` // after this no new entries
    Why        string    `json:"why"`
    CreatedAt  time.Time `json:"created_at"`
    Source     string    `json:"source"`      // "llm" | "manual" | "test"
}

func Validate(p *Permission, m *Menu, now time.Time) error
func Allows(p *Permission, playbook, side string, now time.Time) error // nil = allowed
func LoadMenu(path string) (*Menu, error)
```

### Validate checks

- the track is on the menu, the regime is one of the menu's regimes;
- every `Allowed` playbook is on the menu for that track **and** regime, with
  no duplicates;
- bias is `long`, `short` or `both`; `SizeMult` is within 0..1 (NaN refused);
- source is `llm`, `manual` or `test`;
- `CreatedAt` and `ValidUntil` are set, `ValidUntil` is after `CreatedAt`,
  `CreatedAt` is not more than a minute in the future;
- the validity span is at most the menu's `max_validity` (default 4h), so a
  permission cannot be written for days;
- it has not expired at `now`.

Empty `Allowed` is a valid permission: an explicit NO TRADE.

### Allows checks (per trade, fast)

Expiry (`now >= ValidUntil` is expired), `SizeMult` range, NO TRADE (empty
`Allowed` or `SizeMult` 0), playbook in `Allowed`, side `long`/`short`, and
bias. It assumes the permission already passed `Validate`.

## Menu file

```json
{
  "regimes": ["trend_up", "trend_down", "range", "event_wait", "unclear"],
  "tracks": {
    "m15":   {"trend_up": ["pullback_long"], "trend_down": ["pullback_short"],
              "range": ["range_fade"], "event_wait": [], "unclear": []},
    "scalp": {"range": ["dip_fade", "rip_fade"], "trend_up": ["dip_fade"],
              "trend_down": ["rip_fade"], "unclear": []}
  },
  "max_validity": "2h"
}
```

Rules (`Menu.Check`, run by `LoadMenu`/`ParseMenu`):

- 2-5 regimes, `unclear` among them; names are lower-case `a-z0-9_`;
- every regime named in a track is in `regimes`; a regime missing from a
  track allows nothing there;
- unknown fields are refused, so a typo cannot drop a rule silently;
- `max_validity` is a Go duration (`90m`, `2h`).

The playbook names above are an example (`permission/testdata/menu.json`).
The real menu is written when the playbooks exist (phase 7+).

## Errors

| Error | Cause | What to do |
|---|---|---|
| `ErrNoPermission` | nil permission | the slow loop has not written one; no entries until it does |
| `ErrExpired` | `now >= ValidUntil` | the slow loop must write a new one |
| `ErrNoTrade` | empty `Allowed` or `SizeMult` 0 | intended: no entries |
| `ErrNotAllowed` | playbook not on the menu (Validate) or not in `Allowed` (Allows) | the model picked outside the menu; enum-constrain the schema |
| `ErrBias` | side against `Bias` | intended |
| `ErrInvalid` | any other field out of contract, or a bad menu | fix the writer or the menu file |

Test them with `errors.Is`.

## Limits and security

- The menu is the only place a playbook becomes allowed. Keep it out of any
  agent tool that writes files.
- `SizeMult` only scales down what the risk engine computes; the risk
  engine's limits still apply on top (phase 4).
- Times are compared as instants; store them in UTC.

## Testing

```powershell
go test -timeout 15m ./permission/
```

Table tests cover: valid, NO TRADE, expired (at and after `ValidUntil`),
playbook off the menu, of another regime, of another track, `unclear`
allowing nothing, duplicates, unknown regime and track, bad bias, size
above 1, below 0 and NaN, bad source, missing and reversed times, too long
a validity, a future `CreatedAt`, bias mismatch both ways, bad side, and bad
menus. `ExampleAllows` shows typical use.
