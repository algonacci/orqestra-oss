# Using Orqestra

## The window

```
┌──┬──────────────┬──────────────────────────────────┬────────────┐
│⌂ │ Room sidebar │ Main area                        │ Inspector  │
│◉ │              │                                  │ (⌘I, off   │
│▦ │              │                                  │  by default)│
│▤ │              │                                  │            │
│✎ │              │                                  │            │
│⚙ │              │                                  │            │
└──┴──────────────┴──────────────────────────────────┴────────────┘
 status bar: agents running · today's cost and runs
```

- **Rail** (far left): one icon per room. A dot means something waits there:
  orange for an approval, the accent color for a running agent. Clicking a
  room reopens the page you last had open in it.
- **Room sidebar**: only that room's pages. ⌘B hides it.
- **Inspector**: details of what is selected and where you link it to
  entities, domains and projects. ⌘I opens and closes it.
- **Title bar**: back/forward (⌘[ / ⌘]), breadcrumb, entity scope, search
  and commands (⌘K), Inbox.

## Rooms

| Room | Pages |
|---|---|
| **Home** | Quick Launch, Command Center, Inbox, My work |
| **Agents** | Sessions (with the session list in the sidebar), Agents, Runs |
| **Operations** | one page per operational domain |
| **Work** | Projects, Tasks, Calendar, and the boards of your projects |
| **Knowledge** | Workflows, Knowledge base |
| **System** | Settings, Entities, Operational domains |

Pages that are not built yet say so instead of showing made-up data.

## Sessions

A session is one conversation with one agent in one folder. The sidebar of
the Agents room groups them:

- **Needs approval** — the agent is waiting for you
- **Running** — a turn is in progress
- **Sessions** — the rest, newest first. Pin a working folder with **Add folder**
  to group its sessions and start another session there.

Untouched sessions stay out of the list. An ACP agent can supply a title
after its first reply. Renaming a session in the sidebar locks in your title.

In a session:

- **Enter** sends, **Shift+Enter** makes a new line, **⌘.** stops the turn.
- **Type @ or /** to complete a working-folder file or an installed skill.
  Use the arrow keys to choose and Tab or Enter to insert the suggestion.
- **Paste or drop images** to send them with the message (agents that accept
  images: see [agents](agents.md)).
- **Sending while the agent works**: Claude Code reads the message at its
  next step. Other agents get it as the next turn; it waits in a queue
  above the message box.
- **Model and agent** — the pill under the message box. Changing the agent
  of a session that already has history starts a new session. Switching Claude
  accounts keeps the session and copies its transcript to the other profile.
  Use **Continue in** to carry a draft brief to another agent.
- **Delete** — right-click the session in the sidebar, or ⌘K → "Delete this
  session…". This removes it from Orqestra; the agent's own session files
  are not touched. **Settings → Data** can remove all idle sessions in one
  confirmation. Deletions propagate to synced devices.

## Approvals, Inbox and the Command Center

When an agent asks for permission, you see it in three places: the card above
the message box, the Command Center ("Needs you"), and a desktop
notification. Answering any of them answers the agent.

The **Inbox** collects what happened while you were looking elsewhere:
approvals, failed runs, finished runs. Click an item title to read its full
Markdown, then mark it done.

The **Command Center** is the landing page: what needs you, agent activity
(one row per session with its last run), recent events, operational health
(agents running, runs and cost today, Claude account limits), active
projects and sessions per domain.

## Entities, domains and scope

- An **entity** is a company, client or brand you work for. Create them in
  System → Entities. Each can have a context folder and a main chat that
  starts in it.
- An **operational domain** is an area of work (Sales, Development, Customer
  Success…). Eight come seeded; rename, reorder, archive or add your own in
  System → Operational domains.
- Link a session to entities, domains and projects in the **Inspector**.
- The **entity scope** (title bar) filters every view to one entity.

## Clients and tasks

- A **client** is an outside party you do projects for. Add them in
  Work → Clients; a project can have a client, and its primary entity is
  the business doing the work. Removing a client keeps its projects, tasks
  and sessions.
- A **task** is typed in Work → Tasks and saved with Enter. It starts with
  nobody on it; after you have talked it through, open it and tag yourself
  or an agent. The client and project filters are set on new tasks.
- Tasks show as a **board** by status (right-click a card to move it) or a
  **list**. A task's page has its description, due date (YYYY-MM-DD),
  status, priority, project and client.
- **Work on it with an agent** opens a session in the project's folder with
  the task as the draft message, linked to its project and client; the
  agent is tagged and the task moves to In progress. The task lists its
  sessions.
- **My work** (Home) lists tasks tagged to you and tasks nobody is on yet;
  **Calendar** lists open tasks by due date, late ones first.

![Tasks as a board](images/tasks-board-dark.png)

## Runs

Every turn of every agent is a run: agent, model, account, tokens, cost when
the agent reports it, and how it ended. Agents → Runs lists them; the status
bar sums today's.

## Keyboard

| Keys (macOS; Ctrl elsewhere) | Does |
|---|---|
| ⌘K | search and run any command |
| ⌘N | new agent session |
| ⌘O | choose the session's folder |
| ⌘. | stop the agent |
| ⌘0 / ⌘1 / ⌘2 / ⌘3 | Quick Launch / Command Center / Inbox / Sessions |
| ⌘[ / ⌘] | back / forward |
| ⌘B | show or hide the room sidebar |
| ⌘I | show or hide the Inspector |
| ⌘J | cycle system / light / dark theme |
| ⌘/ | keyboard shortcuts |
| ⌘W | close the window (asks first while an agent is working) |
