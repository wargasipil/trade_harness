# Recorder

`trade_harness record` saves the live market of Exness instruments
(XAUUSDm by default) to files: every tick with the time it **arrived** on
this computer, closed M1/M15/H1 candles with bid and ask, and every hole in
the data. Later phases replay these files without lookahead, and the
SimBroker fills on the real ticks.

It is **read-only** toward Exness: it reads instrument conditions and
candles and subscribes to ticks. It never trades (a test fails if the
package names one of the client's trading methods).

Use it whenever you want a dataset that grows on its own: run it on a
machine that stays on (a Linux server is fine, see below) and let later
phases read the folder.

## Flow

```
            Exness Trader API (REST + WebSocket, read-only)
              |                 |                     |
   GET instrument      GET candles (bid+ask)    wss .../ws/ticks
   conditions          after each close,        subscribe ticks
   (trade sessions)    backfill on start        reconnect w/ backoff
              |                 |                     |
              v                 v                     v
        +----------------------------------------------------+
        | recorder.Recorder                                  |
        |  Hours (market open?)   candle loop   stream loop  |
        |                \            |            |         |
        |                 gap rules   |       arrival = our  |
        |                      \      |       clock (UTC ms) |
        |   house loop: flush+fsync 1 s, day rollover, status|
        +----------------------------------------------------+
              |            |             |              |
              v            v             v              v
   ticks/YYYY-MM-DD   candles/<TF>/   gaps.jsonl    status.json
   .jsonl (+ .gz)     YYYY-MM.csv                   (every 2 s)
              \            |             /
               +-- recorder.Open(dir): Ticks / Candles / Gaps iterators
                   (later phases: SimBroker, replay, UI)
```

1. On start it reads each instrument's trade sessions, compresses tick days
   an earlier run left uncompressed, and finds the last stored tick and
   candle per timeframe.
2. The **stream loop** dials the ticks WebSocket, subscribes, and writes
   each tick to the day file. On any error (or silence, see `--stale`) it
   waits (1 s doubling to 60 s, with jitter) and dials again. san_exness
   streams do not reconnect by themselves, so the recorder does.
3. The **candle loop** backfills every timeframe from the last stored
   candle (or `--backfill` back when none is stored), then fetches each
   candle 5 s after it closes while the market is open. A fetch that
   fails is retried at the next minute; nothing is skipped, because each
   fetch starts after the last stored candle.
4. The **house loop** flushes and fsyncs the tick files every second,
   closes and gzips a day at the UTC day change (even with no tick), and
   rewrites `status.json` every 2 s.
5. Ctrl+C: flush, fsync, close, wait for running compressions, write a last
   status with `"running": false`.

## Run it (PowerShell)

Credentials come only from environment variables (the names san_exness's
own CLI uses). Don't put the private key on the command line.

```powershell
$env:EXN_API_KEY = "<key id>"
$env:EXN_PRIVATE_KEY_FILE = "$HOME\.exness\key.pem"   # or $env:EXN_PRIVATE_KEY
$env:EXN_ACCOUNT_ID = "<account id>"
$env:EXN_DISCOVERY_BASE_URL = "https://<gateway host>" # or $env:EXN_API_BASE_URL

.\build.ps1
.\bin\trade_harness.exe record                       # XAUUSDm, until Ctrl+C
.\bin\trade_harness.exe record -i XAUUSDm -i EURUSDm # more instruments
.\bin\trade_harness.exe record status                # print status.json
```

What you should see on stderr:

```
2026/12/28 10:00:00 recording [XAUUSDm] into C:\...\trade_harness\market (Ctrl+C to stop)
2026/12/28 10:00:01 recorder: XAUUSDm M1: 10080 candles stored
2026/12/28 10:00:01 recorder: ticks stream connected ([XAUUSDm])
```

The Exness Trader API needs a fully verified account, and standard MT5
accounts cannot connect (see san_exness's docs).

### Flags

| Flag | Default | What |
|---|---|---|
| `--data` (root flag) | `%LOCALAPPDATA%\trade_harness`, `~/.local/share/trade_harness` | data dir; files go under `<data>/market/` |
| `-i`, `--instrument` | `XAUUSDm` | Exness instrument name; repeat for more |
| `--quiet` | `60s` | open-market silence between two ticks that counts as a `no_ticks` gap |
| `--stale` | `90s` | no message for this long while the market is open: the stream is dialled again (`stale` gap) |
| `--backfill` | `168h` | how far back candles are fetched when none are stored |
| `--api-key`, `--private-key-file`, `--account`, `--gateway`, `--access-point` | from `EXN_*` | Exness connection |

Run **one** recorder per data dir: two would write the same files.

## Files

All under `<data>/market/<instrument>/`. Times are UTC.

### `ticks/YYYY-MM-DD.jsonl`

One JSON object per line, in arrival order. The day is the UTC day of the
**arrival** time, so each file only grows at the end.

```json
{"time":"2026-12-28T10:00:29.9Z","arrival":"2026-12-28T10:00:30.123Z","bid":2650.1,"ask":2650.35}
```

| Field | What |
|---|---|
| `time` | the broker's timestamp of the tick |
| `arrival` | when this computer received it, UTC, millisecond precision. Replays order and filter by this, never by `time` |
| `bid`, `ask` | prices as Exness sent them |

At the UTC day change the finished day becomes `YYYY-MM-DD.jsonl.gz`
(gzip of the same lines): written to `.gz.tmp`, fsynced, renamed, then
the `.jsonl` is removed. If both exist (a crash in between), the `.gz` is
complete and wins; the next start finishes the job.

The live day is flushed and fsynced every second, so a crash loses at most
the last second. A torn last line is skipped by readers and cut before the
next append.

Size: gold sends a few ticks a second while busy, about 100 bytes each, so
a day is roughly 10-40 MB plain and a fifth of that gzipped.

### `candles/<TF>/YYYY-MM.csv`

One file per month per timeframe (`M1`, `M15`, `H1`), closed candles only,
oldest first, never twice:

```
time,bid_open,bid_high,bid_low,bid_close,ask_open,ask_high,ask_low,ask_close,volume
2026-12-28T09:59:00Z,2650.1,2650.6,2649.9,2650.3,2650.3,2650.8,2650.1,2650.5,123
```

`time` is the open time. `volume` is what Exness gives (0 when it gives
none). A candle that came back with plain OHLC instead of bid/ask sides is
stored as the bid side with a zero ask.

### `gaps.jsonl`

One line per hole while the market was open, written when it ends:

```json
{"instrument":"XAUUSDm","start":"2026-12-29T10:00:01Z","end":"2026-12-29T10:00:05Z","seconds":4,"open_seconds":4,"reason":"disconnected","detail":"failed to get reader: ..."}
```

`seconds` is end - start; `open_seconds` is the part of it the market was
open (from the trade sessions). Use `open_seconds` to judge data loss.

### `status.json`

Rewritten every 2 s (temp file + rename) and once at a clean stop. TH5's UI
reads it. On Windows a read can fail for a moment while the file is being
replaced: retry after a short pause.

```json
{
  "instrument": "XAUUSDm",
  "updated": "2026-12-28T10:00:32Z",
  "started": "2026-12-28T09:58:00Z",
  "pid": 1234,
  "running": true,
  "connected": true,
  "connected_since": "2026-12-28T09:58:01Z",
  "market_open": true,
  "hours_known": true,
  "last_tick": {"time": "...", "arrival": "...", "bid": 2650.1, "ask": 2650.35},
  "day": "2026-12-28",
  "ticks_today": 18234,
  "gaps_today": 1,
  "last_candle": {"H1": "2026-12-28T09:00:00Z", "M15": "2026-12-28T09:45:00Z", "M1": "2026-12-28T09:59:00Z"},
  "open_gap": {"start": "...", "end": "<now>", "reason": "disconnected", "...": "..."},
  "last_error": "ticks stream: ...",
  "last_error_at": "2026-12-28T09:30:00Z"
}
```

| Field | What |
|---|---|
| `updated` | when this status was written. `running: true` with an old `updated` means the recorder died without a clean exit (`record status` warns after 30 s) |
| `started`, `pid` | this run |
| `running` | false in the last status of a clean stop |
| `connected`, `connected_since` | the ticks stream is up, since when |
| `market_open` | open now by the trade sessions |
| `hours_known`, `hours_note` | false when the sessions could not be read (the market then counts as always open, so gaps may be over-reported); the note says why |
| `last_tick` | the newest stored tick |
| `day`, `ticks_today`, `gaps_today` | counts for that UTC day |
| `last_candle` | open time of the newest stored candle per timeframe |
| `open_gap` | the hole going on now, if any (end = now) |
| `last_error`, `last_error_at` | the latest error (stream, candles, files), kept until a newer one |

## Gap rules

A gap is a hole in the ticks **while the market was open**. The trade
sessions come from `GET .../instruments/<name>/conditions` and are read
with san_backtest's `FromExness`, so the weekend and the daily break are
closed time and never a gap.

| Reason | Start | End | Written when |
|---|---|---|---|
| `disconnected` | the moment the stream failed (or a dial failed) | the first tick after the reconnect | any of it fell in open market |
| `stale` | the last message (the stream went silent for `--stale` while open and is dialled again) | the first tick after | any of it fell in open market |
| `no_ticks` | a tick | the next tick, stream up all along | its open part is longer than `--quiet` |
| `recorder_down` | the last stored tick of an earlier run | the first tick of this run | its open part is longer than `--quiet` |

- One hole has one reason: the first one wins (a stale stream that then
  fails to dial stays `stale`).
- A hole still open at shutdown is not written. The next start writes it
  as `recorder_down` from the last stored tick, which covers it.
- No tick ever arrived (fresh data dir) means there's nothing to measure a
  hole from, so nothing is written before the first tick.
- When every market is closed, a silent stream is dialled again at the
  next opening, without a gap and without backoff.

## Reader API

```go
store := recorder.Open(dataDir) // the same dir as --data

for t, err := range store.Ticks("XAUUSDm", from, to) { // arrival in [from, to)
    if err != nil { return err }
    _ = t.Arrival; _ = t.Time; _ = t.Bid; _ = t.Ask
}
for c, err := range store.Candles("XAUUSDm", recorder.M1, from, to) { // open time in [from, to)
    _ = c.Bid.Close; _ = c.Ask.Close
}
for g, err := range store.Gaps("XAUUSDm", from, to) { // gaps overlapping [from, to)
    _ = g.Reason
}
st, err := store.Status("XAUUSDm")
```

- `Ticks` reads `.jsonl.gz` and `.jsonl` days alike, in arrival order, and
  is safe while the recorder runs (the live day is read up to its last
  complete line).
- Iterators stop early when the loop breaks; a read error is yielded once
  and ends the sequence.
- `recorder.Hours` (`HoursFrom(cond)`) answers `Open(t)`,
  `OpenDuration(from, to)` and `NextOpen(t)` for other phases.

## Running it on a Linux server (systemd user service)

The linux/amd64 binary is `bin/trade_harness` (built by `build.sh` /
`build.ps1`). Example for a server reached as `office-pdc`:

```bash
scp bin/trade_harness office-pdc:~/bin/trade_harness
ssh office-pdc
mkdir -p ~/.config/trade_harness ~/.config/systemd/user
chmod 700 ~/.config/trade_harness
# credentials, readable by you only
cat > ~/.config/trade_harness/exness.env <<'EOF'
EXN_API_KEY=<key id>
EXN_PRIVATE_KEY_FILE=/home/<user>/.config/trade_harness/key.pem
EXN_ACCOUNT_ID=<account id>
EXN_DISCOVERY_BASE_URL=https://<gateway host>
EOF
chmod 600 ~/.config/trade_harness/exness.env ~/.config/trade_harness/key.pem
```

`~/.config/systemd/user/trade_harness-record.service`:

```ini
[Unit]
Description=trade_harness market recorder
After=network-online.target

[Service]
EnvironmentFile=%h/.config/trade_harness/exness.env
ExecStart=%h/bin/trade_harness record -i XAUUSDm
Restart=always
RestartSec=10
# Ctrl+C equivalent: the recorder flushes and writes its last status
KillSignal=SIGINT
TimeoutStopSec=30

[Install]
WantedBy=default.target
```

`EnvironmentFile` does not expand `%h`, so the key file's path in it is
written out in full.

```bash
systemctl --user daemon-reload
systemctl --user enable --now trade_harness-record
loginctl enable-linger "$USER"          # keep it running after logout
journalctl --user -u trade_harness-record -f
~/bin/trade_harness record status
```

Data lands in `~/.local/share/trade_harness/market/`. Copy it to another
machine with `rsync -a office-pdc:.local/share/trade_harness/market/ <dir>`
(finished days are gzip and never change again).

## Errors

| Error / sign | Cause | What to do |
|---|---|---|
| `Exness credentials missing: set EXN_API_KEY, ...` | an `EXN_*` variable is not set | set all four (see above) |
| `exness: invalid config: a gateway or an access point is needed` | neither `EXN_DISCOVERY_BASE_URL` nor `EXN_API_BASE_URL` | set one |
| `last_error` `... 401 ...`, the stream redials forever | wrong key, or the account cannot use the Trader API (standard MT5 accounts cannot) | check the key in Key Management; the account must be fully verified |
| `last_error` `ticks stream: exness: stream command ticks-N: ...` | Exness refused the subscription (unknown instrument name) | use the Exness name (`XAUUSDm` on a Standard account) |
| `hours_known: false` | the conditions call failed or had no sessions | the recorder retries on each reconnect; until then gaps may include closed time |
| `last_error` `candles ... from ...` | a candles call failed (rate limit, network) | nothing: the next minute retries from the last stored candle |
| `record status` warns "status not updated" | the recorder died (crash, kill -9, power) | start it again; the hole is written as `recorder_down` |
| `nothing recorded under ... yet` | `record status` on an empty data dir | run `record` first, or pass the right `--data` |
| `trade_harness: recorder: <instrument>: ...` at start | the data dir is not writable | check `--data` and its permissions |

## Limits

- Ticks are only as good as Exness's stream: there is no replay after a
  drop, so the hole stays a hole (and is written to `gaps.jsonl`).
- Arrival time is this computer's clock. Keep it synced (NTP); a clock
  that jumps back breaks the arrival order.
- Candles are stored for S1 to H4 timeframes (they start on UTC multiples);
  the CLI stores M1, M15 and H1.
- One recorder per data dir; there's no lock file.
- `--backfill` asks for history in chunks of 1000 candles; Exness's own
  history limits apply (see `san_exness limits`).
- Headlines and the news calendar are not recorded yet (a later phase).

## Security

- Read-only: only `GET` calls and a ticks subscription. The package test
  `TestNoTradingCalls` and the module-wide `TestNoExnessOrders` fail if a
  trading method name appears in the source.
- Credentials only from environment variables or a key file; the private
  key is never a flag value and is never logged.
- No server is opened; files are written with mode 0644 under the data dir.

## Testing

```powershell
go test -timeout 15m ./recorder/ ./cmd/...
```

The tests run a fake Exness Access Point (`recorder/fake_test.go`): TLS
REST for conditions and candles plus the ticks WebSocket with Exness's
subprotocol, driven through the real san_exness client. They cover ticks
with arrival time, reconnect after a drop (a `disconnected` gap), no gap
over the weekend or the daily break, day rollover with gzip, the reader
across a `.gz` day and the live day, candle backfill without duplicates
(and with a torn last line), `recorder_down`, `status.json`, and that only
`GET` requests were sent.

A live test reads the real market for 45 s into a temp dir. It only reads,
and it is skipped unless `TH_LIVE=1` and the `EXN_*` variables are set:

```powershell
$env:TH_LIVE = "1"
go test -run TestLive -v -timeout 5m ./recorder/
```
