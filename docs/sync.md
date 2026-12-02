# Sync and the phone app (optional, self-hosted)

Orqestra works fully on one machine without any of this. Sync is for people
who use Orqestra on several computers, or want to answer approvals and send
messages from their phone. There is **no default server**: you run your own,
and until you type its URL in Settings → Sync, Orqestra makes no request to
any server.

The pieces:

| Repo | What it is |
|---|---|
| [`orqestra-oss`](https://github.com/algonacci/orqestra-oss) (this one) | the desktop app; Settings → Sync |
| [`orqestra-sync-oss`](https://github.com/algonacci/orqestra-sync-oss) | the sync server: a Cloudflare Worker with D1 and R2, email sign-in through Resend |
| [`orqestra-mobile-oss`](https://github.com/algonacci/orqestra-mobile-oss) | the phone app (Flutter): approvals, messages and new chats from your phone |

## 1. Run the server

Follow the README of
[`orqestra-sync-oss`](https://github.com/algonacci/orqestra-sync-oss). In
short: fork it, create a D1 database and an R2 bucket in your own Cloudflare
account, copy `wrangler.toml.example` to `wrangler.toml` and fill in your IDs,
apply the SQL files, set the secrets (`OWNER_EMAIL`, `RESEND_API_KEY`,
`EMAIL_FROM`) and run `wrangler deploy`. `GET /health` answers once it runs.
The free Cloudflare plan is enough for one person with a few devices; the
server README has the numbers.

For a try-out without email, `wrangler dev` with `EMAIL_DEV=1` keeps sign-in
emails in a dev outbox (`/dev/outbox`) instead of sending them.

## 2. Sign in on each computer

1. Settings → Sync.
2. **Server URL**: your Worker's URL, e.g. `https://sync.example.com`
   (`http://localhost:8787` works for a local `wrangler dev`).
3. **Email**: the address the server lets in (`OWNER_EMAIL`).
4. **Send sign-in link**, then click the link in the email. Orqestra signs
   in by itself once the link is clicked; there is no code to copy.

The device's name on the server is this computer's short host name (letters,
digits, `-`, `_`, `.`), or `device` if it has none. It is saved with the URL in
`sync.json` in Orqestra's configuration folder
(`~/Library/Application Support/orqestra` on macOS, `~/.config/orqestra` on
Linux, `%AppData%\orqestra` on Windows); edit `"device"` there before signing
in to choose another name. The device's own token is kept next to it in
`sync-token` (mode 0600), never in `sync.json`.

**Sign out of this device** revokes the token on the server and turns sync
off. Local data stays; signing in again sends it all again.

## What syncs

| What | How |
|---|---|
| Chats (transcripts) and the agent's own session files (Claude Code, pi, opencode) | after each turn; other devices pull every 3 minutes, and a session made elsewhere is restored before the agent resumes it |
| Who is running a chat | a chat is leased to the device running a turn; another device shows "Running on …" and gives your prompt back instead of running it twice |
| Deleted chats | a tombstone removes them on the other devices, with their session copies on the server |
| Entities, domains, projects, tasks, finished runs, events, Inbox items, and which entities/domains/projects each session works for | as records, on the same 3-minute cadence; the newer change wins |

Not synced: clients, composer drafts, approval items (they belong to the
agent process waiting on one device), runs still running, and deleting a
record (archive it instead).

Folders: a path under another device's home folder (macOS, Linux or
Windows) becomes the same path under this device's home folder. Keep your repos at the same place relative to home on
every device and project folders just work.

Two devices that each created the same domain key or entity slug before their
first sync settle on one ID. Two projects with the same name (same entity)
are merged into the oldest one: the copies are archived, never deleted, and
their tasks and session links move to the kept project.

## The phone app

Install [`orqestra-mobile-oss`](https://github.com/algonacci/orqestra-mobile-oss)
and sign in with the same server URL and email. The phone runs no agent; it
talks to your desktops through the server:

- **Approvals.** When an agent on a signed-in desktop asks for permission,
  the request also appears on the phone. Allow or deny there (allow once,
  never "always"); the first answer wins, desktop or phone. The desktop asks
  the server for the phone's answer every 3 seconds, only while a request is
  open.
- **Messages.** Send a message to an existing chat; the device that last
  wrote that chat runs it, queued like typing during a turn if the chat is
  busy.
- **New chats.** Start a chat in a project on a device you pick, with an
  agent installed there. The folder is the project's context folder **on that
  device**; if the project has none there, the request fails and no agent
  starts.

Desktops ask for phone requests every 15 seconds while the app is open and
signed in. Everything the phone did is recorded in the desktop's events as
`mobile:<device_id>`, never as you.

## Testing against a local server

With `wrangler dev` (`EMAIL_DEV=1`, an `OWNER_EMAIL`) running:

```sh
ORQ_AUTH_URL=http://localhost:8787 ORQ_AUTH_EMAIL=you@example.com go test -run Worker .
ORQESTRA_SYNC_URL=http://localhost:8787 ORQESTRA_SYNC_TOKEN=<a device token> go test ./cloudsync -run Worker
```

Without those variables the tests use in-process fakes of the server.
