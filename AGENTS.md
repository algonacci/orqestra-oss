# Working on Orqestra OSS

Instructions for coding agents (Claude Code, opencode, pi, Codex, …) working
in this repository. Humans: see [docs/](docs/README.md).

## What this is

A Go + [MyGo](https://mygo.egoist.dev) desktop app that runs coding-agent
CLIs headless and shows their sessions, approvals, runs, projects and
dashboards. Local first: SQLite; optional sync with a self-hosted server
(`cloudsync/`, [docs/sync.md](docs/sync.md)) that is off and makes no
network request until a server URL is set. Never add a default server URL.
Architecture: [docs/architecture.md](docs/architecture.md).

## Commands

```sh
go test ./...          # all tests; -race before installing
go vet ./...
go tool mygo vet .     # MyGo view/lifetime checks
gofmt -l .             # must print nothing
go tool mygo dev       # run the app with live reload
```

Native smoke test (opens real windows; macOS/Linux desktop session):

```sh
go build -tags e2e -o "$TMPDIR/orqestra-e2e" . && python3 scripts/native_smoke.py "$TMPDIR/orqestra-e2e"
```

## Rules

- **UI thread.** Views (`func (a *app) …(c *ui.Context, …)`) only read state
  and draw. Never do I/O in a view. Run slow work in a goroutine and apply
  the result with `a.host.Update(func() { … })`.
- **State in `app`,** not in UI elements; elements are rebuilt every frame.
- **Database writes** through `a.write` / `a.record`, never directly from a
  view.
- **Navigation** only through `a.navigate(route{…})`.
- **Text.** Every visible string is Indonesian source text wrapped in
  `T("…")`, `Tf("…", args)` or `N("…")`, with its English added to an
  `i18n_en*.go` file. `TestEveryTextHasEnglish` enforces it. Text sent to
  agents is plain English, not wrapped. Do not compare displayed text; keep
  a separate flag or the source value.
- **Colors** come from the palette (`p.text`, `p.accent`, …), never literals,
  so every theme works.
- **Agents.** A runner emits exactly one `Done` or `Error` last. Add new
  agents at the end of `agent.Runners()`.
- **Tests** for behaviour changes: `ui.NewTester(a.view, w, h)` with
  `newTestApp(...)` for UI, fake CLIs for agents (see `agent/acp_test.go`,
  `agent/pi_test.go`). Tests look for Indonesian text.
- Keep the repo free of real business data, hostnames and credentials.
