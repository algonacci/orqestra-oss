# Roadmap

Where this starter is going. It is a direction, not a promise; order may
change.

## The idea

Coding agents are good at doing work. What is missing is the place around
them: which agent is working on what, for whom, what is waiting for you,
what it cost, whether the thing it changed is healthy. Orqestra is that
place, on your desktop, with the agents you already pay for and trust.

Three rules guide it:

1. **The agent stays the agent.** Orqestra drives CLIs; it does not
   reimplement them or hide their configuration.
2. **Numbers come from sources, not from models.** Dashboards are commands;
   agents may write the command, never the figure.
3. **Local first.** Your data is a file on your machine. Anything that leaves
   it is an explicit choice you add.

## Now

- Sessions across Claude Code, opencode, pi/omp and ACP agents, with
  approvals in the app
- Rooms, Command Center, Inbox, runs and cost
- Entities, domains, projects with `orqestra.json`, status checks, links
- Boards and `orq-panel` panels
- Clients, tasks (board and list, tag yourself or an agent, work on a task
  in an agent session), My work, Calendar
- English and Indonesian, eleven themes
- `orq` CLI with one event format

## Next

- **Assigning tasks to people** — needs a user list, so a backend
- **Calendar** — project milestones next to task due dates
- **More agents** — Copilot CLI, Amp, Droid, as their headless or ACP modes
  settle
- **A notes folder setting** — opt-in "write what you learned" after a
  session, reviewed as a diff before it is committed
- **Installers for Linux and Windows** like the macOS one
- **Plural forms** in translations ("1 session" / "2 sessions")

## Later

- **Agent profiles** — name, role, runtime, model, account, skills and
  permission policy per context
- **Workflows** — triggers, agent steps, human approval steps, schedules,
  with a history of runs
- **Knowledge** — a read-only index of your notes per entity and domain
- **Long-running agent processes** — keeping an ACP agent alive across
  turns instead of one process per turn

## Not planned for the starter

- A hosted service (sync is self-hosted and optional: [sync.md](sync.md))
- Its own model provider or API keys
- Telemetry

Want something on this list sooner? Open an issue describing what you would
use it for, or send a pull request.
