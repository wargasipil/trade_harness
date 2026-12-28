# agent: the loop, the Claude CLI provider and `chat`

The `agent` package is a small, generic agent loop: a **Provider** (the
model), a **tool Registry**, and **Run**, which calls the model and runs the
tools it asks for until it gives a final answer. It imports nothing about
trading; trading code plugs in through tools and the `BeforeTool` hook.

Use it for the slow loop (story card, regime label, review), for `chat`,
and for any later agent task. Never put it in the per-trade path: one model
call takes seconds.

## Flow

```
 trade_harness chat -p "..."
        |
        v
 agent.Run(ctx, session, input)            <data>/sessions/<id>.jsonl
   |  append user message  ------------------> user
   |  loop (max MaxTurns, Budget):
   |    Provider.Complete(Request) ----------> model (usage)
   |      claudecli: one `claude -p` per call
   |        stdin  = rendered conversation
   |        --system-prompt-file = system + tool list
   |        --json-schema = step schema (tool call | final)
   |    tool calls?  -> registry lookup, arg check,
   |                    BeforeTool hook, handler -> tool_call, tool_result
   |                    results appended, call again
   |    final?       -> return Result ------------> final
   |  any error ---------------------------------> error
```

## Packages

| Package | What |
|---|---|
| `agent` | `Provider`, `Request`/`Response`, `Registry`/`Tool`, `Agent.Run`, `Session`, `Budget`, `Log` (JSONL), `ValidateArgs` |
| `agent/claudecli` | the Claude Code CLI provider |
| `agent/fake` | scripted provider for tests |
| `tools/clock` | read-only clock tool (UTC and WIB) |

## Run it (PowerShell)

```powershell
cd <repo>\projects\trade_harness   # or wherever the repo is checked out
.\build.ps1                         # vet, test, bin\trade_harness.exe + linux bin
.\bin\trade_harness.exe chat -p "What time is it now in WIB? Use the clock tool."
.\bin\trade_harness.exe chat        # interactive; empty line or "exit" quits
.\bin\trade_harness.exe --data D:\th-data chat --model sonnet
```

What you see: `session log: <path>` on stderr, the answer on stdout, then
`[2 call(s), 6.7s, $0.0180]` (calls, wall time, the cost the CLI reports).
The `claude` CLI must be installed and signed in (`claude` once,
interactively, if it is not).

A real run (Claude Code 2.1.351):

```
> trade_harness.exe chat -p "What time is it now in WIB? Use the clock tool."
session log: ...\trade_harness\sessions\20261227-214924-d6da6d38.jsonl
It's 04:49:28 WIB (UTC+7) on Monday, 28 December 2026. That's 21:49:28 UTC on 27 December.
[2 call(s), 6.7s, $0.0180]
```

### `chat` flags

| Flag | Default | What |
|---|---|---|
| `--data` (global, env `TRADE_HARNESS_DATA`) | `%LOCALAPPDATA%\trade_harness` (Windows), `~/.local/share/trade_harness` | data dir; never inside the repo |
| `-p`, `--prompt` | | ask one question and exit |
| `--model` | CLI default | passed as `claude --model` |
| `--claude` | `claude` | the CLI executable |
| `--max-turns` | 10 | model calls per question |
| `--max-calls` | 50 | model calls per chat session (0 = no cap) |
| `--max-calls-per-day` | 300 | calls per local day on this data dir (-1 = no cap) |
| `--timeout` | 2m | per call |

## The loop (`agent.Agent.Run`)

- Adds the input as a user message, then calls the provider with the whole
  conversation, the tool specs and the optional `FinalSchema`.
- Tool calls run in order. These never crash the run; they go back to the
  model as an **error result** (`{"error":"..."}`, `is_error: true`) so it can
  correct itself:
  - unknown tool,
  - args that fail the tool's input schema (type, required, enum,
    `additionalProperties: false`, items),
  - a `BeforeTool` refusal (`refused: <reason>`),
  - a handler error or panic.
- It stops at a final answer (text, or JSON matching `FinalSchema`), at
  `MaxTurns` model calls in one Run (`ErrMaxTurns`, default 10), or when the
  shared `Budget` is spent (`ErrBudget`).
- A `Session` keeps the messages, so several Runs continue one conversation.
- `BeforeTool(ctx, call, tool) error` is where the risk engine and human
  approvals plug in later. `Tool.ReadOnly` marks tools that change nothing.

## The Claude CLI provider (`agent/claudecli`)

Each `Complete` is one CLI run:

```
claude -p --tools "" --strict-mcp-config --no-session-persistence \
  --setting-sources "" --output-format json \
  --system-prompt-file <data>/claude/tmp/system-<rand>.txt \
  [--json-schema '<schema>'] [--model <m>]
  < rendered conversation on stdin
```

| Flag | Why |
|---|---|
| `-p` | non-interactive, print the result and exit |
| `--tools ""` | none of the CLI's own tools (no shell, no file edits) |
| `--strict-mcp-config` | no MCP servers from any config |
| `--no-session-persistence` | nothing saved to the CLI's session history |
| `--setting-sources ""` | no user, project or local settings: no `CLAUDE.md`, hooks, plugins or permissions from the machine (see the findings below) |
| `--output-format json` | one JSON object: `type`, `subtype`, `is_error`, `duration_ms`, `num_turns`, `total_cost_usd`, `usage`, `result`, `structured_output`, `api_error_status` |
| `--system-prompt-file` | replaces the CLI's system prompt; a file, so long prompts don't hit the command-line limit. It works on 2.1.351 although `claude --help` does not list it |
| `--json-schema` | structured output; used for tool emulation and `FinalSchema` |
| not `--bare` | it requires `ANTHROPIC_API_KEY`; the provider uses the signed-in account |

- **The prompt goes on stdin**, never on the command line (Windows caps a
  command line at about 32K characters). The schema still is an argument;
  a schema over 30,000 bytes is refused with an error.
- **Working directory:** `<data>/claude/work`, an empty folder, so no
  repository `CLAUDE.md` or project settings load.
- Temp system-prompt files live in `<data>/claude/tmp` and are deleted after
  each call.

### Leak findings (Claude Code 2.1.351, tested on the development PC)

The probe asked the model whether a marker word that appears only in the
user-level `~/.claude/CLAUDE.md` was anywhere in its context, and to list
its tools.

| Flags on top of `-p --tools "" --strict-mcp-config --no-session-persistence --output-format json` | user CLAUDE.md seen | tools seen |
|---|---|---|
| `--system-prompt "..."` (empty cwd) | **yes**: the user CLAUDE.md is injected even with a replaced system prompt and an empty working dir | `StructuredOutput` only |
| `--system-prompt "..." --setting-sources ""` | no | `StructuredOutput` only |
| `--system-prompt-file f --setting-sources ""` | no | `StructuredOutput` only |
| `--system-prompt "..." --safe-mode` | no | `StructuredOutput` only |

- `--setting-sources ""` is the chosen fix: it drops user, project and local
  settings, and with them user hooks, enabled plugins and permission rules.
  Sign-in still works. `--safe-mode` also works but disables more than
  needed and is meant for troubleshooting.
- Admin-managed (policy) settings still apply in every mode; they cannot be
  turned off from the command line.
- The model is the CLI's default unless `--model` is given (user settings no
  longer choose it).
- `StructuredOutput` is the CLI's internal tool for `--json-schema`; nothing
  else is reachable.

### Tool emulation

The CLI's tools are off and our tools are not MCP servers, so every turn
with tools passes a **step schema**:

```json
{"type":"object","required":["step"],"additionalProperties":false,
 "properties":{"step":{"anyOf":[
   {"type":"object","required":["action","tool","args"],"additionalProperties":false,
    "properties":{"action":{"type":"string","enum":["tool"]},
                  "tool":{"type":"string","enum":["clock"]},
                  "args":<clock's input schema>}},
   {"type":"object","required":["action","final"],"additionalProperties":false,
    "properties":{"action":{"type":"string","enum":["final"]},
                  "final":<FinalSchema, or {"type":"string"}>}}]}}}
```

- One variant per tool, so tool names are an enum and each tool's args
  follow its own schema. The model can only name a registered tool.
- One tool call per step. The loop runs it, appends the result and calls
  again.
- The root is an object because the CLI hands the schema to the model as a
  tool input schema.
- Without tools and without `FinalSchema` no schema is sent and the answer
  is plain text; without tools but with `FinalSchema` that schema is sent
  as is (it must be an object schema).
- **Enum-constrain every closed set** in tool and final schemas (regimes,
  playbooks, sides). Without an enum, models invent names.

The system prompt file is the caller's system prompt plus a `# Tools`
section (how to call, the list `- name: description Input schema: {...}`).
stdin carries the conversation, compact and deterministic (same messages →
same bytes):

```
Conversation so far, oldest first:
=== user
What time is it now in WIB? Use the clock tool.
=== tool_call c1_1 clock
{}
=== tool_result c1_1 clock
{"utc":"2026-12-27T21:49:28Z","wib":"2026-12-28T04:49:28+07:00",...}
=== next
Give the next step: call one tool, or the final answer.
```

Error results render as `=== tool_error <id> <name>`. Message text is not
escaped; a message that itself contains a `=== user` line could confuse the
model, which is acceptable for operator-written inputs.

### Usage guard

`<data>/claude/usage.json`:

```json
{"day":"2026-12-28","calls":2,"cooldown_until":"...","backoff_ns":60000000000,"last_limit":"..."}
```

`claudecli.ReadUsage(dataDir, now)` reads it without a provider and
without writing (the UI server's `AgentService.GetUsage`, docs/api.md).

- **Daily cap:** calls per local calendar day (`MaxCallsPerDay`, default
  300; -1 = none). A call is counted when the CLI is started. Past the cap,
  `Complete` returns `ErrDailyCap` without starting the CLI.
- **Rate limits:** a result with `api_error_status` 429, or text matching
  usage/rate limit, "hit your limit", "too many requests", 429, overloaded,
  529 or quota, becomes `ErrRateLimited` and starts a cooldown: 1 minute,
  doubling on each further limit up to 30 minutes, cleared by the next
  success. During the cooldown `Complete` returns `ErrRateLimited` without
  starting the CLI.
- The file is re-read on every call, so two processes on one data dir share
  the count; on a race the last writer wins (best effort).

### Timeout and cancel

Each call has a timeout (default 120 s). On timeout or context cancel the
provider kills the **whole process tree**: on Windows the CLI runs in a job
object with kill-on-close, so anything it spawned dies too (and also if
trade_harness itself dies); elsewhere it runs in its own process group,
which gets SIGKILL. The CLI starts without a console window.

## Session log format

One JSONL file per session: `<data>/sessions/<session id>.jsonl`. Session
ids are `YYYYMMDD-HHMMSS-<8 hex>` (UTC time of the start), so files sort by
time. One event per line, appended with a single write:

```json
{"time":"2026-12-27T21:49:28.13Z","session":"20261227-214924-d6da6d38","turn":1,"kind":"tool_call","payload":{"id":"c1_1","name":"clock","args":{}}}
```

| Field | What |
|---|---|
| `time` | UTC, RFC 3339 with nanoseconds |
| `session` | session id |
| `turn` | model call number in the session (0 for the first user message) |
| `kind` | `user`, `model`, `tool_call`, `tool_result`, `final`, `error` |
| `payload` | per kind, below |
| `usage` | on `model` (that call) and `final` (the whole Run): `calls`, `input_tokens`, `output_tokens`, `duration_ns`, `cost_usd` |

| Kind | Payload |
|---|---|
| `user` | `{"text": "..."}` |
| `model` | `{"text"?, "tool_calls"?: [{"id","name","args"}], "structured"?}` |
| `tool_call` | `{"id","name","args"}` |
| `tool_result` | `{"id","name","content": <JSON>, "is_error": bool}` |
| `final` | `{"text", "structured"?}` |
| `error` | `{"error": "..."}` |

`input_tokens` includes cached input tokens. `agent.ReadLog(path)` reads a
file and skips a torn last line.

## Errors

| Error | Cause | What to do |
|---|---|---|
| `claudecli.ErrNotFound` | `claude` is not on PATH | install Claude Code or pass `--claude <path>` |
| `claudecli.ErrCLI` (`... no result JSON`) | the CLI crashed or printed no JSON; often not signed in | run `claude` once interactively and sign in |
| `claudecli.ErrCLI` (`<subtype>: ...`) | the CLI answered `is_error` (e.g. `error_max_turns`, a schema the model could not meet) | read the text; simplify the schema |
| `claudecli.ErrRateLimited` | usage or rate limit, or still in the backoff | wait; `usage.json` shows `cooldown_until` |
| `claudecli.ErrDailyCap` | `--max-calls-per-day` reached | wait for tomorrow or raise the cap |
| `claudecli.ErrTimeout` | a call ran past `--timeout` (process tree killed) | retry, or raise `--timeout` |
| `agent.ErrMaxTurns` | still asking for tools after `--max-turns` | look at the session log; raise the cap or fix the tool |
| `agent.ErrBudget` | `--max-calls` per session spent | start a new session |
| `schema too large for the command line` | tool + final schemas over 30,000 bytes | fewer or smaller tools |

## Limits

- One tool call per model turn; each turn is a full CLI run (about 3-6 s),
  so a tool round trip costs two calls.
- No streaming; the answer arrives when the call ends.
- Tokens and cost are what the CLI reports; on a subscription the cost is
  notional.
- The schema subset checked by `ValidateArgs` is type, required, enum,
  items and `additionalProperties: false`; other keywords are only passed
  to the model.

## Security

- The CLI runs with no tools, no MCP servers and no user settings, in an
  empty folder; it can only answer text or structured output.
- Tool handlers run in this process; `BeforeTool` can refuse any call.
- No API key is read or stored. The provider uses whatever account the CLI
  is signed in to.
- Session logs hold the full conversation; they stay in the data dir
  outside the repo.

## Testing

```powershell
go test -timeout 15m ./...
```

- `agent`: the loop with the fake provider: tool call → result → final,
  unknown tool, bad args (missing, wrong type, extra field, not JSON),
  handler error and panic, `MaxTurns`, the default of 10, `Budget` across
  runs, `BeforeTool` refusal, provider errors, structured finals, session
  log contents and ids, registry rules, enum checks.
- `agent/claudecli`: the test binary doubles as a fake `claude`
  (`TH_FAKE_CLAUDE` in `TestMain`). It checks the exact flags, the prompt on
  stdin and not in args, the empty working dir, the system prompt file and
  its removal, the step schema, JSON parsing for every mode, `is_error`,
  garbage output, a missing executable, the rate-limit backoff (doubling and
  cap, no CLI start in the cooldown), the daily cap shared through the file,
  and that timeout and cancel kill a grandchild process.
- `cmd/trade_harness`: `chat -p` and interactive with the fake provider,
  the default data dir outside the repo, and the no-orders guard.
