# trade_harness design

This is the agreed design of trade_harness, an AI agent harness for trading
(XAUUSD first). Each later card builds one part of it; `docs/plan.md` lists
the order.

## 1. The LLM is the operator, not the predictor

There is no evidence that LLMs predict price. Live, lookahead-free
benchmarks found no significant alpha and showed that risk control decides
survival:

| Paper | arXiv | Finding |
|---|---|---|
| LLM Trading Agents Earn Beta, Not Alpha | 2611.19530 | 91 runs, 6 models: no significant alpha; exposure explained a median 78% of return; the same model with another seed ended 5.2 points apart; agents did follow rules reliably |
| AI-Trader | 2512.10971 | most agents had poor returns and weak risk management; risk control decided robustness across markets |
| FINSABER | 2505.07078 | over 20 years and 100+ symbols, reported LLM advantages fade; narrow evaluations overstate results |

So the work is split by what each side is good at:

- **Entries and exits** come from deterministic, backtestable Go code
  (playbooks).
- **The LLM** reads the market story, labels the regime, explains, reviews
  and proposes lessons. It writes code and runs deterministic backtests
  when researching strategies.
- **The risk engine** is plain code with hard limits that nothing learned
  can change.

## 2. Regime first

The question is not "which method is best" but "what is driving the market
right now (the Fed, risk-off, waiting for data, no driver), and which
playbook fits that, including NO TRADE?". Patterns exist but are temporary:
they change when the driver changes.

- Regimes are few (3-5) and backed by measurable inputs: trend strength,
  ATR, the event calendar.
- There is always an **"unclear / transition"** state. It means smaller
  size or no trade, since regimes are detected late.
- A fixed **menu** (regime → allowed playbooks, per track) is approved by a
  human. The LLM picks a regime and playbooks from it and cannot edit it.
- Each playbook is tested only on its own regime's periods; regime labels
  are checked against what the market did next; then the whole switcher is
  walked forward and run on a simulator. Historical regime labels for tests
  come from indicators only, because LLM labels of the past have lookahead.

## 3. Two speeds

```
      every M15/H1, or before news                ticks / S15 / M1
 +-----------------------------------+     +------------------------------+
 | SLOW loop (LLM, ~6 s per call)    |     | FAST loop (plain Go)         |
 |  story card, regime label         |     |  playbook signals            |
 |  -> Permission (validated vs menu)| --> |  Allows(permission, ...)?    |
 +-----------------------------------+     |  risk engine accepts/refuses |
                                           |  Broker (SimBroker)          |
                                           +------------------------------+
```

- The **slow loop** is the LLM. It runs every M15/H1 or before scheduled
  news and writes a **Permission**.
- The **fast loop** is plain Go on ticks/S15/M1. It opens trades only
  inside the current Permission. The LLM never sits in the per-trade path.
- An expired or missing permission means no new entries. A crashed slow
  loop therefore stops the fast loop instead of leaving it trading on stale
  views. Open positions keep their stop-loss and take-profit.

## 4. Two tracks from the start

| Track | Timeframes | Session | Example playbooks |
|---|---|---|---|
| `m15` | M15 / H1 | any | pullback in trend, range fade |
| `scalp` | M1 (S15/ticks for fills) | 20:00-24:00 WIB | dip-fade, rip-fade |

The scalp track's key experiment is regime-gated vs ungated dip-fade. Earlier
research on the same data found no ungated scalping rule with an edge
(entries without an edge lose about the spread), so the gate is the
hypothesis under test.

## 5. The Permission contract

The core type, written by the slow loop and obeyed by the fast loop
(package `permission`, see `docs/permission.md`):

```go
type Permission struct {
    Track      string    // "scalp" | "m15"
    Regime     string    // a label from the menu's regime list
    Allowed    []string  // playbook names from the menu; empty = NO TRADE
    Bias       string    // "long" | "short" | "both"
    SizeMult   float64   // 0..1, scales the risk engine's size
    ValidUntil time.Time // after this the fast loop stops opening trades
    Why        string    // short reason or a story-card reference
    CreatedAt  time.Time
    Source     string    // "llm" | "manual" | "test"
}
```

`Allowed` must be a subset of the menu for that track and regime. The menu
also caps how long a permission may be valid.

## 6. Risk engine

Plain code with hard limits: max lot, max daily loss, stop-loss required,
max open positions, news blackout, kill switch. Scalp-only rules: spread
filter, session window, a session stop after 3 losses, max trades per
session. The model can only propose; the code accepts or refuses. Learning
can never change these limits.

Decisions (details in `docs/risk.md`):

- The engine is a decorator around the `Broker` (`risk.Guard`), so every
  caller that holds a broker goes through it; closes always pass, reads
  pass straight on.
- The engine sizes entries itself (risk % of equity at the stop, times the
  permission's `size_mult`, capped by max lot). A caller may ask for fewer
  lots, never more; a request above the size is refused, not trimmed.
- Every entry needs a valid, unexpired permission for its track whose
  playbooks and bias allow it; the permission is validated against the
  human-approved menu on every entry.
- The day's loss counts from the equity at the day boundary (00:00 WIB by
  default), floating included; reaching the limit trips the kill switch.
  The day's start is persisted, and a fresh start recounts the day's closed
  trades, so neither a restart nor a lost state file resets the loss.
- The kill switch persists in a file read on every check. Anyone may trip
  it; only the `risk reset` command clears it, with a typed confirmation,
  and the package has no reset function. It does not close positions and
  holds across days.
- Modifications may only tighten the stop-loss; removing it is refused.
- The limits are a file a human writes; the engine never writes it, and no
  agent tool gets write access to the risk dir. Broken inputs (kill file,
  news file, permission, quote) refuse entries: fail closed.
- Per-track rules count positions and trades by their tag
  `<track>/<playbook>`, which every entry through the engine carries.

## 7. Broker and SimBroker

One `Broker` interface. The first and, for now, only implementation is the
**SimBroker**, fed with live data (bid/ask ticks and candles) and modelling
real costs (spread, spread widening at news and rollover, slippage, swap,
fill latency). MT5 or Exness demo/live implementations come much later and
only through the autonomy ladder.

Several virtual accounts run side by side on the same data:

| Account | What it is |
|---|---|
| A | the learning agent |
| B | the same agent without memory (control) |
| C | a rule baseline |
| - | buy-and-hold |

Decisions (details in `docs/broker.md`):

- **Candle mode wraps san_backtest's Live engine** instead of a second fill
  engine. Playbooks are san_backtest Strategies, and every fill rule
  (spread per candle, the worst case on a fill candle, pending orders,
  swap, commission, sessions, gaps) is san_backtest's own code, so a replay
  equals `san_backtest.Run` by construction; tests prove it on synthetic
  and real candles, in one catch-up and one candle at a time. A second
  engine would have to be kept equal forever.
- Candle-mode orders come only from the playbook: outside `Market`,
  `Modify` and `Close` calls are refused, because they would make the
  account differ from `Run` (and san_backtest sizes from a risk percent,
  not from lots). Code that sends its own orders uses tick mode.
- A replay snaps its end to the close of the last step candle at or before
  it, so Live and Run agree on which candle is the last (Live only knows
  the last candle when its close equals the end exactly). san_backtest is
  unchanged.
- **Tick mode** is new code: a market order fills on the first tick at
  least the latency after it was sent (300 ms, a guess until measured), at
  the ask or bid plus slippage (fixed plus a part scaled by recent tick
  volatility); SL/TP are checked on every tick and a gap fills at the gap
  price; the stop-loss wins over a close due on the same tick; swap at each
  17:00 New York rollover; margin is checked at sending and at the fill;
  stop-out closes the biggest loser first (0% by default, as Exness
  Standard), with negative balance protection. Take-profits fill at the
  tick's price without slippage.
- Recorded ticks are replayed on their arrival time, never the broker's
  stamp.
- Accounts persist as plain files under `<data>/sim/<account>/`
  (account.json rewritten atomically, JSONL files that only grow), which
  the UI reads.
- A replay continues from the account's balance and may not start before
  the newest data the account already traded.

## 8. Recorder

Saves every tick, candle and (later) headline with its **arrival time**.
That builds a dataset free of lookahead, so new agent versions can be
replayed fast. Replay is valid only for data after the model's training
cutoff; re-check when the model changes.

Decisions (details in `docs/recorder.md`):

- Tick files are split by the UTC day of the arrival time, so each file only
  grows at the end; replays order and filter by arrival, never by the
  broker's timestamp.
- Only closed candles are stored, fetched after each close and backfilled
  from the last stored one, so a missed fetch never leaves a hole.
- A gap counts only the time the market was open by the instrument's trade
  sessions (weekend and daily break excluded); its open seconds are stored
  beside its wall-clock length.
- The recorder is read-only toward Exness and stays a separate process, so
  it can run on a Linux server while the slow loop runs where the Claude
  CLI is signed in.

## 9. Learning

- Learning means notes in files reloaded into context, not model training.
- **Process lessons** (spread at rollover, a rule break, a bridge timeout)
  can be saved at once.
- **Market lessons** ("setup X works") come only from journal statistics
  over 30+ tagged samples. The agent proposes them and a human approves
  them before they become rules. Each is a hypothesis, validated on other
  periods and regimes first.
- Memory is updated incrementally (append and curate), never rewritten
  wholesale, to avoid the "context collapse" described in ACE (arXiv
  2510.04618).

## 10. Ownership

| Owner | Decides |
|---|---|
| Code | entries, exits, risk limits, fills |
| LLM | the story, the regime label, explanations, reviews, proposals |
| Human | the regime → playbook menu, lesson approval, risk limits, every step up the autonomy ladder |

Autonomy ladder: analyst → simulator → co-pilot (each order approved) →
autopilot within limits. A step up happens only after the current stage has
proven itself, and never without explicit human approval.

## 11. Model access

The Claude Code CLI first (`claude -p` on the machine's signed-in account,
no API key), behind the `agent.Provider` interface (`docs/agent.md`). An
API-key provider can be added later as one more adapter. Tool calls are
emulated with a JSON schema because the CLI's own tools are off.

## 12. UI

trade_harness has its own local web UI, separate from other tools:
`trade_harness serve` on 127.0.0.1 only.

Decisions (details in `docs/api.md`):

- Connect RPC (buf + connect-go, local plugins), one service per area
  (Recorder, Sim, Risk, Agent) plus HarnessService for the server itself.
  Handlers read through the owning package's reader API, so each file
  format is defined once.
- The API is read-only except `TripKillSwitch`: stopping new entries is
  always safe. There is no RPC to reset the kill switch, write the risk
  limits, send orders, change accounts or drive the agent; those stay with
  the CLI and a human. A test pins the exact RPC list.
- Live state comes from one server stream (`WatchStatus`, a snapshot at
  once and every 2 s), since browsers cannot stream requests; an
  unreadable file is reported inside the snapshot instead of ending it.
- Lists are newest first and paged with an offset token.
- Port 7496; a taken port moves to the next free one (up to 10) and says
  so. A non-loopback address needs `--allow-remote`; Host headers other
  than loopback names are refused (DNS rebinding). There is no login, so
  remote use belongs behind an SSH tunnel.
- The web app is embedded from `web/dist` with the `webdist` build tag,
  which the build scripts set only when it exists; otherwise a placeholder
  page is embedded, so the Go build never depends on the web build.

Web app decisions (details in `docs/ui.md`):

- React + Vite + TypeScript in `web/`, built on the shared UI kit
  (`@wargasipil/san-ui-kit`: AppShell, DataTable, Stat, StatusBadge,
  EmptyState, FormDialog, FactList, QuickFilter). App parts the kit lacks
  (two small SVG charts, the transcript entry) live in `web/src`.
- Four pages in one sidebar: Recorder, Sim accounts (list and detail),
  Risk, Agent (sessions and transcript). Pages have real paths (`/sim/A`);
  the server answers unknown paths with `index.html`.
- One WatchStatus stream for the whole app feeds the live parts (the
  recorder status, the kill switch, today's risk state, calls today); it
  reconnects by itself and an offline bar shows while it is down. Other
  data is polled quietly every 5-15 s. A load the user starts shows
  skeletons; a background refresh swaps data in place.
- The kill switch is shown on every page (a KILL badge on the Risk menu
  item) and, on the Risk page, as a large red banner. Tripping asks for a
  reason in a dialog; reset is never offered in the UI, only named as the
  CLI command.
- Tables load up to a few thousand newest rows and sort, search and page
  them in the browser (pages of 40), which keeps every column sortable.
- Empty states name the command that fills them; the UI itself creates
  nothing.
- `web/dist` and `web/node_modules` are git-ignored; the build scripts
  build the web app before the binary.

## 13. Where it runs

Built inside a larger monorepo for now, using `replace` paths to sibling
packages (`san_backtest`, `san_exness`), and published later. The recorder
and fast loop can move to a Linux server later as a linux/amd64 binary; the
slow loop stays where the Claude CLI is signed in.

## 14. Validation pitfalls (apply to every strategy and lesson)

- **Lookahead:** the model may know historical prices from training; trust
  forward runs.
- **Data snooping:** count attempts; keep an untouched holdout tested once.
- **Regime fit:** walk forward across trending, ranging, crash and
  high-volatility periods.
- **Baseline:** beat buy-and-hold and a simple rule clearly, or it is not an
  edge.

## 15. Hard rules of the code

- No real orders, ever, from this repo until the autonomy ladder says so.
  The only `Broker` is the simulator. A test fails if a package that
  imports san_exness names one of its trading methods.
- Servers bind 127.0.0.1 only.
- Credentials come only from environment variables.
- The data dir lives outside the repo.
