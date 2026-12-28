# trade_harness

> Work in progress: phases 0-6 built (design, agent core, Claude CLI provider,
> Permission contract, `chat`, market recorder, Broker + simulator, risk engine,
> UI server API, web UI). See [docs/plan.md](docs/plan.md).

An AI agent harness for trading, starting with XAUUSD on MT5.

The LLM is the **operator, not the predictor**:

- **Playbooks**: entries and exits come from deterministic, backtested rule code.
- **Regime first**: the LLM reads the market story (what's driving price right
  now) and labels the regime, and a fixed regime → playbook table selects what
  runs, including "no trade".
- **Two speeds**: a slow LLM loop writes a time-limited Permission; a fast
  plain-code loop trades only inside it.
- **Risk engine**: hard limits in plain code (max lot, max daily loss, SL
  required, news blackout, kill switch). The AI can only propose, and the code
  accepts or refuses.
- **SimBroker**: a simulator fed by live ticks and news, behind the same
  `Broker` interface as MT5 demo and live. Several agents can run side by side
  (a learning agent, a no-memory control, a rule baseline).
- **Learning loop**: a journal, then a review, then proposed lessons, then human
  approval. Lessons are notes reloaded into context, not model training, and each
  one is validated on other periods and regimes before it becomes a rule.

## Run it (PowerShell)

Needs Go, Node 24 (npm) for the web UI, and the Claude Code CLI (`claude`),
signed in, for `chat`.

```powershell
.\build.ps1                                   # vet, tests, web UI, then bin\trade_harness.exe
.\bin\trade_harness.exe serve                 # web UI: http://127.0.0.1:7496/
```

The UI shows the Recorder, Sim accounts, Risk and Agent pages; its only
action is Trip kill switch. See [docs/ui.md](docs/ui.md).

## Quick start (PowerShell)

```powershell
.\bin\trade_harness.exe chat -p "What time is it now in WIB? Use the clock tool."
.\bin\trade_harness.exe chat
```

Record the live market (read-only; needs the `EXN_*` variables, see
[docs/recorder.md](docs/recorder.md)):

```powershell
.\bin\trade_harness.exe record          # XAUUSDm ticks + M1/M15/H1 candles until Ctrl+C
.\bin\trade_harness.exe record status
```

Simulated accounts (the only broker; see [docs/broker.md](docs/broker.md)):

```powershell
.\bin\trade_harness.exe sim new A --balance 1000
.\bin\trade_harness.exe sim replay A --playbook moving_average --tf M15 --from 2026-12-01 --to 2026-12-28
.\bin\trade_harness.exe sim ls
.\bin\trade_harness.exe sim show A
```

Risk engine (hard limits and the kill switch; see [docs/risk.md](docs/risk.md)):

```powershell
.\bin\trade_harness.exe risk show
.\bin\trade_harness.exe risk kill --reason "spike on NFP"
.\bin\trade_harness.exe risk reset --note "checked"     # a human only: asks you to type RESET
.\bin\trade_harness.exe risk check --file proposal.json  # dry run
```

Web UI and its API (127.0.0.1 only; read-only except tripping the kill
switch; see [docs/ui.md](docs/ui.md) and [docs/api.md](docs/api.md)):

```powershell
.\bin\trade_harness.exe serve                    # http://127.0.0.1:7496/
```

Data (session logs, usage counter) goes to `%LOCALAPPDATA%\trade_harness`
(`~/.local/share/trade_harness` elsewhere), or `--data <dir>`.

## Docs

| Doc | What |
|---|---|
| [docs/design.md](docs/design.md) | the agreed design and who owns which decision |
| [docs/plan.md](docs/plan.md) | phases and status |
| [docs/agent.md](docs/agent.md) | agent loop, Claude CLI provider (flags, tool emulation, usage guard), session log format, `chat` |
| [docs/permission.md](docs/permission.md) | the Permission contract and the approved menu |
| [docs/recorder.md](docs/recorder.md) | market recorder: `record`, file formats, gap rules, `status.json`, reader API, Linux service |
| [docs/broker.md](docs/broker.md) | `Broker` interface, simulator (candle mode = san_backtest, tick mode with latency and slippage), costs, account files, `sim` CLI, the proof |
| [docs/risk.md](docs/risk.md) | risk engine: every rule with its default and reason code, kill switch, `config.json`, `state.json` / `decisions.jsonl` formats, `risk` CLI |
| [docs/api.md](docs/api.md) | UI server `serve`: every RPC, the WatchStatus stream, port, loopback and security stance, errors, regenerating with buf |
| [docs/ui.md](docs/ui.md) | web UI: the four pages, how to run and develop it, regenerating the TypeScript client, the e2e check, errors |

## Safety

The harness never places real orders: the only broker is the simulator, and a
test fails if a package that imports the Exness client names one of its
trading methods. Every entry passes the risk engine's hard limits, which only
a human can change. Servers bind 127.0.0.1 only; credentials come only from
environment variables.
