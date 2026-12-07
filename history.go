package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
)

// This disk schema is independent of the agent wire protocol and UI lifetimes.
// Runner IDs, not their positions in the picker, identify stored sessions.
type history struct {
	Version int                  `json:"version"`
	Active  int                  `json:"active_chat"`
	Chats   []savedChat          `json:"chats"`
	Deleted map[string]tombstone `json:"deleted,omitempty"`
	// Links are each session's entity/domain context by UID. They live only
	// in this device's database (entities are not synced yet), never in the
	// sync body or the old JSON archive.
	Links map[string]sessionLinks `json:"-"`
}

type sessionLinks struct {
	Entities, Domains, Projects, Clients []string
}

type savedChat struct {
	ID          int               `json:"id"`
	Agent       string            `json:"agent"`
	Dir         string            `json:"dir"`
	SessionID   string            `json:"session_id"`
	Title       string            `json:"title"`
	TitleManual bool              `json:"title_manual,omitempty"`
	Updated     time.Time         `json:"updated"`
	Messages    []savedMessage    `json:"messages"`
	Draft       string            `json:"draft"`
	Usage       agent.Usage       `json:"usage"`
	CostUSD     float64           `json:"cost_usd"`
	Turns       int               `json:"turns"`
	Status      string            `json:"status"`
	Running     bool              `json:"running"`
	Permissions agent.Permissions `json:"permissions,omitempty"`
	Model       string            `json:"model,omitempty"`
	Account     string            `json:"account,omitempty"`
	UID         string            `json:"uid,omitempty"`     // stable across devices; ID is per device
	Deleted     bool              `json:"deleted,omitempty"` // a tombstone from sync, never on disk
	AllowRules  []string          `json:"allow_rules,omitempty"`
	Task        string            `json:"task,omitempty"` // the task this session works on (tasks.go)
}

type savedMessage struct {
	Role   role     `json:"role"`
	Text   string   `json:"text"`
	Tool   string   `json:"tool,omitempty"`
	Images []string `json:"images,omitempty"` // paths on the device that sent them
	Queued bool     `json:"queued,omitempty"` // sent during a turn, not delivered yet
}

func historyPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "orqestra", "chats.json")
}

func loadHistory(path string) (history, error) {
	var h history
	if path == "" {
		return h, errors.New(T("lokasi konfigurasi tidak tersedia"))
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return history{Version: 1}, nil
	}
	if err != nil {
		return h, err
	}
	if err := json.Unmarshal(b, &h); err != nil {
		return h, err
	}
	if h.Version != 1 {
		return h, fmt.Errorf(T("versi arsip %d tidak didukung"), h.Version)
	}
	return h, nil
}

// snapshot copies every mutable slice on the UI thread. Workers only own DTOs;
// streaming messages and runtime cancel/list/focus state never cross threads.
func (a *app) snapshot() history {
	h := history{Version: 1, Active: a.cur().id}
	if len(a.deleted) > 0 {
		h.Deleted = make(map[string]tombstone, len(a.deleted))
		for uid, t := range a.deleted {
			h.Deleted[uid] = t
		}
	}
	for _, ch := range a.chats {
		if ch.draft() && ch != a.cur() {
			continue
		}
		h.Chats = append(h.Chats, a.savedOf(ch))
		if len(ch.entities)+len(ch.domains)+len(ch.projects)+len(ch.clients) > 0 {
			if h.Links == nil {
				h.Links = map[string]sessionLinks{}
			}
			h.Links[ch.uid] = sessionLinks{Entities: append([]string(nil), ch.entities...), Domains: append([]string(nil), ch.domains...),
				Projects: append([]string(nil), ch.projects...), Clients: append([]string(nil), ch.clients...)}
		}
	}
	return h
}

// savedOf copies one chat for disk or sync, on the UI thread.
func (a *app) savedOf(ch *chat) savedChat {
	s := savedChat{ID: ch.id, Agent: a.runnerOf(ch).ID(), Dir: ch.dir,
		SessionID: ch.sessionID, Title: ch.title, TitleManual: ch.titleManual, Updated: ch.updated.UTC(),
		Draft: ch.input, Usage: ch.usage, CostUSD: ch.costUSD, Turns: ch.turns,
		Status: ch.status, Running: ch.busy, Permissions: ch.permissions, Model: ch.model,
		Account: ch.account, UID: ch.uid, AllowRules: append([]string(nil), ch.allowRules...), Task: ch.task}
	for _, m := range ch.msgs {
		s.Messages = append(s.Messages, savedMessage{Role: m.role, Text: m.text, Tool: m.tool, Images: append([]string(nil), m.images...), Queued: m.queued})
	}
	return s
}

// Restore transactionally: malformed/unsupported history must not partially
// replace the model or be silently overwritten by an empty startup chat.
func (a *app) restore(h history) error {
	if h.Version != 1 {
		return fmt.Errorf(T("versi arsip %d tidak didukung"), h.Version)
	}
	a.deleted = h.Deleted
	a.pruneTombstones()
	if len(h.Chats) == 0 {
		if h.Active != 0 {
			return errors.New(T("chat aktif tidak ditemukan"))
		}
		return nil
	}
	var chats []*chat
	seen := make(map[int]bool)
	active, next := -1, 0
	for i, s := range h.Chats {
		if s.ID <= 0 || seen[s.ID] {
			return errors.New(T("ID chat tidak valid atau duplikat"))
		}
		seen[s.ID] = true
		idx := -1
		for j, r := range a.runners {
			if r.ID() == s.Agent {
				idx = j
				break
			}
		}
		if idx < 0 {
			return fmt.Errorf(T("agent %q tidak tersedia"), s.Agent)
		}
		if !validPermissions(s.Agent, s.Permissions) {
			return fmt.Errorf(T("izin chat %d tidak didukung"), s.ID)
		}
		ch := &chat{id: s.ID, agent: idx, dir: s.Dir, sessionID: s.SessionID,
			title: s.Title, titleManual: s.TitleManual, updated: s.Updated, input: s.Draft, usage: s.Usage,
			costUSD: s.CostUSD, turns: s.Turns, status: s.Status, permissions: s.Permissions, model: s.Model, account: s.Account, uid: s.UID,
			allowRules: s.AllowRules, task: s.Task}
		if ch.uid == "" {
			ch.uid = newUID() // archives from before sync
		}
		if l, ok := h.Links[ch.uid]; ok {
			ch.entities, ch.domains = append([]string(nil), l.Entities...), append([]string(nil), l.Domains...)
			ch.projects = append([]string(nil), l.Projects...)
			ch.clients = append([]string(nil), l.Clients...)
		}
		for _, m := range s.Messages {
			if m.Role < roleUser || m.Role > roleError {
				return errors.New(T("jenis pesan tidak dikenal"))
			}
			msg := ch.add(m.Role, m.Text, m.Tool)
			msg.images, msg.queued = m.Images, m.Queued // a queue survives a restart; the owner sends it
		}
		ch.turnStart = len(ch.msgs)
		if s.Running {
			ch.add(roleNotice, T("Terputus saat aplikasi ditutup; kirim pesan untuk melanjutkan sesi."), "")
			ch.status = N("Terputus")
		}
		chats = append(chats, ch)
		next = max(next, s.ID)
		if s.ID == h.Active {
			active = i
		}
	}
	if active < 0 {
		return errors.New(T("chat aktif tidak ditemukan"))
	}
	a.chats, a.active, a.nextChat = chats, active, next
	a.cur().focus = true
	return nil
}

// historyWriter is the one goroutine that writes the database. Work runs in
// submission order. A session snapshot replaces any snapshot still waiting
// and goes to the back of the queue: the newest state wins, and everything
// submitted before it (an entity its links point to, a run) is written
// first. UI submission never waits for disk.
type historyWriter struct {
	mu     sync.Mutex
	wake   chan struct{}
	queue  []writeOp
	closed bool
	done   chan struct{}
	save   func(history) error
}

type writeOp struct {
	snapshot *history
	fn       func() error
	done     func(error)
}

func newHistoryWriter(save func(history) error) *historyWriter {
	w := &historyWriter{wake: make(chan struct{}, 1), done: make(chan struct{}), save: save}
	go w.loop()
	return w
}

func (w *historyWriter) loop() {
	defer close(w.done)
	for {
		w.mu.Lock()
		if len(w.queue) == 0 {
			closed := w.closed
			w.mu.Unlock()
			if closed {
				return
			}
			<-w.wake
			continue
		}
		op := w.queue[0]
		w.queue = w.queue[1:]
		w.mu.Unlock()
		var err error
		if op.snapshot != nil {
			err = w.save(*op.snapshot)
		} else {
			err = op.fn()
		}
		if op.done != nil {
			op.done(err)
		}
	}
}

func (w *historyWriter) push(op writeOp) {
	w.mu.Lock()
	if w.closed {
		w.mu.Unlock()
		return
	}
	if op.snapshot != nil {
		for i, q := range w.queue {
			if q.snapshot != nil {
				w.queue = append(w.queue[:i:i], w.queue[i+1:]...)
				break
			}
		}
	}
	w.queue = append(w.queue, op)
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *historyWriter) submit(h history, done func(error)) {
	w.push(writeOp{snapshot: &h, done: done})
}

// do queues one write that is not a session snapshot (a run, an event).
func (w *historyWriter) do(fn func() error, done func(error)) { w.push(writeOp{fn: fn, done: done}) }

// close writes what is queued and stops. Called only after the UI loop
// stops; never wait for disk on the UI thread.
func (w *historyWriter) close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
	<-w.done
}

// persist saves now: for structural changes (a sent message, a tool call, a
// finished turn, another chat chosen) that must not be lost.
func (a *app) persist() {
	if a.saveHistory == nil || a.closed || a.quitting {
		return
	}
	a.saveSnapshot(false)
}

// persistSoon coalesces frequent changes (streamed text, typing) into one
// save after persistDelay. A full save rewrites the whole archive with fsync:
// 5 chats x 400 messages took ±10 ms for ±1 MB, so saving per token kept the
// writer busy for as long as an agent streamed.
func (a *app) persistSoon() {
	if a.saveHistory == nil || a.closed || a.quitting || a.persistPending {
		return
	}
	a.persistPending = true
	a.after(a.persistDelay, func() {
		a.host.Update(func() {
			a.persistPending = false
			a.persist()
		})
	})
}

// retryQuit and quitWithoutSaving answer the dialog shown when the final save
// failed; without them a disk that stays full would keep the window open.
func (a *app) retryQuit() {
	a.quitFailed = false
	a.quit()
}

func (a *app) quitWithoutSaving() {
	a.quitFailed, a.quitting, a.allowClose = false, false, true
	a.host.Close()
}

func (a *app) saveSnapshot(closeAfter bool) {
	a.historyGen++
	gen := a.historyGen
	a.saveHistory(a.snapshot(), func(err error) {
		a.host.Update(func() {
			if a.closed || gen != a.historyGen {
				return
			}
			a.historyError = ""
			if err != nil {
				a.historyError = T("Chat belum tersimpan: ") + err.Error()
				a.quitting = false
				if closeAfter {
					a.palette.Open, a.help, a.confirmQuit, a.quitFailed = false, false, false, true
				}
				return
			}
			if closeAfter {
				a.allowClose = true
				a.host.Close()
			}
		})
	})
}
