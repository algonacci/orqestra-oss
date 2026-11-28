# The `orq` CLI

`orq` drives the same agent runners as the app from a terminal, a script or
another agent, with one JSON-lines event format for every agent.

```sh
go build -o ~/.local/bin/orq ./cmd/orq
```

## Commands

```
orq agents [--format jsonl]
orq accounts
orq run --agent <id> [--account NAME] [--dir D] [--session ID] [--model M]
        [--format jsonl|text] [--permission-mode MODE] [--dev-commands]
        [--allow RULE,…] [--auto] [--no-record] [prompt…]
```

- `orq agents` — every agent Orqestra knows and whether it is installed.
- `orq accounts` — Claude Code profiles (`~/.claude`, `~/.claude-<name>`),
  who is signed in, 5-hour and 7-day usage, and the one with the most room.
- `orq run` — one turn. The prompt is the remaining arguments, or stdin when
  there are none.

| Flag | For |
|---|---|
| `--agent` | `claude` (default), `opencode`, `pi`, `omp`, `gemini`, `agy`, `kimi`, `codex`, `qwen`, `goose`, `dsh`, `cursor`, `cline`, `commandcode` (see `orq agents`) |
| `--dir` | the folder the agent runs in (default `.`) |
| `--session` | continue that agent session (the `session_id` of an earlier `done` event) |
| `--model` | in the agent's own syntax (`opus`, `provider/model`, …) |
| `--account` | Claude profile name |
| `--permission-mode` | Claude `--permission-mode` (`acceptEdits`, `auto`) |
| `--dev-commands` | Claude: allow build/test/lint/read-only git commands |
| `--allow` | Claude: extra permission rules, e.g. `Bash(make test:*)` |
| `--auto` | opencode: approve everything not explicitly denied |
| `--no-record` | do not record the run in the app |

Each run is recorded in the Orqestra app's database on this device, so it
shows on the Runs page (marked `orq ·`), in the day's cost and on the Command
Center, as session `cli:<session_id>`. Nothing is recorded, and no database
is created, on a machine where the app has never run.

Headless, nobody can answer a permission prompt: what would be asked is
denied and reported as a `denied` event.

## Output

`--format text` prints the reply on stdout and everything else on stderr.

`--format jsonl` (default) prints one event per line:

```json
{"v":1,"kind":"session","agent":"claude","session_id":"35af…"}
{"v":1,"kind":"text_delta","agent":"claude","text":"Checking "}
{"v":1,"kind":"tool","agent":"claude","tool":"Bash","text":"go test ./..."}
{"v":1,"kind":"done","agent":"claude","session_id":"35af…","usage":{"input":1840,"output":210,"cache_read":41200,"cache_write":0},"cost_usd":0.041}
```

| `kind` | Means |
|---|---|
| `session` | the agent's session ID, to continue later |
| `text_delta` | append `text` to the reply |
| `text` | a whole block of reply text (agents that do not stream) |
| `tool` | a tool call: `tool` name, `text` summary |
| `denied` | a tool the agent was not allowed to run |
| `done` | the turn ended; `usage`, `cost_usd` when the agent reports them |
| `error` | the turn failed; `text` says why |

`v` is the format version; fields may be added without a bump, a field that
changes meaning or disappears bumps it. Exit status: 0 done, 1 the agent
reported an error, 2 bad usage, 130 interrupted.
