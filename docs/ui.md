# Web UI (`web/`)

trade_harness's own local web UI: four pages that watch the recorder, the
simulated accounts, the risk engine and the agent. It is served by
`trade_harness serve` on 127.0.0.1 and talks to the Connect API described in
[api.md](api.md). It is **read-only except one button**: Trip kill switch.

Use it to see at a glance whether the recorder is connected, how the
simulated accounts are doing, why the risk engine refused something, what
the model did in a session, and to stop new entries at once when something
looks wrong.

## Flow

```
 browser (127.0.0.1:7496)                         trade_harness serve
 +--------------------------------------+         +---------------------------------+
 | App: one WatchStatus stream ---------|-------->| HarnessService.WatchStatus      |
 |   (recorder status, kill switch,     |<--------|  snapshot now, then every 2 s   |
 |    risk state, calls today)          |         |                                 |
 | Pages poll the rest every 5-15 s ----|-------->| Recorder / Sim / Risk / Agent   |
 |   (gaps, candles, trades, ...)       |         |  services (read the data dir)   |
 | Trip kill switch (dialog + reason) --|-------->| RiskService.TripKillSwitch      |
 +--------------------------------------+         |  (the only write: risk.Trip)    |
                                                  | /  -> web/dist (embedded)       |
                                                  +---------------------------------+
```

1. `serve` embeds `web/dist` (built by `npm run build`) and serves it at `/`.
   Every path without a file gets `index.html`, so `/sim/A` survives a
   reload.
2. The app opens one `WatchStatus` stream. When nothing arrives for 5 s, or
   the stream ends, it reconnects every 2 s and shows a red bar: "No answer
   from trade_harness serve".
3. Each page reads its own lists with unary Connect calls and refreshes them
   quietly; a load you start (opening a page, a filter) shows skeletons.
4. Trip kill switch sends `TripKillSwitch` with your reason. The banner turns
   red within 2 s (the stream). Reset is CLI-only.

## Pages

| Page | Path | What it shows | Live |
|---|---|---|---|
| Recorder | `/` or `/recorder` | connection badge (green Connected; red Disconnected / Recorder stopped / Recorder gone; grey No recording), last tick bid / ask with spread and age, ticks today, gaps today; connection facts (started, PID, connected since, market open, newest candles); the last error; the last 90 M1 candles (bid); today's gaps table | status from the stream (default instrument) or polled every 2 s; candles and gaps every 15 s |
| Sim accounts | `/sim` | every account: mode, balance, equity, open P/L, open positions, trades, net profit, market time seen; a row opens the account | every 5 s |
| Account | `/sim/<id>` | balance, equity, open P/L, net profit (and % of start), closed trades; the equity and balance curve; open positions (tick accounts); pending orders; every closed trade (pages of 40, sortable, searchable; the newest 5,000); the replays that fed it | account every 5 s; curve and trades every 15 s |
| Risk | `/risk` | the kill switch: a large red banner when tripped (reason, who, when, the reset command), else Trip kill switch; today's loss against the max (bar), day start equity, entries today, session counters; the kill log; the account-wide limits and the per-track limits; every decision with All / Allowed / Refused chips (a row opens the logged line) | kill switch and today's state from the stream; state every 5 s; decisions every 10 s |
| Agent | `/agent` | today's model calls against the daily cap (bar), a rate-limit backoff if one is on, logged tokens, cost and call time; every session (started, first question, questions, turns, calls, cost, errors) | calls from the stream; usage and sessions every 10 s |
| Session | `/agent/<id>` | the transcript in order: You, Model (text or the tools it asks for), Tool call / Tool result (JSON), Answer (green), Error (red), with tokens, time and cost per model call | every 5 s |

While the kill switch is tripped, the Risk item in the sidebar carries a red
**KILL** badge on every page.

The UI text is English. The kit's theme switch (light, dark, system) sits in
the top bar.

## Run it (PowerShell)

```powershell
.\build.ps1                                   # vet, Go tests, web tests + build, then the binary
.\bin\trade_harness.exe serve                 # http://127.0.0.1:7496/
```

You see:

```
trade_harness UI: http://127.0.0.1:7496/  (data C:\Users\<you>\AppData\Local\trade_harness, web embedded)
Ctrl+C stops it.
```

Open http://127.0.0.1:7496/. The Recorder page opens. With nothing recorded
yet it says "No recording yet ... Run `trade_harness record`"; the other
pages say what to run in the same way. `web placeholder` instead of
`web embedded` means the binary was built without `web/dist` (npm was
missing or `SKIP_WEB=1`): run `npm ci` and `npm run build` in `web/`, then
build again.

Another data dir or port:

```powershell
.\bin\trade_harness.exe --data D:\th-data serve
.\bin\trade_harness.exe serve --addr 127.0.0.1:7500
```

## Develop

Needs Node 24 (npm). From `web/`:

```powershell
npm ci                 # once
npx tsc                # typecheck
npm test               # unit tests of the logic modules (node --test)
npm run build          # web/dist
npm run e2e            # headless Chrome against a throwaway data dir (below)
```

Dev server with hot reload (Vite on 127.0.0.1:5196, the API passed on to a
running `serve`):

```powershell
.\bin\trade_harness.exe serve                 # terminal 1: the API on 7496
cd web; npm run dev                           # terminal 2: http://127.0.0.1:5196/
```

`THS_API=http://127.0.0.1:7500` points the dev server at another `serve`.
Instead of Vite, `serve --web web/dist` serves a fresh `npm run build`
without rebuilding the Go binary.

### Regenerate the TypeScript client

The client in `web/src/gen` comes from the same protos as the Go code, with
`protoc-gen-es` from `web/node_modules/.bin` (an entry in `buf.gen.yaml`).
From the repo root:

```powershell
cd web; npm ci; cd ..
$env:PATH = "$PWD\web\node_modules\.bin;$env:USERPROFILE\go\bin;$env:PATH"
buf generate          # gen/ (Go) and web/src/gen (TypeScript)
```

Commit the generated files with the protos.

### Code layout

| Path | What |
|---|---|
| `web/src/main.tsx`, `App.tsx` | SanProvider, the status stream and the page for the route |
| `web/src/frame/` | `AppFrame` (the kit's AppShell with the menu tree), the app icon, the KILL badge, the offline bar |
| `web/src/api/client.ts` | the five Connect clients |
| `web/src/status/` | the WatchStatus stream hook and its context |
| `web/src/lib/*.ts` | logic without React (routes, formatting, chart geometry, transcript entries, risk views, paging) with `lib.test.ts`; small hooks (`useLoad`, `useRoute`, `useNow`, `useWidth`) |
| `web/src/components/` | parts used by several pages: `Section`, `NothingYet`, `Pnl`, `AppLink`, `charts/CandleChart`, `charts/LineChart`, `charts/ChartAxis` |
| `web/src/pages/<page>/` | one folder per page: the page, its `parts/` and column definitions |
| `web/src/gen/` | generated protobuf-es code (do not edit) |
| `web/e2e/` | `run.mjs` (the end-to-end check), `seed.mjs` (data through the CLI), `recorder_fixture.mjs` (the recorder's files) |

Rules the code follows: one component per file, a component's parts in
`parts/`, logic in `.ts` modules, source files under 400 lines (a warning
above 250), no two file names that differ only by case, no prettier.

## End-to-end check

`npm run e2e` (after `build.sh`, or with `TH_EXE` pointing at a binary built
with `-tags webdist`):

1. Makes a throwaway data dir with the real CLI: `sim new A`, `sim replay A
   -p moving_average` on a generated M15 CSV, `sim new T --mode tick`, five
   `risk check` dry runs (allowed and refused) against hand-written
   permission files, and one `chat -p` (a real Claude Code call;
   `E2E_CHAT=0` skips it). The recorder's files and `risk/state.json` are
   written by hand in their documented formats, because recording needs live
   Exness keys and no loop writes the state yet.
2. Starts `serve` on 127.0.0.1:7597 (and an empty data dir on 7598).
3. Opens every page in headless Chrome at 1440 x 900, checks what it shows,
   trips the kill switch through the dialog (an empty reason is refused
   first), checks `kill.json` says `by: ui` and that a `risk check` is now
   refused, then shoots 1024 wide, dark mode, the four empty states and the
   offline bar after stopping the server.

Screenshots go to `SHOTS` (default `<temp>/trade_harness_shots`). `KEEP=1`
keeps the data dir; `CHROME` picks the browser.

## Errors

| What you see | Cause | What to do |
|---|---|---|
| Red bar "No answer from trade_harness serve" | the server stopped or restarted | start `trade_harness serve` again; the page reconnects by itself |
| Error toast "Could not load ..." with Try again | one RPC failed (a broken file, a bad id) | the toast names the error; fix the file (`trade_harness risk show` / `sim show` name the field) and press Try again |
| "No recording yet ..." | no `status.json` for the instrument on this data dir | run `trade_harness record` (needs the `EXN_*` variables), or open the right `--data` |
| "Recorder gone" (red) | `status.json` says running but is older than 30 s | the recorder process died; start it again |
| "No account X" | the account id is not in `sim/` | pick one from Sim accounts (`trade_harness sim ls`) |
| "Could not trip the kill switch" | the server could not write `kill.json` | trip it from the CLI: `trade_harness risk kill --reason "..."` |
| HTTP 403 `host not allowed` | the page was opened through a host name other than 127.0.0.1 / localhost | open `http://127.0.0.1:<port>/` |
| The placeholder page instead of the app | the binary was built without `web/dist` | `npm ci; npm run build` in `web/`, then `build.ps1` |
| `npm run dev`: port 5196 in use | another dev server runs | stop it, or change `server.port` in `vite.config.ts` |

## Limits

- Lists are read in full up to a cap (trades 5,000, decisions 2,000,
  sessions 1,000, newest first) and paged in the browser; the page says
  when only the newest are shown.
- Only the default instrument's recorder status comes from the stream;
  another instrument is polled every 2 s.
- The equity curve is thinned by the server to 600 points.
- Open positions show the floating profit at the account's last saved
  quote, not a live price.
- No phone layout was checked beyond what the kit's AppShell and DataTable
  do by themselves (cards, bottom bar).

## Security

- The UI has the API's stance (api.md): loopback only, no login, the Host
  check against DNS rebinding. Anyone who can open the page can read the
  data and trip the kill switch, nothing more.
- No RPC behind it resets the kill switch, writes limits, sends orders or
  steers the agent, so the UI cannot either.
- The web app loads nothing from the internet: fonts are the system font and
  every script is in the embedded bundle.

## Testing

| Check | What it proves |
|---|---|
| `npx tsc` | the app typechecks against the generated client |
| `npm test` (`src/lib/lib.test.ts`) | routes, formatting (prices, money, ages, timestamps), the connection badge rules, chart geometry, transcript entries, the daily-loss bar and trip reason rules, paging until the cap |
| `npm run e2e` | every page against real CLI data, the trip through the UI, empty states, the offline bar; screenshots |
