# Native Windows setup

Orqestra builds as a native Windows application. Install the agent CLIs
separately: having an agent's desktop app installed does not necessarily
provide its headless CLI or ACP adapter.

## Install and sign in to agents

Use the vendors' current installation instructions:

- [Claude Code](https://code.claude.com/docs/en/setup): `winget install Anthropic.ClaudeCode`, then `claude auth login`.
- [OpenCode](https://opencode.ai/docs/): `npm install -g @opencode/cli`. Sign in with `opencode auth login` when required by the provider; existing global provider configuration is used as usual.
- [Codex ACP](https://github.com/agentclientprotocol/codex-acp): `npm install -g @agentclientprotocol/codex-acp`. The adapter uses the Codex/ChatGPT sign-in and is separate from the Codex desktop app.
- [Cursor CLI](https://cursor.com/docs/cli/installation): use the native Windows PowerShell installer, then `cursor-agent login`. The Cursor editor alone does not supply this ACP server.

Recent npm versions can skip OpenCode's required postinstall script. If npm
reports this, allow only that package's script:

```powershell
npm rebuild --global --allow-scripts=@opencode/cli @opencode/cli
```

Restart Orqestra after installing an agent. At startup it reads the current
per-user Windows PATH, in addition to the inherited environment and common
CLI directories. This also covers CLIs installed after the desktop launcher
started. It resolves npm `.cmd` entry points directly to Node or the native
binary, and Cursor's Windows launcher to its bundled Node runtime, keeping
ACP stdin attached without passing prompts through a command shell.
Agent runs and model/authentication queries use hidden console processes,
so sending a message does not open PowerShell or Command Prompt windows.

## Build and install

Use the Go version required by `go.mod` or newer:

```powershell
go test ./...
go tool mygo vet .
go tool mygo build
```

The build produces `Orqestra.exe` and a versioned setup executable under
`build/windows-amd64/` (or the directory for the selected architecture).
MyGo downloads NSIS when needed to create the installer. Quit Orqestra
before updating an existing installation.

The installer installs per user and adds a Start Menu shortcut. A silent
installation uses `/S` and does not automatically create a desktop shortcut.
Application data remains under `%AppData%\orqestra\`.

## Race tests

Go's Windows race detector requires CGO and a compatible C compiler, such
as MinGW-w64 GCC. Put the compiler on PATH before running:

```powershell
$env:CGO_ENABLED = '1'
$env:CC = 'gcc'
go test -race ./...
```

If `go tool mygo vet .` has already passed separately, `-vet=off` can avoid
repeating vet during the race run. It does not disable the race detector.

Windows file modes do not implement Unix `0600` permissions. The tests keep
those exact permission assertions on Unix and check the corresponding files
exist on Windows; they do not claim to audit Windows ACLs.
