# Architecture

## Packages

| Path | What |
|---|---|
| `agent/` | runners for each agent CLI and the normalized `Event` stream; no UI |
| `store/` | SQLite (pure Go, `modernc.org/sqlite`): schema migrations, entities, domains, projects, sessions, runs, events, Inbox |
| `cloudsync/` | client for a self-hosted sync server: email sign-in, chats, agent session files, leases, records, mobile relay; no UI ([sync.md](sync.md)) |
| `cmd/orq/` | the `orq` CLI on top of `agent/` |
| `.` (package `main`) | the desktop app: state (`app.go`), views, routing, i18n |
| `scripts/` | macOS installer, native smoke test |

## The agent layer

`agent.Runner.Run(ctx, req, emit)` runs **one turn as one process**: it
starts the CLI with the prompt, reads its stdout, and emits events —
`Session`, `TextDelta`/`Text`, `Tool`, `Denied`, then exactly one `Done` or
`Error`. Continuing a conversation passes the agent's own session ID back on
the next turn (`--resume`, `--session`, `session/load`…). Orqestra never
keeps an agent process alive between turns.

- `claude.go`, `claude_approve.go` — stream-json; with `Request.Approve` set,
  Claude's permission prompts come to the host over stdin/stdout
  (`--permission-prompts host`) and follow-up messages are written into the
  running turn.
- `opencode.go`, `pi.go` — JSON-lines parsers.
- `acp.go` — a JSON-RPC client for the Agent Client Protocol: `initialize`,
  `session/new` or `session/load`, `session/prompt`, `session/cancel`,
  `session/request_permission`.
- `wire.go` — the JSON form of events (`orq --format jsonl`).

## The app

MyGo is an immediate-mode UI: `app.view` rebuilds the element tree every
frame from the app's state. Rules the code follows:

- **State lives in `app`**, never in UI elements.
- **No I/O in views.** Anything slow (agent turns, model lists, checks,
  boards, the database) runs on a goroutine and hands its result back with
  `host.Update(func(){…})`, which runs on the UI thread.
- **Database writes** go through one writer goroutine (`a.write`), so the UI
  never waits on SQLite.
- **One route** (`route.go`) says what the main area shows; `navigate` is
  the only way to change it, so back/forward, the rail, the palette and
  notifications agree. A route belongs to one room (`spaceOf`).

Files by area: `shell.go` (window, rail, sidebar, status bar), `view.go` and
`chat.go` (sessions), `approvals.go`, `followup.go`, `attach.go`,
`command_center.go`, `inbox.go`, `ops.go` (runs, events, Inbox records),
`domain.go`, `project.go`, `board.go`, `panel.go`, `inspector.go`,
`system.go` (settings, entities), `theme.go`, `harness.go`, `commands.go`
(palette and shortcuts).

## Data

One SQLite file, schema in `store/migrations/*.sql`, applied in order and
recorded in `PRAGMA user_version`. A database from a newer build is refused
for writing rather than damaged.

Main tables: `entities`, `domains`, `entity_domains`, `projects` (+ links to
entities and domains), `agent_sessions` (each chat's document: messages,
agent, folder, model, permissions) with `session_entities` /
`session_domains` / `session_projects`, `agent_runs` (one per turn),
`approval_requests`, `inbox_items`, `events` (an append-only journal).
`tasks` and assignment tables exist for the coming Tasks page.
`sync_dirty` lists rows changed since the last sync (filled by triggers;
emptied at start on a device that does not sync).

## Language

Indonesian is the **source language** in code; English is a dictionary.

```go
ui.Text(c, T("Belum ada sesi"))           // "No sessions yet" in English
item(Tf("%d agent jalan", n), p.accent)   // "%d agents running"
var label = N("PERLU IZIN")               // marked; translated where shown: T(label)
```

- English lives in `i18n_en*.go` (`addEN(map[string]string{…})`), keyed by
  the Indonesian text.
- `TestEveryTextHasEnglish` fails when a `T`/`Tf`/`N` literal has no English
  or an English entry is no longer used, and when format verbs differ.
- Tests run in Indonesian (`TestMain`), the app defaults to English.
- Text sent **to agents** is not translated: it is English in the code.
- Values that are stored and compared (a chat's status such as `"Siap"`)
  stay in the source language and are translated only when shown
  (`statusLabel`).

## Tests

- `go test ./...` — units and UI (`ui.NewTester` renders frames headless and
  can click by label).
- `TestScreens` — renders the main screens in four themes from fictional
  sample data (`RENDER_DIR=/tmp/shots go test -run TestScreens .`).
- `TestLive*` in `agent/` — real CLIs, opt in with `ORQESTRA_LIVE=1`.
- `scripts/native_smoke.py` — builds with `-tags e2e`, opens real windows
  with an isolated HOME and fake agent CLIs, and drives them through MyGo's
  automation socket: landing page, two agents, restart and resume,
  permissions, drafts, runs, quitting during a turn, a newer schema refused.
