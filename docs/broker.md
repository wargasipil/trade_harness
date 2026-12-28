# Broker and SimBroker

`broker.Broker` is the one interface the fast loop, the agent tools and the
UI use to see an account and act on it. Its only implementation is the
simulator in `broker/sim`: virtual accounts with Exness's real costs. Nothing
in these packages talks to a real broker; a test fails if they name a
trading method of the Exness client or import it.

Use it to:

- replay a playbook (a san_backtest Strategy) over recorded or CSV candles
  into an account, with results identical to `san_backtest.Run` (**candle
  mode**, the m15 track);
- run code that sends its own market orders on bid/ask ticks, with latency
  and slippage (**tick mode**, the scalp track);
- keep several accounts side by side (A, B, C, buy-and-hold) on disk, where
  the UI reads them.

## Flow

```
 recorder files (<data>/market)        CSV folder (san_backtest format)
   ticks/*.jsonl(.gz)  candles/*/*.csv        <inst>_<TF>.csv, <inst>.json
        |                  |                          |
        | Store.Ticks      | sim.Recorded             | bt.CSV
        v                  v                          v
  +-----------+     +------------------------------------------+
  | TickSim   |     | CandleSim / sim.Replay                   |
  | (tick     |     |   san_backtest Live (NewLive ... Finish) |
  |  mode)    |     |   = san_backtest.Run's engine            |
  +-----------+     +------------------------------------------+
        \                         /
         \   broker.Broker       /     Account Quote Positions Orders
          +-----------+---------+      Market Modify Close Trades Fills
                      |
                      v
        <data>/sim/<account>/  account.json trades.jsonl fills.jsonl
                               equity.jsonl runs.jsonl
                      |
                      v
          trade_harness sim ls / show      (TH5 UI reads the same files)
```

## Run it (PowerShell)

```powershell
.\build.ps1
.\bin\trade_harness.exe sim playbooks
.\bin\trade_harness.exe sim new A --balance 1000 --note "A: learning agent"
.\bin\trade_harness.exe sim new BH --balance 1000 --note "buy-and-hold"

# a playbook over the recorder's candles (trade_harness record must have stored them)
.\bin\trade_harness.exe sim replay A --playbook moving_average --tf M15 --from 2026-12-01 --to 2026-12-28

# or over a CSV folder in san_backtest's format, with real conditions
.\bin\trade_harness.exe sim replay A --playbook dip_fade_m1 --from 2026-12-01 --to 2026-12-28 `
    --csv C:\data\xau --instrument XAUUSD --instrument-file C:\data\xau\XAUUSD.json

.\bin\trade_harness.exe sim ls
.\bin\trade_harness.exe sim show A --trades 20
.\bin\trade_harness.exe sim show A --json
```

`--data <dir>` (or `TRADE_HARNESS_DATA`) moves everything; the default is
`%LOCALAPPDATA%\trade_harness` (`~/.local/share/trade_harness` elsewhere).

## The interface

```go
type Broker interface {
	Account(ctx) (Account, error)              // balance, equity, margin, free, margin level, open count, time
	Quote(ctx, instrument) (Quote, error)      // newest bid/ask
	Positions(ctx) ([]Position, error)         // open, oldest first
	Orders(ctx) ([]Order, error)               // sent, not filled yet
	Market(ctx, MarketOrder) (Order, error)    // {Instrument, Side, Lots, SL, TP, Tag}; the fill comes later
	Modify(ctx, position, sl, tp) error
	Close(ctx, position, reason) error         // a close request (fills like a market order)
	Trades(ctx, from, to) ([]Trade, error)     // closed, by close time
	Fills(ctx, from, to) ([]Fill, error)       // open, close, sl, tp, stop_out, end, rejected
}
```

Prices are in the quote currency, money in the account currency. Ids are
unique per account (`int64`). `SL`/`TP` 0 means none: the broker accepts an
order without a stop-loss, the risk engine (TH4) is what requires one.
Sizing is the caller's job in tick mode (the risk engine sizes); in candle
mode san_backtest sizes each trade from `--risk` percent of the balance.

| Fill kind | Means |
|---|---|
| `open` | a market order opened a position |
| `close` | a close request filled |
| `sl` / `tp` | the stop-loss / take-profit |
| `stop_out` | the broker closed it: margin level at or below the stop-out level |
| `end` | a replay ended with it open ("closed at end") |
| `rejected` | refused at the moment of the fill (`reason`: margin, invalid levels, market closed) |

## Candle mode (m15 track)

**Choice: wrap `san_backtest.Live`, do not reimplement fills.** `CandleSim`
holds a `san_backtest.Live` and maps its state to the broker types;
`sim.Replay` runs `NewLive` over a past range and `Finish`es it. Every fill
rule (each candle's bid/ask spread, the worst case on a fill candle, pending
limit and stop orders, several positions, swap at each rollover, commission,
sessions, gaps, rule #1) is san_backtest's own code, so the results are
san_backtest's by construction, and the proof below checks it. A second
engine would have to be kept equal to it forever.

What that means:

- **Orders come from the playbook only.** `Market`, `Modify` and `Close`
  return `broker.ErrPlaybookDriven`. Letting outside calls inject orders
  would make the account differ from `Run`, and san_backtest sizes from a
  risk percent, not from lots. Code that sends its own orders uses tick mode.
- **`To` is snapped** to the close of the last step candle at or before it.
  `Live` marks its last candle (no signal after it) only when that close
  equals `To` exactly, while `Run` takes the last candle closing at or before
  `To`; without the snap a `To` on a weekend lets the last candle emit a
  signal that `Run` never asks for (this showed up as one extra `signal`
  decision). `Result.Range.RequestedTo` keeps the asked value. san_backtest
  itself is unchanged.
- **Fills** are derived from trades: an `open` at the entry and a close at
  the exit, the commission split evenly. Skipped signals are not fills; they
  are `Result.Missed` (the run line counts them).
- `Positions[].Profit` is san_backtest's: floating profit after the opening
  commission and the swap so far.
- `sim replay` replays into **candle-mode** accounts. Each replay must start
  at or after the account's `last` (no going back over data it already
  traded); it continues from the account's current balance.

## Tick mode (scalp track)

`sim.NewTick(TickConfig)` gives a `*TickSim`. Feed it ticks in time order
with `Feed(broker.Quote)`; recorded ticks go through
`sim.FeedTicks(ts, instrument, recorder.Open(data).Ticks(...), each)`, which
uses each tick's **arrival time** (what a live run would have seen), never
the broker's stamp. On every tick, in this order:

1. **Swap** for every 17:00 New York rollover passed (san_backtest's
   `Rollovers`), at the last quote, times the day's multiplier (triple on
   Wednesday for gold).
2. **SL/TP** of that instrument's positions. A long exits on the bid, a
   short on the ask. A tick past the level (a gap) fills at the tick's price,
   not at the level. The stop-loss is checked first, and before any order
   due on the same tick.
3. **Orders whose latency has passed**, oldest first: opens fill at the ask
   (buy) or bid (sell) plus slippage; close requests at the bid/ask minus
   slippage. A close request for a position already gone (stopped, stopped
   out) does nothing.
4. **Stop-out**: while the margin level (equity / margin x 100) is at or
   below `StopOut`, the biggest loser is closed at the current quote.

`Market` checks lots (min, max, step), the levels against the newest quote
(MT5's rule: a buy's SL below the bid and TP above it; a sell's against the
ask), the trade sessions, the account not stopped out, and the free margin
at the current price; the fill re-checks sessions, levels and margin, and a
refusal there is a `rejected` fill. `Modify` takes effect at once. The
account's state (`TickSim.State()`) saves into `account.json`, and
`TickConfig.State` + `History` restore it (`TestRestore`).

### Costs

| Cost | Candle mode | Tick mode |
|---|---|---|
| Spread | each candle's ask - bid (or `--spread`) | each tick's ask - bid |
| Commission | instrument's, per lot per side, on the open and the close | same (`Costs.Commission` overrides) |
| Swap | rollovers at 17:00 New York, points x point x contract, day multipliers | same (`Costs.Swap` money per lot overrides) |
| Slippage | `--slippage` price on market fills and stops | `Slippage{Fixed, VolFactor, VolTicks}` (below) |
| Contract size, lots, digits, sessions | instrument conditions | same |
| Margin | lots x contract x price / leverage x margin % | same, plus stop-out |
| Latency | none: a signal fills at the next candle's open | `Latency` (default 300 ms) |

Instrument conditions come from an instrument file (san_backtest's
`Instrument` as JSON, the same `<inst>.json` its CSV source reads), else the
built-in XAUUSD ones (`sim.DefaultInstrument`: contract 100, 3 digits, lots
0.01-200 step 0.01, no commission, swap long -471.7 / short 0 points as read
from Exness in November 2026, triple swap Wednesday, **no session limits**).
They drift: use a file for anything that matters.

### Latency and slippage assumptions

- **Latency 300 ms** from sending to the earliest tick that can fill. A
  guess until measured. `LatencyNone` fills on the very tick the order was
  sent at (optimistic; for tests and comparisons).
- **Slippage** on every fill that takes the market (opens, close requests,
  stop-losses, stop-outs; not take-profits, which fill at the tick like a
  limit): `Fixed + VolFactor x mean |mid change| over the last VolTicks
  ticks` (default window 20). Both default to 0 in code; set them.
- **Stop-out 0%** by default (Exness Standard); set `StopOut` (e.g. 50) for
  accounts with another level. A balance left below zero after a stop-out is
  set to 0 (negative balance protection).
- Not modelled: requotes, partial fills, a modify's own round trip,
  spread markups beyond what the ticks carry, swap-free accounts (set swap
  to 0 with `Costs.Swap`).

### Calibrating

When a demo or cent account trades (later cards, via the MT5 bridge):

1. Log for each real order: the send time, the broker's ack and fill
   times, the requested and filled price, and the quote at sending.
2. **Latency** = the median (and the 90th percentile) of fill time - send
   time. Set `Latency` to the median; run a second account at the 90th.
3. **Slippage** = filled price - the quote's side at the fill tick, against
   the trader. Fit `Fixed` as the median when the market is calm and
   `VolFactor` from how it grows with the tick volatility before the fill.
4. Compare a simulated account fed the same ticks with the real fills
   (`fills.jsonl` side by side) every few weeks, and after any change of
   broker server, VPS or account type.

## Accounts on disk

`<data>/sim/<account>/` (the account id: 1-64 of letters, digits, `.`, `_`,
`-`, starting with a letter or digit):

| File | Content |
|---|---|
| `account.json` | `sim.State`, rewritten atomically (temp file, fsync, rename) |
| `trades.jsonl` | one `broker.Trade` per line, in close order |
| `fills.jsonl` | one `broker.Fill` per line |
| `equity.jsonl` | `{"time","balance","equity"}` after every step candle (candle mode) |
| `runs.jsonl` | one `sim.Run` per replay |

The JSONL files only grow; a torn last line (a crash mid-write) is skipped
by `sim.Read`. `account.json` fields: `schema` (1), `id`, `mode` (`candle` or
`tick`), `currency`, `leverage`, `start_balance`, `balance`, `equity`,
`margin`, `open`, `trades`, `net_profit`, `created`, `updated`, `last` (the
market time of the newest data the account saw), `stopped_out`, `note`, and
for tick mode `tick` (balance, next id, positions with their initial stop,
risk and last rollover, pending orders, last quotes).

`broker.Trade` fields: `position_id`, `order_id`, `instrument`, `side`
(`buy`/`sell`), `lots`, `entry`, `exit`, `sl` (opening stop), `final_sl`,
`tp`, `open_time`, `close_time`, `gross`, `commission` (both sides,
positive), `swap` (negative = paid), `net` (= gross - commission + swap),
`risk`, `r`, `reason`, `tag`, `strategy`. `broker.Fill`: `id`, `order_id`,
`position_id`, `kind`, `instrument`, `side` (the side the fill traded on),
`lots`, `price`, `bid`, `ask`, `slippage`, `requested`, `time`,
`commission` (this side), `reason`. `sim.Run`: `playbook`, `instrument`,
`timeframes`, `from`, `to` (what really ran), `data` (`recorded` or
`csv:<folder>`), `risk`, `start_balance`, `end_balance`, `trades`, `missed`,
`net_profit`, `notes`, `ran_at`.

## The `sim` CLI

| Command | Flags |
|---|---|
| `sim new <account>` | `--balance 1000`, `--currency USD`, `--leverage 200`, `--mode candle\|tick`, `--note`, `--force` (replace, deleting its history) |
| `sim ls` | |
| `sim show <account>` | `--trades 10` (last N), `--json` (account.json as is) |
| `sim replay <account>` | `--playbook/-p` (required), `--from` (required), `--to` (default now), `--tf M15[,H1]` (default the playbook's), `--instrument/-i XAUUSDm`, `--csv <dir>` (else the recorder's files), `--instrument-file`, `--risk 1`, `--max-open`, `--spread`, `--commission`, `--swap LONG,SHORT`, `--slippage` |
| `sim playbooks` | lists the playbooks and their timeframes |

Playbooks are san_research's registered approaches (`RegisterAll`: the
M15/H1 approaches, the trend chains, `dip_fade_m1`) and san_backtest's
examples (`big_trend`, `breakout_retest`, `moving_average`). They are
research subjects and samples, **not proven strategies**: the earlier
studies found no rule that passed their fixed pass rule. The recorder keeps
M1, M15 and H1 candles, so a playbook that needs H4 replays from a CSV
folder.

## Errors

| Error | Cause | What to do |
|---|---|---|
| `broker: candle mode takes orders from its playbook only` | `Market`/`Modify`/`Close` on a candle account | use a tick account for code that sends its own orders |
| `broker: no quote yet for this instrument` | an order before the first tick | feed a tick first |
| `broker: unknown instrument` | not in `TickConfig.Instruments` | add its conditions |
| `broker: invalid lots` | under the minimum, over the maximum or not a whole step | round to the lot step |
| `broker: invalid stop-loss or take-profit` | SL/TP on the wrong side of the closing price | a buy's SL below the bid, TP above; a sell's against the ask |
| `broker: not enough free margin` | margin at the current price over the free margin | smaller lots, more balance or leverage |
| `broker: market closed` | outside the instrument's trade sessions | wait for the session |
| `broker: account stopped out` | the balance is 0 after a stop-out | `sim new <account> --force` |
| `sim: account exists (use --force to replace it)` | `sim new` on an existing id | another id, or `--force` |
| `sim: no such account` | a typo, or another `--data` | `sim ls` |
| `account X already has data up to ...` | a replay starting before the account's `last` | start at or after it, or start over with `--force` |
| `account X is in tick mode` | `sim replay` into a tick account | create a candle account |
| `not enough history for N warm-up candles` / `no ... candles between` | the data does not cover the range plus the playbook's warm-up | record longer, or use a CSV folder |
| `... (recorded candles are read from <data>/market/<instrument>: run trade_harness record first, ...)` | no recorded candles in the range | run `record` for a while, or `--csv` |
| `the recorder does not store H4 candles` | a playbook timeframe the recorder lacks | `--csv` with that timeframe, or `--tf` |
| `no built-in conditions for "X"` | a non-gold instrument without a file | `--instrument-file` |

## Limits

- Candle mode cannot take outside orders (see above); tick mode has no
  playbook runner yet: running a san_backtest Strategy on ticks needs the
  fast loop (a later card), because a Strategy's `Context` only exists inside
  san_backtest.
- One instrument per candle account replay; tick accounts may hold several.
- Account currency conversion: only instruments quoted in or based on the
  account currency (as san_backtest).
- Margin is fixed at the entry price (as san_backtest); the margin level
  uses equity at the last quotes.
- Stop-out closes at the quote that breached the level; a fast market can
  fill a real stop-out worse.

## Security

Read-only toward any broker: the packages neither import the Exness client
nor name its trading methods (`TestNoTradingCalls` in `broker/sim`, and the
module-wide `TestNoExnessOrders`). Accounts are plain files under the data
dir, outside the repo; they hold no credentials.

## Testing and the proof

```powershell
go test -timeout 15m ./broker/... ./cmd/...
```

| Test | Proves |
|---|---|
| `TestCandleKnownAnswer` | hand-made candles with answers worked out by hand (a target at its level, a stop gapped through at the ask open, lots rounded down from the risk, commission both sides, final balance) give those numbers through `Run`, `Replay` (catch-up and stepwise) and the broker interface (trades, fills `open tp open sl`, account, quote, `ErrPlaybookDriven`) |
| `TestReplayEqualsRun` | a 45-day synthetic market (weekends, a hole, spread widened at rollover, sessions, commission and swap) through `probe` (market, limit and stop orders, expiry, break-even stops, time exits, two positions), `moving_average`, `big_trend`, `breakout_retest` and `dip_fade_m1`: trades, missed, equity, decisions, candles, stats, legs, params and costs identical to `Run`, catch-up and stepwise; trades.jsonl reads back identical |
| `TestReplayRealCandles` (opt-in) | `TH_CANDLES=<a san_backtest report's candles.csv>` (ask = bid + its close spread) and/or `TH_BT_CACHE=<san_backtest cache dir>` (read offline); `TH_STEPWISE=1` adds the stepwise replay |
| `TestLatencyPicksTheFirstTickAfterIt` | 300 ms default, 500 ms, none |
| `TestSlippage` | fixed + volatility part on a buy, a sell and a stop-loss; none on a take-profit |
| `TestStopFirst` | a stop hit on the tick a close request is due wins; the request leaves nothing behind |
| `TestGapThroughTheStop` | a long stopped at the gap price 1985, not its stop 1990; gross, commission, risk, R |
| `TestSpreadWidening` | a widened spread stops a long on the bid and a short on the ask; a buy fills at the wide ask |
| `TestSwapAtRollover` | no swap before 17:00 New York, x1 on Tuesday, x3 on Wednesday, long and short, booked at the close |
| `TestMarginRefusal` | refused at sending; a second order refused at its fill |
| `TestStopOut` | not at 50.3%, yes at 49.8%; the biggest loser first; negative balance protection; orders refused after |
| `TestRefusals`, `TestModifyAndClose`, `TestRestore`, `TestFeedRecordedTicks` | the error table; modify and close with latency; a saved and restored account goes on exactly as one that never stopped; recorded ticks fill on their arrival time |
| `TestNoTradingCalls` | the broker packages name no trading method and do not import the Exness client |
| `TestSimCommands` | `sim new/ls/show/replay/playbooks`: the account's trades, fills, equity and balance equal `san_backtest.Run`'s; overlapping replays, unknown playbooks, tick accounts and duplicate ids are refused; `--force` starts over |

Proof run on real XAUUSD candles (three report candle files from the
earlier research, read only, each replayed catch-up and stepwise):

| Candles | Playbook | Trades | Result |
|---|---|---|---|
| M15, 33,027 candles (2022-2026) | probe / moving_average | 2,657 / 334 | identical to Run |
| H1, 7,082 candles | probe / moving_average | 1,898 / 151 | identical to Run |
| M1, 17,854 candles | probe / moving_average | 1,430 / 143 | identical to Run |

No san_backtest on-disk cache was on this machine, so the `TH_BT_CACHE`
path is in place but has not run.
