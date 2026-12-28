# risk: the risk engine

Hard limits in plain Go between anything that wants to trade (the fast
loop, later an agent tool or the UI) and the `Broker`. The model can only
propose; this code accepts or refuses. Nothing the agent can reach changes
these limits: they live in a file a human edits, the engine only reads it,
and a tripped kill switch is cleared only by a human at the CLI.

Use it whenever code sends orders: wrap the broker with `risk.Guard` and
give the fast loop the wrapped one. Package `risk`.

## Flow

```
 slow loop (LLM)                         human
   writes <data>/permission/<track>.json   edits <data>/risk/config.json, news.json
                   |                         |      runs `risk kill` / `risk reset`
                   v                         v
 fast loop --- Proposal / MarketOrder ---> risk.Guard ------------------> Broker (SimBroker)
 (playbook       {track, playbook,          1 kill switch (kill.json)       Market / Modify / Close
  signal)         instrument, side, sl}     2 day loss  -> trips the switch
                                            3 track, instrument, side, SL
                                            4 quote fresh, SL on the right side
                                            5 permission valid + allows it
                                            6 news blackout (news.json)
                                            7 session window, spread
                                            8 max open (total, track)
                                            9 session stop, entries per session
                                           10 size from risk % x size_mult, max lot
                                            |
                         refused: *Refusal{Code, Text}    every check -> decisions.jsonl
                                                          counters    -> state.json
```

`Close` always goes through. `Modify` is checked by its own rule (only
tighten). Reads (`Account`, `Quote`, `Positions`, ...) pass straight on.

## Use from Go

```go
cfg, err := risk.LoadConfig(risk.Dir(data))         // validated; missing file = defaults
perms := risk.Files{Dir: risk.PermissionDir(data)}  // menu.json + <track>.json
g, err := risk.Guard(acc, cfg, perms, clock)        // acc: any broker.Broker
// fast loop, on every tick or bar:
tripped, err := g.Observe(ctx)                      // trips the switch on the day's loss
o, err := g.Open(ctx, risk.Proposal{Track: "scalp", Playbook: "dip_fade",
    Instrument: "XAUUSDm", Side: broker.Buy, SL: 2641.10})
if risk.CodeOf(err) != "" { /* refused: log, no entry */ }
```

- `Guard(b, cfg, perms, clock)` returns `*Guarded`, a `broker.Broker`.
  `clock` is the time every rule is judged at: `risk.WallClock` live, the
  newest tick's time in a replay (so sessions, days and news windows are
  judged as they were). nil means the wall clock.
- `Open(ctx, Proposal)` checks, sizes and sends a market order tagged
  `<track>/<playbook>`.
- `Market(ctx, MarketOrder)` is the same check for code that only knows the
  `Broker` interface: the track and playbook come from the order's `Tag`
  (`"scalp/dip_fade"`); an order without one is refused (`tag`). `Lots: 0`
  lets the Guard size it.
- `Check(ctx, Proposal)` is a dry run: judged and logged (`dry_run`), nothing
  sent, no counter moved, the switch not tripped.
- `Observe(ctx)` updates the day's loss and trips the switch when it reached
  the limit. Call it on every tick/bar, so the switch trips when the loss is
  there, not only at the next entry.
- `Trip(reason, by)` trips the switch. `State()` is the counters.
- `PermissionSource` gives the approved menu and each track's current
  permission: `risk.Files` reads them from files on every call; `risk.Static`
  holds them in memory.
- `Snapshot` is a read-only broker made of fixed values, for dry runs.
- `Size(...)` is the sizing formula on its own.

The tag is how the per-track rules see positions and trades: every entry
through the Guard carries `<track>/<playbook>`; positions without a tag
count toward `max_open_total` only.

## Rules

Checked in this order; the first that fails is the refusal. The kill switch
and the day's loss come first, so a stopped engine says so whatever else is
wrong.

| # | Rule | Default | Code |
|---|---|---|---|
| 1 | Kill switch tripped | off | `kill_switch` |
| 1 | `kill.json` unreadable (fail closed) | | `kill_unreadable` |
| 2 | Account or positions unreadable | | `account_unreadable` |
| 2 | Account not in the config's currency | `USD` | `currency` |
| 2 | **Max daily loss**: day-start equity - equity (floating included) reaches the limit. **Trips the kill switch.** | 30 (account currency) | `daily_loss` |
| 3 | Track has no limits in the config | `m15`, `scalp` | `track_unknown` |
| 3 | Instrument not in the config | `XAUUSD`, `XAUUSDm` | `instrument_unknown` |
| 3 | Side not `buy`/`sell` | | `side` |
| 3 | **SL required** (missing, 0, negative, NaN, infinite) | | `sl_required` |
| 4 | No quote | | `no_quote` |
| 4 | Newest quote older than `max_quote_age` | 60s | `stale_quote` |
| 4 | SL on the wrong side (buy: SL >= bid; sell: SL <= ask) | | `sl_side` |
| 5 | **Permission** missing for the track | | `perm_missing` |
| 5 | Permission expired (`now >= valid_until`) | | `perm_expired` |
| 5 | Permission allows nothing (empty `allowed`, `size_mult` 0) | | `perm_no_trade` |
| 5 | Playbook not in `allowed`, or not on the menu | | `perm_playbook` |
| 5 | Side against `bias` | | `perm_bias` |
| 5 | Permission or menu broken (`size_mult` outside 0..1, too long a validity, wrong track, unreadable file, ...) | | `perm_invalid` |
| 6 | **News blackout**: inside `[event - before, event + after]` (ends included) | 15 / 15 min | `news_blackout` |
| 6 | News file broken (fail closed) | | `news_file` |
| 7 | **Session window** (scalp) | 20:00-24:00 WIB | `session_window` |
| 7 | **Spread filter** (scalp): ask - bid above `max_spread` | 0.35 | `spread` |
| 8 | **Max open positions**, total (pending entries count) | 2 | `max_open_total` |
| 8 | Max open positions on the track | m15 1, scalp 1 | `max_open_track` |
| 9 | **Session stop** (scalp): N losing trades in a row this session | 3 | `session_stop` |
| 9 | **Max entries per session** (scalp) | 10 | `max_trades_session` |
| 10 | **Size**: the risk budget buys less than the minimum lot | | `size_too_small` |
| 10 | Asked for more lots than the risk size (never trimmed) | | `size_over_limit` |
| M | **Modify** removes the SL (0, negative, NaN) | | `modify_sl_removed` |
| M | Modify moves the SL away from the entry (more risk) | | `modify_sl_looser` |
| M | Modify of a position that is not open | | `unknown_position` |

Details:

- **Size**: `lots = floor(equity x risk_percent% x size_mult / (|entry - SL| x contract_size), lot_step)`,
  then `min(lots, floor(max_lot))`. Entry is the ask for a buy and the bid
  for a sell (what the stop is measured from). Default `risk_percent` 0.5,
  `max_lot` 0.10. `size_mult` only scales down; a permission above 1 is
  refused (`perm_invalid`). A proposal may ask for fewer lots, never more.
- **Day**: starts at `day_start` (00:00) in `utc_offset` (+07:00). At the
  first check of a new day the start equity is the equity now minus the net
  of trades closed since the boundary, so a restart (or a lost
  `state.json`) still counts the day's realised losses. The day's start is
  kept in `state.json`, so a restart in the same day does not reset it.
- **Session**: a window `start`-`end` in the same offset; an end at or
  before the start runs past midnight; the session key is its local start.
  Consecutive losses count the track's trades closed in this session (net <
  0 is a loss, anything else ends the run), so a new session starts clean.
  Entries per session are the larger of the Guard's own count (kept in
  `state.json`, includes entries the broker rejected at the fill) and what
  the broker shows (positions, pending entries and trades of the track
  opened in this session).
- **Modify**: only tighter (buy: up, sell: down; equal is fine). TP changes
  are free. A position with no SL may get one. Tightening is allowed with
  the kill switch tripped.
- **Close** is always allowed and logged.
- Checks run one at a time (a mutex around check and send), so entries sent
  at the same moment cannot both slip under `max_open`.

## Kill switch

```
       off ──trip──> TRIPPED ──`risk reset` (human, typed RESET)──> off
        ^   (auto: daily_loss;   every entry refused;
        |    `risk kill`; UI)    closes and tightening allowed
        └──────── a reset while the day's loss is still at the limit trips again at the next check
```

- Lives in `<data>/risk/kill.json` and is read on every check, so a trip
  from another process (the CLI, later the UI) counts at once, and a restart
  keeps it.
- **Tripping** is allowed from anywhere: `risk.Trip(dir, reason, by, at)`,
  `Guarded.Trip`, `trade_harness risk kill --reason`, and the engine itself
  when the day's loss reaches the limit (`by: "auto:daily_loss"`). A second
  trip keeps the first reason and is only logged.
- **Resetting** is only `trade_harness risk reset --note "..."`, which asks
  you to type `RESET`. The `risk` package has no reset function (a test
  checks its exported names). The reset is written into `kill.json`
  (`reset_at`, `reset_by`, `reset_note`) and `kill_log.jsonl`.
- The switch does not close open positions: their stop-losses stay.
- It holds across days: crossing the day boundary resets the day's loss,
  not the switch.

## Files (`<data>/risk/`)

| File | Who writes | What |
|---|---|---|
| `config.json` | a human only | the limits (below); missing = defaults |
| `news.json` | a human or a script (a feed later) | blackout events |
| `kill.json` | trips; `risk reset` | the kill switch |
| `kill_log.jsonl` | trips; `risk reset` | every trip and reset |
| `state.json` | the engine, after every check | the counters (TH5's UI reads it) |
| `decisions.jsonl` | the engine, one line per check | the audit log (TH5's UI reads it) |

Permissions are read from `<data>/permission/menu.json` (human-approved) and
`<data>/permission/<track>.json` (the slow loop writes them); see
[permission.md](permission.md).

**No `agent` tool may get write access to `<data>/risk/`** (nor to
`menu.json`). Agent tools may read the state and may trip the switch, but
never write the config, the kill file, the state or the logs. A test fails
if a source under `agent/` or `tools/` names the risk files or the write
helpers.

### config.json

Fields not in the file keep their defaults; a track in the file starts from
that track's defaults and changes only the fields it names (`"m15": null`
removes a track). Unknown fields are refused, and every wrong field is named
in the error. The whole file with its defaults:

```json
{
  "currency": "USD",
  "utc_offset": "+07:00",
  "day_start": "00:00",
  "risk_percent": 0.5,
  "max_lot": 0.10,
  "max_open_total": 2,
  "max_daily_loss": 30,
  "max_quote_age": "60s",
  "news": {"file": "news.json", "before_min": 15, "after_min": 15},
  "instruments": [
    {"name": "XAUUSD",  "contract_size": 100, "lot_step": 0.01, "lot_min": 0.01},
    {"name": "XAUUSDm", "contract_size": 100, "lot_step": 0.01, "lot_min": 0.01}
  ],
  "tracks": {
    "m15":   {"max_open": 1},
    "scalp": {"max_open": 1, "max_spread": 0.35,
              "session": {"start": "20:00", "end": "24:00"},
              "session_stop_losses": 3, "max_trades_per_session": 10}
  }
}
```

| Field | Valid | Meaning |
|---|---|---|
| `currency` | 3-4 capitals | the account currency the money limits are in |
| `utc_offset` | `+HH:MM` | the zone of `day_start` and the session windows (fixed, no DST) |
| `day_start` | `00:00`-`23:59` | the trading day's boundary |
| `risk_percent` | (0, 5] | equity risked per trade at the stop |
| `max_lot` | (0, 100] | the largest entry |
| `max_open_total` | 1..100 | positions + pending entries, all tracks |
| `max_daily_loss` | > 0 | money; reaching it trips the switch |
| `max_quote_age` | Go duration > 0 | the oldest quote an entry may use |
| `news.file` | non-empty | relative to the risk dir, or absolute |
| `news.before_min`, `news.after_min` | 0..1440 | the default window |
| `instruments[]` | name, contract size, lot step, min lot > 0 | what may be traded; profit must be in the account currency |
| `tracks.<t>.max_open` | 1..`max_open_total` | per track |
| `tracks.<t>.max_spread` | >= 0 (0 = off) | price units |
| `tracks.<t>.session` | `HH:MM`-`HH:MM`, start != end | the window entries may open in |
| `tracks.<t>.session_stop_losses` | >= 0 (0 = off), needs a session | losses in a row |
| `tracks.<t>.max_trades_per_session` | >= 0 (0 = off), needs a session | |

The `scalp` track must have all four fast-loop limits (`max_spread`,
`session`, `session_stop_losses`, `max_trades_per_session` above 0); a
config that turns one off is refused.

The defaults fit a small simulated account (1000 USD, 0.5% = 5 USD a trade,
30 USD a day). Set real numbers before anything matters.

### news.json

```json
{"events": [
  {"time": "2026-12-04T13:30:00Z", "title": "US NFP"},
  {"time": "2026-12-10T19:00:00Z", "title": "FOMC", "before_min": 60, "after_min": 90},
  {"time": "2026-12-11T07:00:00Z", "title": "DE CPI", "instruments": ["EURUSD"]}
]}
```

Missing file: no events. Broken file, an event without a time or a
negative window: every entry is refused (`news_file`) until it is fixed.
`before_min`/`after_min` 0 or missing take the config's. `instruments`
empty = every instrument. The file is read on every entry, so edits count
at once.

### state.json

```json
{
  "updated": "2026-12-02T14:05:00Z",
  "day": "2026-12-02",
  "day_start": "2026-12-02T00:00:00+07:00",
  "day_start_equity": 1000,
  "equity": 987.5,
  "day_loss": 12.5,
  "max_daily_loss": 30,
  "entries_today": 3,
  "sessions": {
    "scalp": {"key": "2026-12-02T20:00", "start": "2026-12-02T20:00:00+07:00",
              "trades": 3, "consecutive_losses": 2, "stopped": false}
  },
  "kill": {"tripped": false}
}
```

Rewritten atomically after every check (temp file + rename). A
`state.json` that cannot be parsed stops `Guard` from starting rather than
forgetting the day's loss; fix or move it away by hand.

### decisions.jsonl

One JSON object per line, appended for every check:

| Field | |
|---|---|
| `time` | the Guard's clock |
| `kind` | `open`, `modify`, `close`, `dry_run`, `observe` (the switch tripped by `Observe`) |
| `allowed`, `rule`, `reason` | `rule` is the code, `ok` when allowed |
| `proposal` | track, playbook, instrument, side, lots asked, sl, tp |
| `lots` | the size it was given (or the risk size it was compared with) |
| `position`, `sl`, `tp` | modify and close |
| `order_id` | the broker's order of an allowed entry |
| `broker_error` | the check passed but the broker refused |
| `permission` | the permission used (when one was found) |
| `quote`, `equity`, `day_loss` | the market and account at the check |

```json
{"time":"2026-12-02T14:00:00Z","kind":"open","allowed":false,"rule":"spread","reason":"spread 0.360 is above max_spread 0.350","proposal":{"track":"scalp","playbook":"dip_fade","instrument":"XAUUSD","side":"buy","sl":1995.36},"permission":{...},"quote":{...},"equity":1000,"day_loss":0}
```

The log is best effort: a failed write never blocks a close.

## CLI (PowerShell)

```powershell
.\bin\trade_harness.exe risk show                    # limits, kill switch, today's state, last 10 decisions
.\bin\trade_harness.exe risk show -n 50 --json       # everything as JSON
.\bin\trade_harness.exe risk kill --reason "spike on NFP"
.\bin\trade_harness.exe risk reset --note "checked the feed, spread normal"   # asks you to type RESET
.\bin\trade_harness.exe risk check --file proposal.json                       # dry run on the file's snapshot
.\bin\trade_harness.exe risk check --file proposal.json --account A           # dry run on tick account A
```

`risk check` exits non-zero when the proposal is refused. Its file:

```json
{
  "proposal": {"track": "m15", "playbook": "range_fade", "instrument": "XAUUSD",
               "side": "buy", "sl": 1995.2},
  "now": "2026-12-02T03:00:00Z",
  "account": {"currency": "USD", "balance": 1000, "equity": 1000},
  "quotes": [{"instrument": "XAUUSD", "time": "2026-12-02T03:00:00Z", "bid": 2000, "ask": 2000.2}],
  "positions": [],
  "orders": [],
  "trades": []
}
```

`now` defaults to the newest quote (or the account's last tick with
`--account`). With `--account` the snapshot fields are ignored and the tick
account is opened read-only. The permission comes from `--permissions`
(default `<data>/permission`); the kill switch, news and day state are the
real ones in `<data>/risk`. Global flag `--data <dir>` as everywhere.

## How the loops will use it

- **Fast loop** (plain Go, ticks/S15/M1, phase 7+): holds the `*Guarded`
  as its broker. On every tick: `Observe`; on a playbook signal: `Open` with
  the playbook's stop. A refusal is a normal outcome, logged, no retry
  storm. It never sees the config.
- **Slow loop** (LLM): writes `<data>/permission/<track>.json`. That is its
  only lever: it chooses playbooks, bias, `size_mult` (scales down only) and
  validity (capped by the menu). It cannot raise a limit, clear the switch
  or size above `risk_percent`.
- **UI** (TH5/TH6): reads `state.json` and `decisions.jsonl`, may trip the
  switch (`risk.Trip`), never resets it.

## Errors

| Error | Cause | What to do |
|---|---|---|
| `risk: config is invalid: <field>: ...` | a value out of range in `config.json` (each wrong field on its own line) | fix those fields; the engine does not start until then |
| `risk: config: json: unknown field "x"` | a typo in `config.json` | fix the name (see the table above) |
| `risk: state.json: ... (fix or move it away by hand ...)` | a corrupt state file | look at it; moving it away restarts the counters (realised losses of the day are recounted from the trades) |
| `refused (kill_switch)` | the switch is tripped | find out why (`risk show`), then `risk reset` |
| `refused (daily_loss)` | the day's loss reached the limit; the switch is now tripped | stop for the day; reset only after review |
| `refused (perm_missing / perm_expired)` | no fresh permission for the track | the slow loop must write one; expected when it is down |
| `refused (news_file)` / `kill_unreadable` | a broken `news.json` / `kill.json` | fix the file; entries stay refused (fail closed) |
| `refused (stale_quote)` | no recent price | the feed is behind or down; check the recorder |
| `refused (size_too_small)` | the stop is too far for the risk budget | a closer stop, or accept no trade |
| `refused (tag)` | a `MarketOrder` without `<track>/<playbook>` | send through `Open`, or set the tag |
| `not confirmed; the kill switch stays tripped` | `risk reset` without typing `RESET` | type it exactly |
| `account X is in candle mode` | `risk check --account` on a candle account | candle accounts take playbook orders only; use a tick account or a file |

## Limits

- Profit must be in the account currency (XAUUSD in a USD account); other
  pairs need a conversion the engine does not do yet.
- The day's loss counts from the equity seen at the first check after the
  boundary (minus trades closed since): floating changes between the
  boundary and that check are not seen.
- The spread filter and session rules are per track; `m15` has none by
  default.
- The news feed does not exist yet; `news.json` is maintained by hand.
- One Guard per account at a time: two processes guarding the same account
  share `kill.json` but each counts its own session entries (the broker's
  count still applies).
- `risk reset` reads the confirmation from stdin; it trusts that only a
  human has a shell. Agents get no shell tool.

## Security

- The limits are data a human owns: `config.json` is read, never written,
  by the engine. Nothing the agent writes (a permission) can raise them:
  `size_mult` only scales down, validity is capped by the menu, playbooks
  must be on the human-approved menu.
- Fail closed: an unreadable kill file, news file, permission, menu, quote
  or account refuses entries. Only closes and tightening go through.
- The engine never sends to a real broker; the only `Broker` in the repo is
  the simulator.

## Testing

```powershell
go test -timeout 15m ./risk/ ./cmd/trade_harness/
go test -race -timeout 10m ./risk/
```

| Test | Covers |
|---|---|
| `TestRules` | every rule at its limit and just past it (sizes, max lot, max open total/track with pending orders, daily loss, news window ends, session start/end, spread, session stop, entries per session, quote age, every permission outcome, size_mult) |
| `TestSizing` | the size formula: floors, caps, min lot, no distance, no equity |
| `TestModifyRules`, `TestCloseAlwaysAllowed` | only tighter, TP free, closes and tightening while tripped |
| `TestAttacks` | huge `size_mult`, asking for lots, no SL through `Market` and through modify, loosening in small steps, expired / too long / other-track permissions, playbook off the menu, wrong side for the bias, entering after the kill switch (and after a restart, and with a broken `kill.json`), crossing the day boundary, a restart and a lost `state.json` in the same day, 3 losses then a new trade, the session cap after a lost `state.json`, a spread just over, a stale quote, NaN/Inf stops, a dry run, the config never written |
| `TestConcurrentEntries` | 20 entries at once with `max_open` 1: one is sent |
| `TestGuardOnTickSim` | the Guard over the tick simulator: a falling market, the day's loss trips the switch mid-run, every later entry refused, the audit log matches |
| `TestNoResetAPI`, `TestAgentCannotWriteRisk` | no exported reset or config writer; no agent/tool source names the risk files |
| `TestConfig*`, `TestDayAndSession`, `TestTripLog` | defaults, overrides, every wrong field named, unknown fields, day/session boundaries incl. a window past midnight |
| `TestRiskCommands`, `TestRiskCheckAccount` (cmd) | `show`, `kill`, `reset` (wrong words refused), `check` from a file and against a tick account |
| `ExampleGuard` | typical use |
