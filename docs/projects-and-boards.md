# Projects, boards and panels

## Projects

A project is work for one entity, in one or more domains, with its own
**context folder**: a folder (usually in a notes or docs repo) whose
`CLAUDE.md` / `AGENTS.md` tell an agent what the project is. Create projects
in Work → Projects, then set the context folder in the Inspector.

A project page has:

- **Support chat** — one long-running session in the context folder. Paste a
  customer's question, the agent answers with the project's context.
- **Development sessions** — new sessions in the project's repository
  (`dev_dir` below), when that repository is on this machine.
- **Status** — read-only checks you define, run when you press **Check now**.
- **Links** — the project's dashboards, admin pages, repositories.
- **Boards** — the project's own dashboards (below).

### `orqestra.json`

Put an `orqestra.json` in the context folder. It lives in git with the
folder, so every machine that has the folder gets the same project setup.

```json
{
  "version": 1,
  "description": "Customer portal for Acme",
  "dev_dir": "~/code/acme-portal",
  "links": [
    {"label": "Production", "url": "https://portal.example.com"},
    {"label": "Repository", "url": "https://github.com/acme/portal"}
  ],
  "checks": [
    {"label": "HTTP", "command": "curl -s -o /dev/null -w '%{http_code}' https://portal.example.com"},
    {"label": "Disk", "command": "ssh portal 'df -h / | tail -1'"}
  ],
  "boards": [
    {"id": "growth", "title": "Growth", "description": "Signups and revenue",
     "command": "sh boards/growth.sh", "refresh_minutes": 60}
  ]
}
```

| Field | Meaning |
|---|---|
| `description` | shown under the project's name |
| `dev_dir` | the code repository; development sessions start there |
| `links` | label + URL |
| `checks` | label + shell command; the output is shown, a non-zero exit is a failure, 30 s timeout |
| `boards` | dashboards, below |

Checks and boards run **on this machine, with your user**, through `sh -c`.
Keep them read-only: checks run when you press Check now, boards when you
open a stale board or press Refresh.

## Boards

A board is a dashboard whose numbers come from a command, not from an agent.
The command prints one panel document (JSON, below) on stdout; Orqestra runs
it from the project's context folder, draws the result, and keeps the last
good result on disk, so the board opens at once and refreshes in the
background when it is older than `refresh_minutes` (default 60).

| Field | Meaning |
|---|---|
| `id` | stable ID within the project |
| `title`, `description` | shown in the sidebar (Work room) and on the page |
| `command` | prints a panel document on stdout; stderr is ignored unless it fails |
| `refresh_minutes` | how old a result may be before it is refreshed |

If a refresh fails, the page shows what failed and keeps the last good
result below it. **Change with an agent** on a board opens a Claude Code session
in the context folder with a draft that explains how the board is made;
finish the sentence with what you want changed.

A typical board command is a small script around a read-only query:

```sh
#!/bin/sh
# boards/growth.sh — prints one orq-panel document
psql "$READONLY_URL" -X -q -At -f boards/growth.sql
```

where the SQL builds the JSON itself (`json_build_object`, `json_agg`).

## Panels

The same JSON format is used by boards and by agents. An agent draws a panel
by writing a fenced code block with the language `orq-panel`; the transcript
renders it instead of showing the JSON.

````markdown
```orq-panel
{"title": "This week", "panels": [
  {"type": "stats", "items": [
    {"label": "Revenue", "value": "$3,900", "hint": "39 purchases", "tone": "ok"},
    {"label": "Churned", "value": "4", "tone": "warn"}]},
  {"type": "bar", "title": "Purchases per week", "stacked": true, "format": "int",
   "x": ["Oct 13", "Oct 20"],
   "series": [{"name": "New", "values": [5, 8]}, {"name": "Repeat", "values": [0, 1]}]},
  {"type": "line", "title": "Active per day", "x": ["Nov 1", "Nov 2", "Nov 3"],
   "series": [{"name": "Active", "values": [12, null, 14]}]},
  {"type": "table", "title": "Top buyers", "columns": ["Buyer", "Total"],
   "align": ["left", "right"], "rows": [["ab•••@example.com", "$200"]],
   "empty": "No buyers yet"},
  {"type": "status", "title": "Services", "items": [
    {"label": "API", "state": "ok", "detail": "200 in 120 ms"}]},
  {"type": "text", "title": "Notes", "body": "Any **Markdown**."}
]}
```
````

A document is `{"title", "subtitle", "generated_at", "panels": [...]}`; a
single panel object or a plain list of panels is accepted too.

| `type` | Fields |
|---|---|
| `stats` | `items`: `label`, `value` (already formatted text), `hint`, `tone` |
| `bar` | `x` (labels), `series` (`name`, `values`), `stacked`, `format` |
| `line` | `x`, `series`, `format` — one series is drawn as an area |
| `table` | `columns`, `align` (`left`/`right`/`center`), `rows` (formatted cells), `empty` |
| `status` | `items`: `label`, `state`, `detail` |
| `text` | `body` (Markdown) |

- `tone` / `state`: `ok`, `warn`, `danger`, `idle`.
- `format` (charts' values and axes): `int`, `float`, `usd`, `idr`.
- `null` in `values` is a missing point, not zero.
- Any panel can set `"width": "half"` or `"full"`; on a wide window two half
  panels sit side by side.

A broken block shows *"Panel cannot be shown: …"* with the reason, so the
agent (or you) can fix it.

Numbers in a panel are only as true as their source. The harness tells
agents to show only numbers they measured or queried and to say where they
came from; boards make that structural, since the command, not the agent,
produces the numbers.


## Interactive responses

In an assistant reply, a fenced `openui` block can show native choices,
forms, charts, or progress. Selecting a choice or submitting a form sends
its text as your next message in that session. Your composer draft stays
where you left it.
