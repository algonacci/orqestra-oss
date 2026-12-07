package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/egoist/mygo/ui"
)

type role int

const (
	roleUser role = iota
	roleAssistant
	roleTool
	roleNotice
	roleError
)

type message struct {
	id     int
	role   role
	text   string
	tool   string
	images []string // attachment paths (images and documents) sent with a user message
	// queued: sent while the agent worked and not delivered yet; it goes
	// out with the next turn (followup.go).
	queued bool
}

// chat is one conversation with one agent. The agent keeps the real history
// in its own session; Orqestra keeps what it showed and the session ID to
// continue with. Each chat runs its own turn, so several agents can work in
// parallel while the user reads or writes in another chat.
type chat struct {
	id          int
	agent       int // index into app.runners
	dir         string
	sessionID   string
	title       string
	titleManual bool
	moving      bool
	suggestSel  int
	suggestOff  string
	updated     time.Time
	msgs        []*message
	nextID      int
	input       string
	list        ui.ListState
	usage       agent.Usage
	costUSD     float64
	turns       int
	status      string
	permissions agent.Permissions
	model       string // agent --model value; empty = the agent's configured default
	account     string // Claude profile name; empty = the inherited CLAUDE_CONFIG_DIR
	uid         string // global ID for sync between devices
	// allowRules are Claude permission rules the owner allowed for the rest
	// of this chat ("Izinkan terus"); pending is the prompt being asked now.
	allowRules []string
	pending    *pendingApproval
	asking     *pendingAsk // a question or plan the agent waits on (asks.go)
	// busy is true while a turn runs; gen tags its events so a stopped turn
	// cannot write into the chat.
	busy   bool
	gen    uint64
	cancel context.CancelFunc
	// streaming is the assistant message deltas append to; nil until the
	// first text of a turn, and again after a tool call breaks the text.
	streaming *message
	focus     bool
	// entities and domains are the session's business context (IDs), set in
	// the Inspector; local to this device in phase 1.
	entities, domains, projects []string
	clients                     []string // client IDs
	task                        string   // the task this session works on, "" none
	// attach are files waiting to go with the next message (attach.go).
	attach    []string
	attachErr string
	// During a Claude turn, follow-ups go to the running process; each
	// sent one is tracked until the turn ends (followup.go).
	followups  chan agent.Followup
	sentDuring []sentFollowup
	// run is the ID of the turn running now ("" when idle); runBase and
	// runUsage are the session totals when it started, to get its own share.
	run      string
	runBase  float64
	runUsage agent.Usage
	// turnStart is the first message of the running turn.
	turnStart int
}

func defaultDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "."
	}
	if d := filepath.Join(home, "Documents", "GitHub"); isDir(d) {
		return d
	}
	return home
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func expandHome(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func (ch *chat) add(r role, text, tool string) *message {
	ch.nextID++
	m := &message{id: ch.nextID, role: r, text: text, tool: tool}
	ch.msgs = append(ch.msgs, m)
	return m
}

func (ch *chat) empty() bool { return len(ch.msgs) == 0 }

func (ch *chat) draft() bool {
	return ch.empty() && strings.TrimSpace(ch.input) == "" && len(ch.attach) == 0 &&
		ch.sessionID == "" && !ch.busy && ch.pending == nil && ch.task == "" &&
		!ch.titleManual && len(ch.entities)+len(ch.domains)+len(ch.projects)+len(ch.clients) == 0
}

// cur is the chat the main area shows.
func (a *app) cur() *chat { return a.chats[a.active] }

func (a *app) runnerOf(ch *chat) agent.Runner { return a.runners[ch.agent] }

// anyBusy reports a turn running in any chat: quitting would stop it.
func (a *app) anyBusy() bool {
	for _, ch := range a.chats {
		if ch.busy {
			return true
		}
	}
	return false
}

func (a *app) canSend() bool {
	ch := a.cur()
	return !a.closed && !a.quitting && !ch.moving && (strings.TrimSpace(ch.input) != "" || len(ch.attach) > 0)
}

// send starts one agent turn with the composer text. Events come back on the
// agent's goroutine and are applied on the UI thread through host.Update,
// tagged with the chat's generation.
func (a *app) send() {
	if !a.canSend() {
		return
	}
	ch := a.cur()
	prompt := strings.TrimSpace(ch.input)
	images := ch.attach
	if prompt == "" {
		prompt = "See the attachment."
	}
	if ch.busy {
		ch.input, ch.attach, ch.attachErr = "", nil, ""
		a.sendDuring(ch, prompt, images)
		return
	}
	if dir := expandHome(ch.dir); !isDir(dir) { // keep the draft: nothing was sent
		ch.add(roleError, Tf("Folder kerja tidak ada: %s", dir), "")
		a.persist()
		return
	}
	ch.input, ch.streaming = "", nil
	ch.add(roleUser, prompt, "").images = images
	ch.attach, ch.attachErr = nil, ""
	a.startTurn(ch, prompt, images)
}

// startTurn runs one agent turn for prompt, already shown in the transcript.
func (a *app) startTurn(ch *chat, prompt string, images []string) {
	dir := expandHome(ch.dir)
	if !isDir(dir) {
		ch.add(roleError, Tf("Folder kerja tidak ada: %s", dir), "")
		a.persist()
		return
	}
	if !ch.titleManual && (ch.title == "" || (provisionalTitle(ch.title) && !provisionalTitle(prompt))) {
		ch.title = summary(prompt, 48)
	}
	ch.streaming = nil
	ch.updated = a.now()
	ch.turnStart = len(ch.msgs)
	ch.gen++
	gen := ch.gen
	ctx, cancel := context.WithCancel(context.Background())
	ch.cancel, ch.busy = cancel, true
	r := a.runnerOf(ch)
	ch.status = r.Name() + N(" sedang bekerja…")
	permissions := ch.permissions // worker owns a copy; chats never share options
	configDir, err := a.configDirFor(ch)
	if err != nil {
		ch.finish()
		ch.add(roleError, err.Error(), "")
		ch.status = N("Gagal")
		return
	}
	a.startRun(ch, prompt)
	agentPrompt, images := splitAttachments(prompt, images)
	req := agent.Request{Images: images, Prompt: agentPrompt, Dir: dir, SessionID: ch.sessionID, Model: ch.model, ConfigDir: configDir, Permissions: &permissions,
		System: harnessPrompt}
	if r.ID() == "claude" {
		if permissions.ClaudeCommands {
			req.AllowedTools = a.prefs.devCommands()
		}
		req.AllowedTools = append(req.AllowedTools, ch.allowRules...)
		req.Approve = a.approver(ch, gen, r.Name())
		ch.followups = make(chan agent.Followup, 8)
		req.Followups = ch.followups
	}
	if _, ok := r.(agent.ACP); ok {
		// ACP agents ask through session/request_permission (agent/acp.go).
		req.Approve = a.approver(ch, gen, r.Name())
	}
	// Questions and plans to approve (Cursor); a runner without them never
	// calls it.
	req.Ask = a.asker(ch, gen, r.Name())
	a.persist()
	emit := func(e agent.Event) {
		a.host.Update(func() { a.apply(ch, gen, e) })
	}
	job := a.syncJob(ch)
	go func() {
		// With sync, the chat is leased to this device for the turn and its
		// agent session is brought here first if another device made it.
		stop, err := job.before(ctx, req)
		var held *cloudsync.HeldError
		if errors.As(err, &held) {
			a.host.Update(func() { a.refused(ch, gen, prompt, held) })
			return
		}
		if err != nil {
			emit(agent.Event{Kind: agent.Error, Text: err.Error()})
			return
		}
		r.Run(ctx, req, emit)
		stop()
		job.after()
	}()
}

func (a *app) apply(ch *chat, gen uint64, e agent.Event) {
	if a.closed || a.quitting || gen != ch.gen {
		return
	}
	switch e.Kind {
	case agent.Session:
		ch.sessionID = e.SessionID
	case agent.Title:
		if !ch.titleManual {
			ch.title = summary(e.Text, 48)
		}
	case agent.TextDelta:
		if ch.streaming == nil {
			ch.streaming = ch.add(roleAssistant, "", "")
		}
		ch.streaming.text += e.Text
	case agent.Text:
		if ch.streaming == nil {
			ch.streaming = ch.add(roleAssistant, e.Text, "")
		} else {
			ch.streaming.text += "\n\n" + e.Text
		}
	case agent.Tool:
		ch.streaming = nil
		ch.add(roleTool, e.Text, e.Tool)
	case agent.Denied:
		ch.streaming = nil
		ch.add(roleNotice, Tf("Izin ditolak: %s", e.Tool), "")
	case agent.Done, agent.Error:
		if e.SessionID != "" {
			ch.sessionID = e.SessionID
		}
		ch.streaming = nil
		ch.turns++
		if e.Cumulative {
			ch.usage, ch.costUSD = e.Usage, e.CostUSD // the agent's session totals
		} else {
			ch.usage.Input += e.Usage.Input
			ch.usage.Output += e.Usage.Output
			ch.usage.CacheRead += e.Usage.CacheRead
			ch.usage.CacheWrite += e.Usage.CacheWrite
			ch.costUSD += e.CostUSD
		}
		ch.finish()
		ch.updated = a.now()
		if e.Kind == agent.Error {
			a.finishRun(ch, "error", e.Text)
			ch.add(roleError, e.Text, "")
			ch.status = N("Gagal")
			if e.Text != "stopped" {
				a.notifyChat(ch, Tf("%s gagal", a.runnerOf(ch).Name()), e.Text)
				a.addInbox("run_failed", "session", ch.uid, ch, Tf("%s gagal · %s", a.runnerOf(ch).Name(), chatTitle(ch)), e.Text)
			}
		} else {
			a.finishRun(ch, "done", "")
			ch.status = N("Siap")
			a.notifyChat(ch, Tf("%s selesai", a.runnerOf(ch).Name()), lastReply(ch))
			if !a.lookingAt(ch) {
				a.addInbox("run_done", "session", ch.uid, ch, Tf("%s selesai · %s", a.runnerOf(ch).Name(), chatTitle(ch)), lastReply(ch))
			}
		}
		ch.focus = ch == a.cur()
		a.pushChat(ch) // the turn is over: share it with the other devices
		a.limitsAfterTurn(ch)
	}
	if e.Kind == agent.TextDelta || e.Kind == agent.Text {
		a.persistSoon() // the turn's end (Done/Error) saves the full text at once
		return
	}
	a.persist()
	if e.Kind == agent.Done {
		a.sendQueue(ch) // what the owner sent meanwhile and did not reach the agent
	}
}

func (ch *chat) finish() {
	ch.dropPending()
	ch.dropAsk()
	ch.endFollowups()
	if ch.cancel != nil {
		ch.cancel()
		ch.cancel = nil
	}
	ch.busy = false
}

// stop cancels the current chat's turn. Its late events are ignored by
// generation; the agent session stays, so the next message continues it.
func (a *app) stop() {
	ch := a.cur()
	if !ch.busy || a.quitting {
		return
	}
	ch.gen++
	ch.finish()
	a.finishRun(ch, "stopped", "")
	ch.streaming = nil
	ch.add(roleNotice, T("Dihentikan"), "")
	ch.status = N("Dihentikan")
	ch.focus = true
	a.persist()
}

// newChat opens an empty chat at the top of the list with the current
// chat's agent and folder; an empty current chat is reused instead.
func (a *app) newChat() {
	if a.closed || a.quitting {
		return
	}
	ch := a.cur()
	if ch.draft() {
		ch.focus = true
		return
	}
	a.openChat(a.newSessionAgent(), ch.dir)
}

func (a *app) openChat(agentIdx int, dir string) {
	a.nextChat++
	ch := &chat{id: a.nextChat, uid: newUID(), agent: agentIdx, dir: dir, status: N("Siap"), focus: true, updated: a.now(), model: a.defaultModel(agentIdx)}
	// A new chat keeps the account it came from: switching accounts is a
	// deliberate choice in the model picker, not a side effect.
	if len(a.chats) > 0 && a.cur().agent == agentIdx {
		ch.account = a.cur().account
	}
	a.chats = append([]*chat{ch}, a.chats...)
	a.active = 0
	a.dropDrafts()
	a.persist()
}

// setAgent switches the current chat's agent. Sessions belong to one agent,
// so a chat that already has messages keeps them and a new chat starts.
func (a *app) setAgent(idx int) {
	ch := a.cur()
	if a.quitting || ch.moving || idx == ch.agent || idx < 0 || idx >= len(a.runners) {
		return
	}
	if ch.empty() && !ch.busy {
		ch.agent = idx
		ch.permissions = agent.Permissions{}
		ch.model = a.defaultModel(idx)
		ch.focus = true
		a.persist()
		return
	}
	a.openChat(idx, ch.dir)
}

// setModel chooses an agent and one of its models. Another agent means
// another session, so it goes through setAgent; the same agent keeps the
// session and the next turn runs on the new model.
func (a *app) setModel(idx int, model string) {
	ch := a.cur()
	if a.quitting || ch.busy || idx < 0 || idx >= len(a.runners) {
		return
	}
	if idx != ch.agent {
		a.setAgent(idx)
		ch = a.cur()
		if ch.agent != idx {
			return
		}
	}
	ch.model = model
	ch.focus = true
	a.persist()
}

func (a *app) selectChat(i int) {
	if !a.quitting && i >= 0 && i < len(a.chats) {
		a.active = i
		a.dropDrafts()
		a.cur().focus = true
		a.refreshSuggestions(a.cur())
		a.seen(a.cur())
		a.persist()
	}
}

func (a *app) usageLine(ch *chat) string {
	if ch.turns == 0 {
		return ""
	}
	u := ch.usage
	if u == (agent.Usage{}) {
		return Tf("%d giliran · pemakaian tidak dilaporkan agent", ch.turns)
	}
	s := Tf("%d giliran · in %s · out %s · cache %s", ch.turns,
		tokens(u.Input+u.CacheWrite), tokens(u.Output), tokens(u.CacheRead))
	if ch.costUSD > 0 {
		s += fmt.Sprintf(" · $%.2f", ch.costUSD)
	}
	return s
}

func tokens(n int) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fk", float64(n)/1e3)
	}
	return fmt.Sprint(n)
}

func summary(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}

// ago is a short relative time for the chat list.
func ago(now, t time.Time) string {
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return T("baru saja")
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return Tf("%dj", int(d.Hours()))
	}
	// Stored times load as UTC; show the date where the owner is, or a
	// 06:55 WIB turn reads as the day before.
	return t.In(now.Location()).Format("2 Jan")
}

// startRename edits a session's title in place in the session list (the
// title comes from the first message).
func (a *app) startRename(id int) {
	for _, ch := range a.chats {
		if ch.id == id && !a.quitting {
			a.renaming, a.renameText, a.renameFocus = id, ch.title, true
		}
	}
}

// renameChat saves the edited title. An empty one keeps the old title; the
// session counts as updated so another device takes the new name.
func (a *app) renameChat() {
	id, title := a.renaming, strings.TrimSpace(strings.ReplaceAll(a.renameText, "\n", " "))
	a.renaming, a.renameText = 0, ""
	for _, ch := range a.chats {
		if ch.id == id && title != "" && title != ch.title {
			ch.title, ch.titleManual = title, true
			ch.updated = a.now()
			a.persist()
		}
	}
}

func (a *app) dropDrafts() {
	current := a.cur()
	kept := a.chats[:0]
	for _, ch := range a.chats {
		if ch == current {
			a.active = len(kept)
		}
		if ch == current || !ch.draft() {
			kept = append(kept, ch)
		}
	}
	clear(a.chats[len(kept):])
	a.chats = kept
}

func provisionalTitle(title string) bool {
	words := strings.Fields(strings.ToLower(title))
	if len(words) > 2 {
		return false
	}
	for _, word := range words {
		switch strings.TrimFunc(word, unicode.IsPunct) {
		case "hai", "halo", "hallo", "hello", "hi", "hey", "hei", "p", "ping", "test", "tes", "testing",
			"ok", "oke", "okay", "sip", "gas", "yo", "pagi", "siang", "sore", "malam", "bro", "sis",
			"min", "bang", "kak", "mas", "mbak", "permisi", "assalamualaikum", "lanjut":
		default:
			return false
		}
	}
	return true
}

func chatTitle(ch *chat) string {
	if ch.title == "" {
		return T("Sesi baru")
	}
	return ch.title
}

// statusLabel is a chat status in the interface language. ch.status itself
// stays Indonesian: it is saved, synced to other devices and compared.
func statusLabel(s string) string {
	switch {
	case strings.HasSuffix(s, " sedang bekerja…"):
		return Tf("%s sedang bekerja…", strings.TrimSuffix(s, " sedang bekerja…"))
	case strings.HasPrefix(s, "Menunggu izin: "):
		return Tf("Menunggu izin: %s", strings.TrimPrefix(s, "Menunggu izin: "))
	case strings.HasPrefix(s, "Sedang jalan di "):
		return Tf("Sedang jalan di %s", strings.TrimPrefix(s, "Sedang jalan di "))
	}
	switch s {
	case "Siap":
		return T("Siap")
	case "Gagal":
		return T("Gagal")
	case "Dihentikan":
		return T("Dihentikan")
	case "Menunggu jawaban":
		return T("Menunggu jawaban")
	case "Terputus":
		return T("Terputus")
	}
	return s
}
