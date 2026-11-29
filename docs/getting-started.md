# Getting started

## What you need

- **Go 1.27 or newer.** MyGo, the UI framework, is pulled in as a Go tool;
  nothing else to install for the app itself.
- **At least one agent CLI, already signed in.** Orqestra runs the agent you
  installed; it never asks for an API key. Any of:
  - [Claude Code](https://docs.anthropic.com/en/docs/claude-code) (`claude`)
  - [opencode](https://opencode.ai) (`opencode`)
  - [pi](https://pi.dev) (`pi`) or oh-my-pi (`omp`)
  - an ACP agent: Gemini CLI (`gemini`), Kimi CLI (`kimi`), Codex through
    `codex-acp`, Qwen Code (`qwen`), Goose (`goose`)

  Check that the agent works on its own first (for example `claude -p "hi"`).
  If it does not answer in a terminal, it will not answer in Orqestra.

## Build and run

On Windows, see [Native Windows setup](windows.md) for CLI installation,
PATH discovery, the native installer, and race-test prerequisites.

```sh
git clone https://github.com/algonacci/orqestra-oss
cd orqestra-oss
go test ./...          # optional, a minute or so
go tool mygo dev       # run with live reload while you change things
```

To get a real app bundle:

```sh
go tool mygo build     # build/<os>-<arch>/Orqestra.app (macOS) or a binary
sh scripts/install-macos.sh   # macOS: tests, smoke test, backup, install to /Applications
```

The installer refuses to run while Orqestra is open (quit it first) and
keeps the previous build for `--rollback`.

## First run

Orqestra opens on the **Command Center** in the **Home** room. It is empty:
no entities, no sessions, no runs yet.

1. **Pick the language and theme** — System room (gear at the bottom of the
   left rail) → Settings. English is the default; Indonesian is included.
2. **Start a session** — press ⌘N (Ctrl+N), or the Agents room → `+`.
3. **Choose the folder** the agent works in — the folder button above the
   chat (⌘O). The agent runs there, exactly as if you started it in a
   terminal in that folder, so its `CLAUDE.md` / `AGENTS.md` apply.
4. **Choose the agent and model** — the pill under the message box. Only the
   agents installed on this machine are listed.
5. **Choose the permissions** for this session — the row above the message
   box (see [agents](agents.md#permissions) for what each agent offers).
6. Type and press Enter.

The reply streams in. Tool calls show as one-line rows. When the agent wants
to run something that needs approval, a card appears above the message box
and in the Command Center: **Allow**, **Always** (for the rest of the
session) or **Deny**.

## Where your data is

Everything is in one folder:

| OS | Folder |
|---|---|
| macOS | `~/Library/Application Support/orqestra/` |
| Linux | `~/.config/orqestra/` |
| Windows | `%AppData%\orqestra\` |

- `orqestra.db` — SQLite: entities, domains, projects, sessions, runs,
  events, Inbox. Back this file up (the macOS installer does it before every
  install, into `backups/`).
- `settings.json` — language, theme, sidebar, scope, agents and models
  (hidden agents, defaults, favorites).
- `attachments/` — images pasted into chats.
- `boards/` — the last good result of each board.

The agents keep their own session files where they always do (for Claude
Code, `~/.claude/projects/`). Orqestra stores the agent's session ID and
resumes it on the next message.

## Next

- [Using Orqestra](using-orqestra.md) — the rest of the app
- [Projects, boards and panels](projects-and-boards.md) — a project with its
  own status checks and dashboard
