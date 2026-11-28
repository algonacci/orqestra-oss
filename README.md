# Orqestra OSS

A starter for building **your own Orqestra**: a native desktop app that drives
the coding agents you already use (Claude Code, opencode, pi, Gemini CLI, …)
and keeps your operations — entities, domains, projects, sessions, runs — in
one window. Written in Go with [MyGo](https://mygo.egoist.dev).

Fork it, then make it yours: hardcode your entities, your notes repo, your
boards. It is meant to be opinionated per owner.

> **Status:** planning. This README lists what the starter will contain. The
> code comes over from the private Orqestra in one clean commit, without its
> history.

## Principles

- **Local only.** No backend, no server, no sign-in. Everything lives in a
  SQLite file on your machine. Move between devices with git (project
  manifests) and your own backups.
- **Agents are CLIs you already have.** Orqestra does not reimplement agents
  or hold API keys; it runs the installed CLI headless and renders its stream.
- **Native.** One Go binary per OS (macOS, Linux, Windows), no webview.
- **English by default**, Indonesian included (ID/EN switch in Settings).

## What's included

### Agents
- [ ] Claude Code (`claude -p --output-format stream-json`), with permission
      prompts answered in the app (allow / always / deny), follow-up messages
      during a turn, images, several accounts via `CLAUDE_CONFIG_DIR`
- [ ] opencode (`opencode run --format json`)
- [ ] pi and oh-my-pi (`-p --mode json`)
- [ ] Any **ACP** agent (Agent Client Protocol over stdio): Gemini CLI, Kimi
      CLI, Codex (`codex-acp`), Qwen Code, Goose — one adapter, permission
      prompts in the app, session resume
- [ ] The model picker lists only agents installed on this machine
- [ ] **Harness**: text Orqestra appends to every agent's instructions, e.g.
      teaching it to answer with visual panels

### Workspace
- [ ] **Rooms** on a left rail: Home, Agents, Operations, Work, Knowledge,
      System — each with its own short sidebar
- [ ] **Command Center**: what needs you (approvals, failed runs), agent
      activity, recent events, operational health
- [ ] **Inbox** of approvals and finished/failed runs
- [ ] **Sessions**: grouped by needs approval / running / the rest, full-width
      chat, per-session permissions and model
- [ ] **Runs** journal: every turn with tokens and cost
- [ ] **Entities** and **operational domains** (start empty), an entity scope
      that filters every view
- [ ] **Projects** with a context folder and an `orqestra.json` manifest:
      links, read-only status checks, boards
- [ ] **Inspector** panel (⌘I) to link sessions to entities/domains/projects
- [ ] Command palette (⌘K) and keyboard shortcuts

### Visual output
- [ ] **`orq-panel` blocks**: an agent writes JSON in a fenced block and the
      transcript renders stat tiles, bar/line charts, tables, status lists
- [ ] **Boards**: per-project dashboards declared in `orqestra.json`; a
      command prints panel JSON, Orqestra runs it on a schedule and caches the
      last good result

### Look and language
- [ ] Light, dark and system themes plus Tokyo Night, Catppuccin Mocha/Latte,
      Dracula, Nord, Gruvbox, Rosé Pine, Solarized Light
- [ ] English and Indonesian; a test fails when a visible text has no
      translation

### `orq` CLI
- [ ] `orq agents`, `orq run --agent <id> …` with one JSON-lines event format
      for every agent (for scripts and other agents)

### Quality
- [ ] Unit and UI tests (`go test ./...`, MyGo `ui.Tester`)
- [ ] Native smoke test with fake agent CLIs (`scripts/native_smoke.py`)
- [ ] Screenshot harness for design review
- [ ] Installer for macOS that tests, smoke-tests and backs up before
      replacing the app

## Not included (on purpose)

- Sync server, accounts, email sign-in, invites, cross-device session sync
  (the private build's Cloudflare Worker and `cloudsync` package)
- `orq login`, `orq whoami`, `orq logout`, `orq sync …`
- The owner's own notes workflow (knowledge capture into a specific notes
  repo) — it becomes an optional "notes folder" setting
- Any real business data, hostnames, domains or client names

## Extraction checklist

Work to do when bringing the code over from the private repo:

- [ ] Copy the code as one initial commit (no history)
- [ ] Remove `sync/worker`, `cloudsync`, `records_sync.go`, `sync.go`,
      `account.go` sign-in, the auth gate, and sync fields in settings
- [ ] Remove `orq login/whoami/logout/sync` from `cmd/orq`
- [ ] Turn knowledge capture (`capture.go`) into an optional notes-folder
      setting, off by default
- [ ] Drop owner-specific Claude profile conventions (`~/.claude-<name>`);
      keep generic multi-account support
- [ ] New bundle identifier and app name placeholders in `mygo.json`
- [ ] Seed no entities or domains; neutral examples in empty states
- [ ] Replace test and screenshot fixtures with fictional names
- [ ] Default language English
- [ ] Rewrite this README into setup, build, "add an agent", "add a board"
      and "make it yours" guides
- [ ] Scan for secrets and personal identifiers before making the repo public

## Build (once the code is in)

Requires Go 1.27+.

```sh
go test ./...
go tool mygo vet .
go tool mygo dev      # run with live reload
go tool mygo build    # package into build/
```

## License

MIT
