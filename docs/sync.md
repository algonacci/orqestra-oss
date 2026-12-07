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
   (`http://localhost:8787` works for a local `wrangler dev`). Plain `http://`
   is accepted only for localhost, a private or Tailscale/CGNAT IP, or a
   `.local` name; anything else must be `https://`, since the device token
   would otherwise cross the internet in the clear.
3. **Connect**. The first computer to reach a brand-new server becomes its
   owner, and needs nothing else: no email, no account. Orqestra asks
   `GET /auth/status`, claims the server with `POST /auth/claim`, and keeps
   the device token it gets back. If the server sets `SETUP_CODE`, type that
   code first; the server refuses a claim without it. A server reached on a
   public host and set up without `SETUP_CODE` refuses the claim outright:
   set the secret on the server, then type the code here.
4. On a server that already has an owner, **Email**: the address the server
   lets in (`OWNER_EMAIL`, or an address invited from `/web/users`), then
   **Send sign-in link**, and click the link in the email. Orqestra signs in
   by itself once the link is clicked; there is no code to copy.

The device's name on the server is this computer's short host name (letters,
digits, `-`, `_`, `.`), or `device` if it has none. It is saved with the URL in
`sync.json` in Orqestra's configuration folder
(`~/Library/Application Support/orqestra` on macOS, `~/.config/orqestra` on
Linux, `%AppData%\orqestra` on Windows); edit `"device"` there before signing
in to choose another name. The device's own token is kept next to it in
`sync-token` (mode 0600), never in `sync.json`.

**Sign out of this device** revokes the token on the server and turns sync
off. Local data stays; signing in again sends it all again.

### Pair a phone with a QR code

Settings → Sync has a **Pair phone (QR)** button; the code appears only after
you click it. It asks the server for a pairing request, shows it as a QR with
a countdown (two minutes), and polls the server every two seconds:

1. In the phone app, tap **Scan QR** and scan the code.
2. The desktop says which device wants in, with a six-character check code,
   and offers **Allow** or **Deny**. The phone shows the same code: compare the
   two before you allow. The code is derived from the phone's own secret, so a
   code photographed off the QR screen tells you nothing about who is asking.
3. A code nobody scans renews itself twice (about six minutes), then the panel
   closes and the button says **Show QR again**. **Hide QR** closes it at once.
4. After you allow, the panel closes and the device list picks up the phone.

The QR holds no long-lived secret, only a poll token that dies with the
request; the phone gets its own device token through the usual sign-in poll.
The same panel lists the other devices signed in to your account, with
**Revoke** for each.

The phone app can also sign in by hand with the server URL and email, as
before.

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
and sign in with the same server URL and email, or by scanning the QR code
from a signed-in desktop (**Pair phone (QR)** above). The phone runs no agent;
it talks to your desktops through the server:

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
