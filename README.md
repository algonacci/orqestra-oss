<p align="center">
  <img src="resources/icon.png" alt="Orqestra" width="128" height="128">
</p>

<h1 align="center">Orqestra OSS</h1>

<p align="center">
  Your coding agents, side by side, in one native desktop app.<br>
  Claude Code · opencode · pi · Gemini CLI · Kimi · Codex · any ACP agent
</p>

<p align="center">
  <a href="docs/getting-started.md">Getting started</a> ·
  <a href="docs/agents.md">Bring your own agent</a> ·
  <a href="docs/projects-and-boards.md">Boards &amp; panels</a> ·
  <a href="docs/roadmap.md">Roadmap</a>
</p>

![Command Center](docs/images/command-center-dark.png)

A starter for building **your own Orqestra**: a native desktop app that drives
the coding agents you already use (Claude Code, opencode, pi, Gemini CLI, …)
and keeps your operations — entities, domains, projects, sessions, runs — in
one window. Written in Go with [MyGo](https://mygo.egoist.dev).

Fork it, then make it yours: hardcode your entities, your notes folder, your
boards. It is meant to be opinionated per owner.

## Screenshots

| | |
|---|---|
| ![An agent answers with a chart](docs/images/session-panel-dark.png) | ![Approving a command](docs/images/session-approval-catppuccin-latte.png) |
| **Panels in the chat** — an agent answers with stat tiles, charts and tables (`orq-panel`) | **Approvals in the app** — allow, always or deny, per session |
| ![A project board](docs/images/board-dark.png) | ![A project](docs/images/project-tokyo-night.png) |
| **Boards** — a project's dashboard, numbers from a read-only command | **Projects** — `orqestra.json` with checks, links and boards |

Eleven themes, English and Indonesian:

![Settings](docs/images/settings-dark.png)

<sub>Rendered headless from sample data with `RENDER_DIR=/tmp/shots go test -run TestScreens .` — every name and number is made up.</sub>

## Documentation

Start with [docs/](docs/README.md): getting started, using the app, bringing
your own agent, projects and boards, the `orq` CLI, making it yours,
architecture and the roadmap. Coding agents working on this repo: read
[AGENTS.md](AGENTS.md).

## Principles

- **Local first.** Everything lives in one SQLite file on your machine; no
  account, no server, no request to any server by default. Optional sync
  between your computers and a phone app go through a server **you** run:
  see [docs/sync.md](docs/sync.md).
- **Agents are CLIs you already have.** Orqestra does not reimplement agents
  or hold API keys; it runs the installed CLI headless and renders its stream.
- **Native.** One Go binary per OS (macOS, Linux, Windows), no webview.
- **English by default**, Indonesian included (Settings → Language).

## What's included

### Agents
- [x] Claude Code (`claude -p --output-format stream-json`), with permission
      prompts answered in the app (allow / always / deny), follow-up messages
      during a turn, images, several accounts (`~/.claude-<name>` config dirs)
- [x] opencode (`opencode run --format json`)
- [x] pi and oh-my-pi (`-p --mode json`)
- [x] Any **ACP** agent (Agent Client Protocol over stdio): Gemini CLI, Kimi
      CLI, Codex (`codex-acp`), Qwen Code, Goose, Antigravity (`agy`), DSH, Cursor CLI, Cline,
      Command Code — one adapter, permission
      prompts in the app, session resume
- [x] The model picker lists only agents installed on this machine, agents
      left and models right, with logos and favorite models
- [x] **Agents & models** page: default agent and model for new sessions,
      hide agents from the picker, favorites
- [x] **Harness** (`harness.go`): text Orqestra appends to every agent's
      instructions, teaching it to answer with visual panels

### Workspace
- [x] **Rooms** on a left rail: Home, Agents, Operations, Work, Knowledge,
      System — each with its own short sidebar
- [x] **Command Center**: what needs you (approvals, failed runs), agent
      activity, recent events, operational health
- [x] **Inbox** of approvals and finished/failed runs
- [x] **Sessions**: grouped by needs approval / running / the rest, full-width
      chat, per-session permissions and model
- [x] **Runs** journal: every turn with tokens and cost
- [x] **Clients and tasks**: tasks as a board or a list, tagged to you or an
      agent, worked on in an agent session; My work and a Calendar of due
      dates
- [x] **Entities** (start empty) and eight generic **operational domains**
      (Sales … Customer Success; rename, archive or add), an entity scope that
      filters every view
- [x] **Projects** with a context folder and an `orqestra.json` manifest:
      links, read-only status checks, boards
- [x] **Inspector** panel (⌘I) to link sessions to entities/domains/projects
- [x] Command palette (⌘K) and keyboard shortcuts

### Visual output
- [x] **`orq-panel` blocks**: an agent writes JSON in a fenced block and the
      transcript renders stat tiles, bar/line charts, tables, status lists
- [x] **Boards**: per-project dashboards declared in `orqestra.json`; a
      command prints panel JSON, Orqestra runs it on a schedule and caches the
      last good result

### Look and language
- [x] Light, dark and system themes plus Tokyo Night, Catppuccin Mocha/Latte,
      Dracula, Nord, Gruvbox, Rosé Pine, Solarized Light
- [x] English and Indonesian; `TestEveryTextHasEnglish` fails when a visible
      text has no translation

### `orq` CLI
- [x] `orq agents`, `orq accounts`, `orq run --agent <id> …` with one
      JSON-lines event format for every agent (for scripts and other agents)

### Quality
- [x] Unit and UI tests (`go test ./...`, MyGo `ui.Tester`)
- [x] Native smoke test with fake agent CLIs (`scripts/native_smoke.py`)
- [x] Installer for macOS that tests, smoke-tests and backs up before
      replacing the app (`scripts/install-macos.sh`)
- [x] Screenshot harness with fictional sample data (`TestScreens`)

## Not included (on purpose)

- A hosted sync service or a default server: sync is self-hosted
  ([docs/sync.md](docs/sync.md)) and off until you set a server URL
- `orq login`, `orq whoami`, `orq logout`, `orq sync …`
- Knowledge capture into a specific notes repo (a candidate for an optional
  "notes folder" setting)
- Any real business data, hostnames, domains or client names

## Develop

Requires Go 1.27+.

```sh
go test ./...
go vet ./...
go tool mygo vet .
go tool mygo dev      # run with live reload
go tool mygo build    # package into build/
ORQESTRA_LIVE=1 go test ./agent -run Live -v   # real agent CLIs, costs a few cents
```

Native smoke test (isolated HOME, fake agent CLIs; opens real windows):

```sh
go build -tags e2e -o "$TMPDIR/orqestra-e2e" .
python3 scripts/native_smoke.py "$TMPDIR/orqestra-e2e"
```

Install on macOS: `sh scripts/install-macos.sh` (rollback with `--rollback`).

### Language

Indonesian is the source language in the code: every visible text is written
in Indonesian and wrapped in `T("…")` / `Tf("…", args)`, and English lives in
`i18n_en*.go` keyed by that text. Tests run in Indonesian. Add a text, add its
English, and the i18n test keeps the two in step.

## Make it yours

- **App identity:** `mygo.json` (`name`, `identifier`, `icon`). The data
  folder is `<config dir>/orqestra/` (`settings.go`, `database.go`,
  `history.go`, `attach.go`); rename it if you run this next to another
  Orqestra.
- **Agents:** add a runner in `agent/` (or an `ACP{…}` entry in
  `agent/acp.go` for any ACP agent) and list it in `agent.Runners()`.
- **Harness:** edit `harnessPrompt` in `harness.go`.
- **Boards:** add `"boards"` to a project's `orqestra.json`; the command must
  print one `orq-panel` JSON document on stdout.

## License

MIT
