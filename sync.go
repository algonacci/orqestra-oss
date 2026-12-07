package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/cloudsync"
)

// Sync between devices through a self-hosted sync server (docs/sync.md):
// after each turn a chat and its agent session go up; every syncEvery the
// other devices' changes come down. A chat is leased to the device running a
// turn, and a session made elsewhere is restored locally before the agent
// resumes it. Nothing here runs until a server URL is set and the device
// signed in (account.go): a.sync stays nil.

const (
	syncEvery = 3 * time.Minute // 4 devices x 12 h open ≈ 960 index requests/day
	leaseTTL  = 30 * time.Minute
)

// startSync turns sync on with a configured client and schedules pulls.
func (a *app) startSync(c *cloudsync.Client) {
	a.sync = c
	a.syncGen++
	a.syncStatus, a.syncWarn = T("sinkron: ")+c.Device(), false
	a.pull()
	a.startRelay()
}

// syncJob is what a turn's goroutine does around the agent run. It captures
// everything it needs on the UI thread so the goroutine never reads chats.
type syncJob struct {
	client    *cloudsync.Client
	uid       string
	agentID   string
	session   string
	configDir string // Claude profile dir for restoring a session
	opencode  string // opencode binary for import
	piDir     string // pi's agent dir, where its sessions live
}

func (a *app) syncJob(ch *chat) syncJob {
	if a.sync == nil {
		return syncJob{}
	}
	dir, _ := a.configDirFor(ch)
	return syncJob{client: a.sync, uid: ch.uid, agentID: a.runnerOf(ch).ID(), session: ch.sessionID,
		configDir: claudeDir(dir), opencode: "opencode", piDir: cloudsync.PiAgentDir()}
}

// claudeDir is the config dir a Claude run uses: the profile's, else the
// inherited CLAUDE_CONFIG_DIR, else ~/.claude.
func claudeDir(profileDir string) string {
	if profileDir != "" {
		return profileDir
	}
	if d := os.Getenv("CLAUDE_CONFIG_DIR"); d != "" {
		return d
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude")
}

// before claims the chat and brings its session here. The lease is renewed
// while the turn runs, so a turn longer than leaseTTL keeps it; stop ends the
// renewal. A *cloudsync.HeldError means another device is running the chat.
func (j syncJob) before(ctx context.Context, req agent.Request) (stop func(), err error) {
	stop = func() {}
	if j.client == nil {
		return stop, nil
	}
	if err := j.client.Lease(ctx, j.uid, leaseTTL); err != nil {
		var held *cloudsync.HeldError
		if errors.As(err, &held) {
			return stop, held
		}
		return stop, nil // the network is not a reason to block local work
	}
	done := make(chan struct{})
	go func() {
		t := time.NewTicker(leaseTTL / 3)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-t.C:
				_ = j.client.Lease(ctx, j.uid, leaseTTL)
			}
		}
	}()
	stop = func() { close(done) }
	if err := j.restore(ctx, req); err != nil {
		stop()
		return func() {}, err
	}
	return stop, nil
}

func (j syncJob) restore(ctx context.Context, req agent.Request) error {
	if j.session == "" {
		return nil
	}
	switch j.agentID {
	case "claude":
		if _, ok := cloudsync.FindClaudeSession(j.configDir, j.session); ok {
			return nil
		}
		data, err := j.client.GetSession(ctx, j.uid, j.agentID, j.session)
		if err != nil {
			return fmt.Errorf(T("sesi Claude dari device lain belum bisa diambil: %v"), err)
		}
		_, err = cloudsync.RestoreClaudeSession(j.configDir, req.Dir, j.session, data)
		return err
	case "pi":
		if _, ok := cloudsync.FindPiSession(j.piDir, j.session); ok {
			return nil
		}
		data, err := j.client.GetSession(ctx, j.uid, j.agentID, j.session)
		if err != nil {
			return fmt.Errorf(T("sesi pi dari device lain belum bisa diambil: %v"), err)
		}
		_, err = cloudsync.RestorePiSession(j.piDir, req.Dir, j.session, data)
		return err
	case "opencode":
		data, err := j.client.GetSession(ctx, j.uid, j.agentID, j.session)
		if errors.Is(err, cloudsync.ErrNotFound) {
			return nil // made here and never uploaded: opencode has it
		}
		if err != nil {
			return fmt.Errorf(T("sesi opencode dari device lain belum bisa diambil: %v"), err)
		}
		return cloudsync.ImportOpencode(ctx, j.opencode, j.session, data)
	}
	return nil
}

func (j syncJob) after() {
	if j.client == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = j.client.Release(ctx, j.uid)
}

// pushChat uploads a chat body and its agent session after a turn.
func (a *app) pushChat(ch *chat) {
	if a.sync == nil || ch.uid == "" || ch.draft() {
		return
	}
	s := a.savedOf(ch)
	s.Running, s.Draft = false, "" // a draft stays on the device it was typed on
	body, err := json.Marshal(s)
	if err != nil {
		return
	}
	job := a.syncJob(ch)
	job.session = ch.sessionID
	client, updated := a.sync, ch.updated
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := client.PutChat(ctx, job.uid, updated, body)
		if err == nil && job.session != "" {
			err = uploadSession(ctx, client, job)
		}
		a.host.Update(func() { a.syncResult(err) })
	}()
}

func uploadSession(ctx context.Context, c *cloudsync.Client, j syncJob) error {
	var data []byte
	var err error
	switch j.agentID {
	case "claude":
		p, ok := cloudsync.FindClaudeSession(j.configDir, j.session)
		if !ok {
			return nil
		}
		data, err = os.ReadFile(p)
	case "pi":
		p, ok := cloudsync.FindPiSession(j.piDir, j.session)
		if !ok {
			return nil
		}
		data, err = os.ReadFile(p)
	case "opencode":
		data, err = cloudsync.ExportOpencode(ctx, j.opencode, j.session)
	default:
		return nil
	}
	if err != nil {
		return err
	}
	return c.PutSession(ctx, j.uid, j.agentID, j.session, data)
}

func (a *app) syncResult(err error) {
	if a.sync == nil {
		return
	}
	switch {
	case err == nil:
		a.syncStatus, a.syncWarn = T("sinkron: ")+a.sync.Device()+" · "+a.now().Format("15:04"), false
	case errors.Is(err, cloudsync.ErrStale):
		a.syncStatus, a.syncWarn = T("sinkron: versi lebih baru ada di device lain"), false
	default:
		a.syncStatus, a.syncWarn = T("sinkron gagal: ")+summary(err.Error(), 60), true
	}
}

// pull fetches the chats other devices changed and schedules the next pull.
func (a *app) pull() {
	if a.sync == nil || a.closed {
		return
	}
	client, since, me, gen := a.sync, a.syncSince, a.sync.Device(), a.syncGen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		changes, err := client.Pull(ctx, since)
		var got []savedChat
		onServer := map[string]bool{}
		for _, e := range changes.Chats {
			onServer[e.UID] = true
		}
		for _, e := range changes.Chats {
			if err != nil || e.Device == me {
				continue
			}
			body, gerr := client.GetChat(ctx, e.UID)
			var s savedChat
			if gerr != nil || json.Unmarshal(body, &s) != nil || s.UID != e.UID {
				continue
			}
			got = append(got, s)
		}
		a.host.Update(func() {
			a.syncResult(err)
			if err == nil {
				a.syncSince = changes.Now
				a.setHeld(changes.Leases)
				a.mergeRemote(got)
				a.pushTombstones() // deletions made while offline
				if since == 0 {
					a.backfill(onServer)
				}
				a.syncRecords()
			}
			// One loop per sign-in: a loop from before a sign-out stops here.
			a.after(syncEvery, func() {
				a.host.Update(func() {
					if gen == a.syncGen {
						a.pull()
					}
				})
			})
		})
	}()
}

// backfill sends the chats the server has never seen, on the first pull
// after start: sessions made before sync was set up would otherwise stay on
// their device until their next turn.
func (a *app) backfill(onServer map[string]bool) {
	if a.closed || a.quitting {
		return
	}
	for _, ch := range a.chats {
		if ch.empty() || ch.busy || ch.uid == "" || onServer[ch.uid] {
			continue
		}
		if _, gone := a.deleted[ch.uid]; gone {
			continue
		}
		a.pushChat(ch)
	}
}

// mergeRemote applies chats from other devices: newer ones replace a local
// copy that is not running; unknown ones are added. The list stays newest
// first.
func (a *app) mergeRemote(remote []savedChat) {
	if len(remote) == 0 || a.closed || a.quitting {
		return
	}
	cur := a.cur()
	changed := false
	for _, s := range remote {
		if s.Deleted {
			changed = a.dropDeleted(s) || changed
			continue
		}
		if t, ok := a.deleted[s.UID]; ok && !s.Updated.After(t.At) {
			continue // deleted here after this copy was written
		}
		idx := -1
		for j, r := range a.runners {
			if r.ID() == s.Agent {
				idx = j
			}
		}
		if idx < 0 || !validPermissions(s.Agent, s.Permissions) {
			continue
		}
		var local *chat
		for _, ch := range a.chats {
			if ch.uid == s.UID {
				local = ch
			}
		}
		if local == nil {
			a.nextChat++
			local = &chat{id: a.nextChat, uid: s.UID, status: N("Siap")}
			a.chats = append(a.chats, local)
			a.takeWaitingLinks(local)
		} else if local.busy || local.moving || !s.Updated.After(local.updated) {
			continue
		}
		local.agent, local.dir = idx, portableDir(s.Dir)
		local.sessionID, local.title, local.titleManual, local.updated = s.SessionID, s.Title, s.TitleManual, s.Updated
		local.usage, local.costUSD, local.turns = s.Usage, s.CostUSD, s.Turns
		local.permissions, local.model, local.account = s.Permissions, s.Model, s.Account
		local.allowRules, local.task = s.AllowRules, s.Task
		local.status = s.Status
		local.msgs, local.nextID, local.streaming = nil, 0, nil
		for _, m := range s.Messages {
			if m.Role >= roleUser && m.Role <= roleError {
				local.add(m.Role, m.Text, m.Tool)
			}
		}
		changed = true
	}
	if !changed {
		return
	}
	sort.SliceStable(a.chats, func(i, j int) bool { return a.chats[i].updated.After(a.chats[j].updated) })
	a.active = min(a.active, len(a.chats)-1) // the shown chat may have been deleted elsewhere
	for i, ch := range a.chats {
		if ch == cur {
			a.active = i
		}
	}
	a.persist()
}

// dropDeleted applies a tombstone from another device: the local copy goes
// unless it is running or was changed after the deletion.
func (a *app) dropDeleted(s savedChat) bool {
	if a.deleted == nil {
		a.deleted = map[string]tombstone{}
	}
	if t, ok := a.deleted[s.UID]; !ok || s.Updated.After(t.At) {
		a.deleted[s.UID] = tombstone{At: s.Updated, Synced: true}
	}
	for i, ch := range a.chats {
		if ch.uid != s.UID {
			continue
		}
		if ch.busy || ch.updated.After(s.Updated) {
			return false
		}
		a.chats = append(a.chats[:i:i], a.chats[i+1:]...)
		if len(a.chats) == 0 {
			a.openChat(ch.agent, ch.dir)
		}
		return true
	}
	return false
}

// setHeld keeps the leases other devices hold, from the last pull.
func (a *app) setHeld(leases []cloudsync.Lease) {
	a.held = map[string]cloudsync.Lease{}
	for _, l := range leases {
		if a.sync != nil && l.Device != a.sync.Device() {
			a.held[l.UID] = l
		}
	}
}

// heldBy reports another device running ch, as of the last pull or refusal.
func (a *app) heldBy(ch *chat) (cloudsync.Lease, bool) {
	l, ok := a.held[ch.uid]
	if !ok || a.now().UnixMilli() >= l.ExpiresMs {
		return cloudsync.Lease{}, false
	}
	return l, true
}

// refused undoes a turn another device holds: the prompt goes back into the
// composer instead of the transcript, and the chat is not pushed, so the
// holder's version is not overwritten by a turn that never ran.
func (a *app) refused(ch *chat, gen uint64, prompt string, held *cloudsync.HeldError) {
	if a.closed || gen != ch.gen {
		return
	}
	ch.finish()
	a.finishRun(ch, "stopped", held.Error())
	if n := len(ch.msgs); n > 0 && ch.msgs[n-1].role == roleUser && ch.msgs[n-1].text == prompt {
		ch.msgs = ch.msgs[:n-1]
	}
	if ch.input == "" {
		ch.input = prompt
	}
	ch.add(roleError, Tf("Chat ini sedang dijalankan di %s (sampai %s).", held.Device, held.Expires.Local().Format("15:04")), "")
	ch.status = "Sedang jalan di " + held.Device
	if a.held == nil {
		a.held = map[string]cloudsync.Lease{}
	}
	a.held[ch.uid] = cloudsync.Lease{UID: ch.uid, Device: held.Device, ExpiresMs: held.Expires.UnixMilli()}
	ch.focus = ch == a.cur()
	a.persist()
}

// otherHome is the home folder at the start of a path from any OS: macOS,
// Linux, or Windows (with / or \).
var (
	otherHome = regexp.MustCompile(`^(?:[A-Za-z]:)?[/\\](?:Users|home)[/\\][^/\\]+(?:[/\\]|$)`)
	pathSep   = regexp.MustCompile(`[/\\]+`)
)

// portableDir maps a folder from another device onto this one: a folder
// under that device's home folder becomes the same folder under this one's
// (keep repos at the same place relative to home on every device). Other
// paths are kept as they are.
func portableDir(dir string) string {
	m := otherHome.FindString(dir)
	if m == "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return dir
	}
	rest := pathSep.Split(dir[len(m):], -1)
	return filepath.Join(append([]string{home}, rest...)...)
}
