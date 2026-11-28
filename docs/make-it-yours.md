# Make it yours

This is a starter, not a product. The intended use is: fork it, and turn it
into **your** operations app — your companies, your projects, your agents,
your conventions, written straight into the code where that is simpler than
a setting.

## A path that works

1. **Fork and rename.** `mygo.json`: `name`, `identifier` (reverse domain
   you own), `icon` (a 1024×1024 PNG). If you will run your build next to
   another Orqestra on the same machine, also rename the data folder
   (`"orqestra"` in `settings.go`, `database.go`, `history.go`, `attach.go`)
   so the two do not share a database.
2. **Teach your agents your rules.** `harness.go` is appended to every
   agent's instructions. Add the conventions you would otherwise repeat in
   every chat: where your notes live, how you name things, what must never
   be done without asking.
3. **Hardcode your world.** Seed your entities and domains in
   `store/store.go` (`SeedDomains`, `seed`), or keep them as data and create
   them once in the app. Put an `orqestra.json` in each project's context
   folder (see [projects](projects-and-boards.md)).
4. **Build the boards you look at every day.** One command per board that
   prints panel JSON from a read-only source.
5. **Add the agents you use** ([how](agents.md#adding-an-agent)) and drop the
   ones you do not from `agent.Runners()`.
6. **Pick your defaults**: language (`defaultLang` in `i18n.go`), theme
   (`defaultSettings` in `settings.go`), permission defaults per agent
   (`permissions.go`), the dev command allowlist (`agent.DevCommands`).

## Things people add

- **A notes workflow** — a command that asks the agent to write what it
  learned in a session into your notes repo, and shows you the diff before
  committing.
- **More rooms or pages** — a route in `route.go` (`viewID`, `spaceOf`,
  `navSections`), a view function, a case in `mainView` (`shell.go`).
- **Integrations as boards** — anything with a CLI or an HTTP API can feed a
  board: billing, analytics, uptime, queues.
- **Sync** — this starter is local on purpose. If you need several machines,
  start with git for project manifests and backups of `orqestra.db`; a sync
  service is a separate project.

## Keep it healthy

- `go test ./...` and `go tool mygo vet .` before you install.
- Every visible text goes through `T("…")` with an English entry, or the
  i18n test fails (see [architecture](architecture.md#language)).
- `scripts/install-macos.sh` refuses to install an uncommitted tree, runs the
  tests and the native smoke test, backs up the database, then installs; use
  it instead of copying a bundle by hand.
