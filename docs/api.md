# UI server API (`trade_harness serve`)

`trade_harness serve` is trade_harness's own UI server, separate from any
other tool. It serves a Connect RPC API over the files the other parts
write under the data dir, plus the web app ([ui.md](ui.md); a placeholder
page when the binary was built without `web/dist`).

It is **read-only except for one safe action**: tripping the kill switch.
No RPC resets the kill switch, writes the risk limits, sends an order,
creates or changes an account, or starts or steers an agent. Those stay
with the CLI (`risk reset`, `sim`, `chat`) and the loops.

Use it to watch the recorder, the simulated accounts, the risk engine and
the agent's sessions from a browser, and to stop new entries at once
(TripKillSwitch) when something looks wrong.

## Flow

```
 browser / curl                    trade_harness serve (127.0.0.1:7496)             <data dir>
 +-------------+  POST JSON/proto  +-----------------------------------+  reads    +-----------------------------+
 | web app     | ----------------> | Host check (loopback names only)  |           | market/<inst>/status.json,  |
 | (web/)      |  server stream    | /trade_harness.v1.<Service>/<RPC> | --------> |   ticks/, candles/, gaps    |
 |             | <---------------- |  RecorderService  recorder.Open   |           | sim/<account>/*.json(l)     |
 +-------------+  WatchStatus 2 s  |  SimService       sim.Store       |           | risk/config, state, kill,   |
                                   |  RiskService      risk.Read*      | --------> |   kill_log, decisions       |
                                   |  AgentService     agent.ReadLog   |  writes   | sessions/<id>.jsonl         |
                                   |  HarnessService   snapshot        |  (only    | claude/usage.json           |
                                   | /  -> web app (embedded)          |  risk.Trip)                             |
                                   +-----------------------------------+           +-----------------------------+
```

1. The browser (or curl) sends a Connect request: `POST
   /trade_harness.v1.<Service>/<Method>` with a JSON or binary protobuf body.
2. The Host check refuses any Host header that is not `127.0.0.1`, `::1` or
   `localhost` (unless `--allow-remote`).
3. The handler reads the files through the reader API of the package that
   writes them (`recorder.Open`, `sim.Store`, `risk.ReadState` and friends,
   `agent.ReadLog`, `claudecli.ReadUsage`), so each format is defined in
   one place.
4. `TripKillSwitch` calls `risk.Trip`, the same function the CLI and the
   engine use: `kill.json` plus a line in `kill_log.jsonl`, logged as by
   `ui`.
5. Every other path serves the web app; a path without a file and without
   an extension gets `index.html`, so the app's own routes survive a reload.

## Run it (PowerShell)

```powershell
.\build.ps1
.\bin\trade_harness.exe serve                       # http://127.0.0.1:7496/
.\bin\trade_harness.exe --data D:\th-data serve     # another data dir
.\bin\trade_harness.exe serve --addr 127.0.0.1:0    # any free port
```

You see:

```
trade_harness UI: http://127.0.0.1:7496/  (data C:\Users\<you>\AppData\Local\trade_harness, web placeholder)
Ctrl+C stops it.
```

Open the URL in a browser: the web app ([ui.md](ui.md)), or a placeholder
page that lists the services when the binary was built without `web/dist`.
Ctrl+C stops the server; open streams end at once.

Call an RPC from PowerShell:

```powershell
Invoke-RestMethod -Method Post -ContentType application/json -Body '{}' `
  http://127.0.0.1:7496/trade_harness.v1.SimService/ListAccounts
Invoke-RestMethod -Method Post -ContentType application/json -Body '{"reason":"spike on NFP"}' `
  http://127.0.0.1:7496/trade_harness.v1.RiskService/TripKillSwitch
```

or with curl: `curl -X POST http://127.0.0.1:7496/trade_harness.v1.RiskService/GetState -H "Content-Type: application/json" -d "{}"`.

### Flags

| Flag | Default | What |
|---|---|---|
| `--addr` | `127.0.0.1:7496` | listen address; a loopback host unless `--allow-remote` (`localhost` binds 127.0.0.1) |
| `--port-tries` | `10` | when the port is taken, try this many ports after it (7497, 7498, ...) and print which one was used; `0` = fail instead |
| `--allow-remote` | off | allow a non-loopback address and any Host header (see Security) |
| `--web <dir>` | embedded | serve the web app from a folder (web development); it must hold `index.html` |
| `--max-calls-per-day` | `300` | the Claude call cap shown next to today's count; give `chat` the same value |
| `--data` (global) | `%LOCALAPPDATA%\trade_harness` | the data dir |

### Port

The default port is **7496**. `serve` checks it is free by binding it; if
another program holds it, it takes the next free port up to 7506 and says
so (`port 7496 is taken; using 7497 instead`). Find the holder with
`netstat -ano | findstr :7496`.

## Wire format

- Connect protocol (connect-go) over HTTP/1.1 and cleartext HTTP/2, so
  Connect, gRPC and gRPC-Web clients all work. Browsers use Connect JSON or
  binary over `fetch`.
- JSON field names are lowerCamelCase (`pageSize`, `startBalance`).
  Fields at their zero value are **left out** (proto3 JSON): a missing
  `found` is false, a missing `trades` is 0, an empty response is `{}`.
  64-bit integers (`positionId`, `durationMs`, `inputTokens`) are JSON
  strings. Times are RFC 3339 UTC strings.
- Lists are **newest first** and paged: `pageSize` (default 50, at most
  500) and `pageToken` (the previous page's `nextPageToken`; empty on the
  last page). `total` counts every item that matches.
- Request bodies are limited to 1 MiB.

## Services

Protos: `protos/trade_harness/v1/*.proto` (package `trade_harness.v1`),
Go code in `gen/trade_harness/v1` (`trade_harnessv1connect` has the
clients and handlers).

### HarnessService

| RPC | Request | Returns |
|---|---|---|
| `GetInfo` | `{}` | `version`, `started`, `dataDir`, `remote`, `web` (`placeholder`, `embedded`, `dir`) |
| `WatchStatus` (server stream) | `instrument` (default XAUUSDm), `intervalMs` (default 2000, kept within 1000-60000) | a snapshot at once, then one per interval: `recorder` (as GetStatus), `risk` (state.json), `kill` (kill.json read now), `callsToday`, `maxCallsPerDay`, `errors` |

**The stream.** WatchStatus is the only stream. It is server-streaming
only, since browsers cannot stream a request body. It sends a snapshot at
once and then one every interval, which also serves as the heartbeat: a
client that has seen nothing for two intervals should reconnect. A file
that cannot be read (a broken `state.json`) is named in `errors` and the
other parts are still filled, so the stream does not end. It ends when the
client goes or the server stops. With curl it needs the Connect stream
envelope (5-byte prefix); the web app's Connect client does that itself.

### RecorderService

Reads `<data>/market/<instrument>/` (docs/recorder.md). `instrument` empty
means `XAUUSDm`; names are letters, digits, `.`, `_`, `-`.

| RPC | Request | Returns |
|---|---|---|
| `ListInstruments` | `{}` | instruments with a folder under `market/` |
| `GetStatus` | `instrument` | `found` (false: no status.json yet), `status` (every status.json field), `stale` (says running but not rewritten for 30 s: the recorder is probably gone), `ageMs` |
| `ListGaps` | `instrument`, optional `from`/`to` (gaps overlapping), paging | `gaps` newest first, `nextPageToken`, `total` |
| `LastTicks` | `instrument`, `n` (default 100, max 5000), optional `before` (arrival, exclusive; default now) | the newest `n` ticks, **oldest first**; looks back at most 10 UTC days |
| `Candles` | `instrument`, `timeframe` (default M15; M1, M15, H1 stored by default), `n` (default 200, max 5000), optional `before` | the newest `n` stored candles, **oldest first**, bid and ask; looks back at most 24 months |

### SimService

Reads `<data>/sim/<account>/` (docs/broker.md).

| RPC | Request | Returns |
|---|---|---|
| `ListAccounts` | `{}` | every account.json summary, by id |
| `GetAccount` | `id` | `account`, and for tick accounts `positions` (with `closing`), pending `orders`, last `quotes`; `runs` (each replay) |
| `ListTrades` | `id`, paging | closed trades newest first |
| `EquityCurve` | `id`, `maxPoints` (default 500, max 5000) | equity points oldest first, thinned evenly (first and last kept), `total` before thinning |

A candle-mode replay closes everything at its end, so candle accounts
have no open positions.

### RiskService

Reads `<data>/risk/` (docs/risk.md).

| RPC | Request | Returns |
|---|---|---|
| `GetConfig` | `{}` | the limits in force (config.json over the defaults) and `fromFile` |
| `GetState` | `killLog` (default 20, max 500) | `state` (state.json; `found` false before the first check), `kill` (kill.json now), `killLog` newest first |
| `ListDecisions` | `filter` (`DECISION_FILTER_ALLOWED`, `DECISION_FILTER_REFUSED`, or unset = all), `kind` (`open`, `modify`, `close`), `rule` (a reason code such as `kill_switch`), paging | decisions newest first; main fields typed (track, playbook, side, lots, sl, tp, bid/ask, equity, day loss) and `json` = the whole line |
| `TripKillSwitch` | `reason` (1-500 characters, trimmed) | `kill` after the trip, `alreadyTripped` |

**TripKillSwitch** is the only write. Every new entry is then refused
until a human runs `trade_harness risk reset` (typed `RESET`). A switch
already tripped keeps its first reason; the new trip is still logged.
There is deliberately no reset RPC and no RPC that writes `config.json`:
asking for one (`/trade_harness.v1.RiskService/ResetKillSwitch`) is a 404.

### AgentService

Reads `<data>/sessions/<id>.jsonl` and `<data>/claude/usage.json`
(docs/agent.md).

| RPC | Request | Returns |
|---|---|---|
| `ListSessions` | paging | sessions newest first: `started`, `updated`, `events`, `turns`, `questions`, `errors`, `firstQuestion` (200 characters), `usage` (model events summed) |
| `GetSession` | `id` | `summary` and every event in order: `time`, `turn`, `kind` (user, model, tool_call, tool_result, final, error), `payloadJson`, `usage` |
| `GetUsage` | `{}` | `day`, `callsToday` (usage.json) against `maxCallsPerDay`, `cooldownUntil`/`lastLimit` while backing off after a rate limit, `logged` (today's model events across sessions: calls, tokens, cost, duration), `avgDurationMs`, `maxDurationMs` |

usage.json stores the count, not the cap: `maxCallsPerDay` is the value
`serve` was started with (`--max-calls-per-day`, default 300 as in `chat`).

## Errors

Errors are Connect errors: HTTP status plus `{"code": "...", "message": "..."}`.

| Code (HTTP) | When | What to do |
|---|---|---|
| `invalid_argument` (400) | a bad instrument name, timeframe, account or session id, a `pageToken` that was not a `nextPageToken`, an empty or too long trip reason | fix the request |
| `not_found` (404) | no such account or session | list first (`ListAccounts`, `ListSessions`) |
| `failed_precondition` (400) | `GetConfig` on a broken `config.json` (the engine refuses it too) | fix the file; `trade_harness risk show` names the field |
| `internal` (500) | a file could not be read (permissions, a broken JSON file) | the message names the file |
| HTTP 403 `host not allowed` | the Host header is not a loopback name | open `http://127.0.0.1:<port>/`, not another host name |
| HTTP 404 | no such RPC (e.g. any reset) | there is none; use the CLI |
| HTTP 415 | content type not `application/json`, `application/proto` or a Connect/gRPC type | send `Content-Type: application/json` |
| `refusing a non-loopback address` (serve) | `--addr 0.0.0.0:...`, `:7496` or a LAN IP | use `127.0.0.1`, or `--allow-remote` knowingly |
| `no free port from 7496 to 7506` (serve) | all those ports are taken | `--addr 127.0.0.1:0`, or stop the holder |
| `--web <dir>: no index.html there` (serve) | the folder is not a built app | build the app or drop `--web` |

## Security

- **Loopback only by default.** `serve` refuses any non-loopback address
  (an empty host, `0.0.0.0`, a LAN IP, a host name) unless `--allow-remote`
  is given, and nothing binds every interface by accident, so Windows
  shows no firewall prompt.
- **No login.** Anyone who can reach the port can read the accounts,
  decisions and session logs (which hold the model's prompts and answers)
  and trip the kill switch. On loopback that is the local user. With
  `--allow-remote` it is everyone on the network: only use it on a trusted
  network or behind your own authenticating proxy or SSH tunnel; prefer
  `ssh -L 7496:127.0.0.1:7496 <host>` and keep the server on loopback.
- **DNS rebinding.** Requests whose Host header is not `127.0.0.1`, `::1`
  or `localhost` get 403, so a web page on another site that points its
  name at 127.0.0.1 cannot reach the API. `--allow-remote` turns this check
  off.
- **Cross-site requests.** No CORS headers are sent, and Connect accepts
  only JSON or protobuf content types, so a foreign page can neither read
  responses nor send a simple form POST that reaches an RPC.
- **What the one write can do.** Tripping only stops new entries; it never
  closes positions and cannot be undone from the API. That is why it is
  the only write: the worst a stray request can do is stop trading.
- The data dir path is shown by GetInfo; nothing else from the machine
  is exposed, and no credentials are read.

## Web app

`web/` holds the files served at `/`. A normal build embeds
`web/placeholder/` (a page listing the services). `npm run build` builds the app
into `web/dist/` (git-ignored); `build.ps1`/`build.sh` then build with
`-tags webdist`, which embeds `web/dist/` instead. Without `web/dist` the
tag is not set and the Go build never breaks. During web development run
`serve --web web/dist` (or point a dev server's proxy at the API).

## Regenerate the Go code

The protos are compiled with buf and local plugins only (no BSR login),
the same stack as the other tools in the monorepo:

```powershell
go install google.golang.org/protobuf/cmd/protoc-gen-go@latest
go install connectrpc.com/connect/cmd/protoc-gen-connect-go@latest
# buf: https://buf.build/docs/installation (scoop install buf)
buf lint
buf generate          # writes gen/trade_harness/v1/...
go build ./...
```

`~/go/bin` must be on PATH so buf finds the plugins. The same `buf
generate` also writes the web app's TypeScript client (`web/src/gen`) with
`protoc-gen-es` from `web/node_modules/.bin`, which must be on PATH too
(run `npm ci` in `web/` first; see [ui.md](ui.md)). Commit the generated
files with the protos.

Adding an RPC: write it in the proto, `buf generate`, implement it on the
service in `server/`, add a test, and add its name to the list in
`TestOnlyWriteIsTrip` (it fails on any new RPC until the list is updated,
and on any RPC whose name sounds like a write).

## Limits

- Each call reads files; nothing is cached. `ListDecisions` and
  `ListTrades` read their whole JSONL file per call, which is fine for
  tens of thousands of lines; a very long history would want an index.
- `LastTicks` looks back 10 days and `Candles` 24 months.
- The usage cap shown is the server's flag, not what a running `chat` was
  given.
- WatchStatus polls the files every interval; it is not a file watcher.

## Testing

| Test | What it proves |
|---|---|
| `server/TestRecorderService` | every Recorder RPC on recorder files read back with `recorder.Open`; paging, `from`, ticks across day files, candles across month files, bad names |
| `server/TestSimService` | accounts made with `sim.Store`: list, tick positions/orders/quotes, runs, trade pages (50+50+20, newest first), equity thinning, not found and bad ids |
| `server/TestRiskReads` | defaults and a config file, a broken config, state, decision filters (allowed, refused, kind, rule) with paging |
| `server/TestTripKillSwitch` | kill.json and a `ui` line in kill_log.jsonl; a second trip keeps the first reason; empty and too long reasons write nothing |
| `server/TestOnlyWriteIsTrip` | the exact RPC list; no RPC name sounds like a write; every read RPC leaves the data dir byte for byte unchanged; reset/config paths are 404; the switch stays tripped |
| `server/TestNoWritesInSource` | the server's source never names file writes, kill-switch resets, a broker or the Exness client |
| `server/TestAgentService` | session list and paging, summaries, events, usage today against the cap |
| `server/TestWatchStatus` | the stream sends at once and per interval, sees a trip, reports a broken file in `errors` |
| `server/TestHTTP` | Connect JSON, a text/plain trip refused, the Host check, the placeholder page and app routes |
| `server/TestListen`, `TestServeStops` | non-loopback refused, a taken port moves on, shutdown with an open stream |
| `cmd/TestServe`, `TestServeRefuses` | the command end to end, and its refusals |

Run `go test ./server/ ./cmd/...`. Tests listen on 127.0.0.1 only.
