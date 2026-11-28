# Bring your own agent

Orqestra does not ship a model or an agent. It starts the agent CLI you
already use, headless, in the folder you chose, reads what the agent
streams, and shows it. Your agent's configuration, login, model providers,
`CLAUDE.md` / `AGENTS.md`, skills, MCP servers and hooks all keep working,
because it is the same program.

## Supported agents

| Agent | Command Orqestra runs | Resume | Images | Follow-ups during a turn | Asks you before tools |
|---|---|---|---|---|---|
| Claude Code | `claude -p --output-format stream-json …` | ✓ | ✓ | ✓ | ✓ (in the app) |
| opencode | `opencode run --format json …` | ✓ | ✓ (`--file`) | queued | its own rules, or `--auto` |
| pi | `pi -p --mode json …` | ✓ | ✓ (`@path`) | queued | ✗ runs every tool |
| oh-my-pi | `omp -p --mode json …` | ✓ | ✓ | queued | ✗ runs every tool |
| Gemini CLI | `gemini --acp` | ✓ | ✓ | queued | ✓ (in the app) |
| Kimi CLI | `kimi acp` | ✓ | ✓ | queued | ✓ (in the app) |
| Codex | `codex-acp` (npm `@agentclientprotocol/codex-acp`, which bundles Codex and signs in with ChatGPT) | if the agent supports it | if the agent supports it | queued | ✓ (in the app) |
| Qwen Code | `qwen --acp` | idem | idem | queued | ✓ |
| Goose | `goose acp` | idem | idem | queued | ✓ |
| Antigravity | `agy acp` | idem | idem | queued | ✓ |
| DSH | `dsh --profile acp` (resumes with `session/resume`) | idem | idem | queued | ✓ |
| Cursor CLI | `cursor-agent acp` (or `agent acp`) | idem | idem | queued | ✓ |
| Cline | `cline --acp` | idem | idem | queued | ✓ |
| Command Code | `commandcode-acp` (community adapter, [tariqwest/commandcode-acp](https://github.com/tariqwest/commandcode-acp)) | idem | idem | queued | ✓ |

Antigravity and DSH were checked live (two turns across processes, context
and instructions kept). Cursor CLI, Cline and Command Code follow their
published ACP commands and have not been run against Orqestra yet: if one
misbehaves, please open an issue with the error the session shows.

**DSH setup.** The `acp` profile's own plugin picks the `deepseek-official`
provider, which needs `DEEPSEEK_API_KEY`. To use another provider, set it
for that plugin in `~/.dsh/profiles/acp/cordis.patch.yml`, for example:

```yaml
- id: acp
  name: "@deepseek-ai/dsh-acp"
  config:
    provider: deepseek-account
    model: deepseek-flash
```

DSH does not report token usage, so its runs cost $0 in Orqestra.

**Agents started from Finder.** A macOS app opened from Finder or the Dock
gets a minimal `PATH`. Orqestra adds the usual bin folders (Homebrew,
`/usr/local/bin`, `~/.local/bin`, bun, pnpm, npm-global, cargo, go, Nix) at
start, so agents that are Node scripts (`codex-acp`, `dsh`, `gemini`,
`cline`, `qwen`) find `node`.

**Models.** An ACP agent tells its models only inside a session, so the
picker asks for them when you choose that agent (Orqestra opens a session in
a temporary folder and closes it). For Codex signed in with ChatGPT, the
model in `~/.codex/config.toml` must be one your account offers, or every
turn says it is not supported.

**Cursor CLI** can stop mid-turn to ask multiple-choice questions or to
have a plan approved (its ACP extensions `cursor/ask_question` and
`cursor/create_plan`). Orqestra shows them as a card above the composer:
pick the options and *Send answer* (or *Skip*), or *Approve*/*Reject* the
plan. Stop cancels an open one; headless `orq run` skips questions and
rejects plans. Sign in once with `cursor-agent login` (Orqestra sends
`authenticate` with `cursor_login`).

![A question from the agent](images/agent-question-dark.png)

"Queued" means a message you send while the agent works is sent as the next
turn when this one ends.

Only agents whose command is installed show in the agent picker. Orqestra
looks on `PATH` and in the usual per-user folders (`~/.local/bin`,
`~/.<agent>/bin`, `~/.bun/bin`, `~/go/bin`, Homebrew), because an app started
from Finder or a desktop menu does not get your shell's `PATH`.

The model picker lists agents on the left and the chosen agent's models on
the right: favorites (★) first, then recent ones, the agent's default, and a
search box. **System → Agents & models** shows every agent with its logo
(Claude, Codex and Gemini from [Simple Icons](https://simpleicons.org), CC0;
the others get a lettered badge), whether it is installed and where, and
lets you hide it from the picker, set its default model, remove favorites,
and choose the agent a new session starts with. These are saved in
`settings.json` as `agents_hidden`, `default_agent`, `default_models` and
`pinned_models`.

![The model picker: agents left, models right](images/model-picker-dark.png)

![System → Agents & models](images/agents-models-dark.png)

## Before you start

Run the agent once in a terminal and sign in. Orqestra cannot sign in for
you. When an agent is not signed in, the turn ends with an error that says
so and how to sign in, for example *"Gemini CLI is not signed in: … (run
`gemini` once in a terminal and choose how to sign in)"*.

## Permissions

Each session has its own permission setting, in the row above the message
box.

**Claude Code**

| Setting | What happens |
|---|---|
| Manual | every tool that needs permission is asked in the app first |
| Auto edits | file edits run; commands are asked first |
| Edits + dev commands | edits and a list of build/test/lint/read-only git commands run; the rest is asked (the list is `claude_dev_commands` in `settings.json`) |
| Auto | Claude's own classifier decides; commands you ask for run, including push and deploy |

**Always** on an approval card adds Claude's suggested rule (for example
`Bash(npm run e2e:*)`) for the rest of that session.

**opencode**: "Config" follows the permission rules in your opencode config;
"Auto" passes `--auto` (approve everything not explicitly denied).

**pi / oh-my-pi**: print mode has no approval step. Read, bash, edit and
write run without asking; the app says so above the message box. Use them in
folders where that is acceptable.

**ACP agents**: when the agent's own rules say a tool needs permission, it
asks Orqestra and you answer on the same card as for Claude. What needs
asking is decided by the agent's config, not by Orqestra.

## Accounts (Claude Code)

Several Claude accounts can live side by side, each in its own config
folder:

```sh
claude                                  # ~/.claude      → profile "default"
CLAUDE_CONFIG_DIR=~/.claude-work claude # ~/.claude-work → profile "work"
```

Orqestra lists every `~/.claude-<name>` folder as an account, shows each
one's 5-hour and 7-day limits in the model picker (from `claude -p /usage`,
which uses no quota), and can switch a session to the account with the most
room. `orq accounts` prints the same from a terminal.

## The harness

Every agent gets a short text from Orqestra in its instructions
(`harness.go`): Claude Code and pi through `--append-system-prompt` on every
turn, opencode and ACP agents before the first message of a new session. It
tells the agent it runs inside Orqestra and how to draw a **panel** — stat
tiles, charts, tables, status lists — with an `orq-panel` code block (see
[panels](projects-and-boards.md#panels)).

Change the harness to teach every agent your own conventions.

## Adding an agent

**It speaks ACP?** Add one line in `agent/acp.go` and list it in
`agent.Runners()` (`agent/wire.go`):

```go
var Cursor = ACP{IDv: "cursor", NameV: "Cursor Agent", Bin: "cursor-agent",
	Args: []string{"acp"}, Login: "run `cursor-agent login` in a terminal"}
```

`ModelFlag` passes the chosen model on the command line (`"-m"`); without it
the model is set through the protocol. That is all: permissions, resume,
images and streaming come from the protocol.

**It has its own JSON stream?** Write a `Runner` (`agent/agent.go`):

```go
type Runner interface {
	ID() string
	Name() string
	Run(ctx context.Context, req Request, emit func(Event))
}
```

`Run` starts one turn, emits `Session`, `TextDelta`/`Text`, `Tool`,
`Denied`, and exactly one `Done` or `Error` last. `agent/pi.go` is a compact
example (a JSON-lines parser on top of `runLines`). Implement
`Binary() string` so the picker can hide it when it is not installed, and
`Models(ctx)` to list models. Add a fake CLI test like `agent/pi_test.go`
and, if you can, a case in `agent/live_test.go`.

New agents go at the **end** of `Runners()`: chats store the agent's ID, and
the picker shows them in that order.
