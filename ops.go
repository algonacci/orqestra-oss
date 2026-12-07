package main

import (
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/store"
)

// The operational read model: what the Command Center, Inbox and other
// views show, kept in memory on the UI thread. It is loaded from the store
// at startup and changed only here, in step with a queued database write
// (a.record), so views never touch the disk.
type opsModel struct {
	entities []store.Entity
	domains  []store.Domain
	projects []store.Project
	clients  []store.Client    // Pekerjaan → Klien
	tasks    []store.Task      // not archived, newest first
	runs     []store.Run       // the last runWindow, newest first
	events   []store.Event     // the newest eventKeep, newest first
	inbox    []store.InboxItem // open items, newest first
	counts   store.Counts
	owner    string // the owner's principal ID
}

const (
	runWindow = 30 * 24 * time.Hour
	eventKeep = 200
)

func (a *app) loadOps(st *store.Store) error {
	m, err := readOps(st, a.now())
	if err != nil {
		return err
	}
	a.ops = m
	return nil
}

// readOps reads the read model; on the writer goroutine (or at startup).
func readOps(st *store.Store, now time.Time) (opsModel, error) {
	var err error
	m := opsModel{owner: st.Owner}
	if m.entities, err = st.Entities(); err != nil {
		return m, err
	}
	if m.domains, err = st.Domains(); err != nil {
		return m, err
	}
	if m.projects, err = st.Projects(); err != nil {
		return m, err
	}
	if m.clients, err = st.Clients(); err != nil {
		return m, err
	}
	if m.tasks, err = st.Tasks(); err != nil {
		return m, err
	}
	if m.runs, err = st.RunsSince(now.Add(-runWindow)); err != nil {
		return m, err
	}
	if m.events, err = st.RecentEvents(eventKeep); err != nil {
		return m, err
	}
	if m.inbox, err = st.OpenInbox(); err != nil {
		return m, err
	}
	m.counts, err = st.Counts()
	return m, err
}

func (a *app) write(fn func(*store.Store) error) {
	if a.record != nil {
		a.record(fn)
	}
}

// logEvent appends to the operational journal.
func (a *app) logEvent(kind, subjectKind, subjectID, summary string, actor string) {
	a.logChatEvent(nil, kind, subjectKind, subjectID, summary, actor)
}

// logChatEvent records an event that comes from session ch with the
// session's first entity and domain on it: the entity scope then still
// finds the event after the session is deleted, and approval events, whose
// subject is the approval rather than the session, show in scope at all.
func (a *app) logChatEvent(ch *chat, kind, subjectKind, subjectID, summary string, actor string) {
	e := store.Event{ID: store.NewID(), Kind: kind, SubjectKind: subjectKind, SubjectID: subjectID,
		Actor: actor, Summary: summary, At: a.now()}
	if ch != nil {
		if len(ch.entities) > 0 {
			e.EntityID = ch.entities[0]
		}
		if len(ch.domains) > 0 {
			e.DomainID = ch.domains[0]
		}
	}
	a.ops.events = append([]store.Event{e}, a.ops.events...)
	if len(a.ops.events) > eventKeep {
		a.ops.events = a.ops.events[:eventKeep]
	}
	a.write(func(s *store.Store) error { return s.Append(e) })
}

func (a *app) addInbox(kind, subjectKind, subjectID string, ch *chat, title, body string) string {
	i := store.InboxItem{ID: store.NewID(), Kind: kind, SubjectKind: subjectKind, SubjectID: subjectID,
		SessionID: ch.uid, Title: title, Body: inboxBody(body), Created: a.now()}
	a.ops.inbox = append([]store.InboxItem{i}, a.ops.inbox...)
	a.write(func(s *store.Store) error { return s.AddInbox(i) })
	return i.ID
}

func inboxBody(body string) string {
	const maxRunes = 4000
	body = strings.TrimSpace(body)
	if r := []rune(body); len(r) > maxRunes {
		return strings.TrimSpace(string(r[:maxRunes-1])) + "…"
	}
	return body
}

// resolveInbox closes the open items match selects.
func (a *app) resolveInbox(match func(store.InboxItem) bool) {
	at := a.now()
	kept := a.ops.inbox[:0]
	for _, i := range a.ops.inbox {
		if match(i) {
			id := i.ID
			a.write(func(s *store.Store) error { return s.ResolveInbox(id, at) })
			continue
		}
		kept = append(kept, i)
	}
	a.ops.inbox = kept
}

// startRun records the turn send() just started in ch.
func (a *app) startRun(ch *chat, prompt string) {
	r := store.Run{ID: store.NewID(), SessionID: ch.uid, Runtime: a.runnerOf(ch).ID(), Model: ch.model,
		Account: a.accountOf(ch), Status: "running", Prompt: summary(prompt, 200), Started: a.now()}
	ch.run, ch.runBase, ch.runUsage = r.ID, ch.costUSD, ch.usage
	a.ops.runs = append([]store.Run{r}, a.ops.runs...)
	a.write(func(s *store.Store) error { return s.StartRun(r) })
}

// finishRun closes ch's open run. Usage and cost are this run's own: for
// agents that report session totals they are the difference from before.
func (a *app) finishRun(ch *chat, status, errText string) {
	if ch.run == "" {
		return
	}
	id := ch.run
	ch.run = ""
	for i := range a.ops.runs {
		r := &a.ops.runs[i]
		if r.ID != id {
			continue
		}
		r.Status, r.Error, r.Ended = status, summary(errText, 500), a.now()
		u := ch.usage
		r.Input, r.Output = max(0, u.Input-ch.runUsage.Input), max(0, u.Output-ch.runUsage.Output)
		r.CacheRead, r.CacheWrite = max(0, u.CacheRead-ch.runUsage.CacheRead), max(0, u.CacheWrite-ch.runUsage.CacheWrite)
		r.CostUSD = max(0, ch.costUSD-ch.runBase)
		done := *r
		a.write(func(s *store.Store) error { return s.FinishRun(done) })
		title := ch.title
		if title == "" {
			title = T("Sesi baru")
		}
		switch status {
		case "done":
			a.logChatEvent(ch, "run.done", "session", ch.uid, Tf("%s selesai · %s", a.runnerOf(ch).Name(), title), "")
		case "error":
			a.logChatEvent(ch, "run.failed", "session", ch.uid, Tf("%s gagal · %s", a.runnerOf(ch).Name(), title), "")
		case "stopped":
			a.logChatEvent(ch, "run.stopped", "session", ch.uid, Tf("%s dihentikan · %s", a.runnerOf(ch).Name(), title), a.ops.owner)
		}
		return
	}
}

// requestApproval records a permission prompt and puts it in the Inbox. The
// returned close function records the answer (or its expiry) exactly once.
func (a *app) requestApproval(ch *chat, r agent.ApprovalRequest) (id string, close func(status, by string)) {
	ap := store.Approval{ID: store.NewID(), SourceKind: "agent_run", SourceID: ch.run, SessionID: ch.uid,
		Tool: r.Tool, Summary: summary(r.Summary, 500), Status: "pending", Requested: a.now()}
	a.write(func(s *store.Store) error { return s.RequestApproval(ap) })
	a.addInbox("approval", "approval", ap.ID, ch, Tf("%s minta izin · %s", a.runnerOf(ch).Name(), r.Tool), r.Summary)
	a.logChatEvent(ch, "approval.requested", "approval", ap.ID, Tf("%s minta izin %s: %s", a.runnerOf(ch).Name(), r.Tool, summary(r.Summary, 80)), "")
	closed := false
	return ap.ID, func(status, by string) {
		if closed {
			return
		}
		closed = true
		at := a.now()
		// A phone is no principal: approval_requests.decided_by stays empty,
		// the event carries mobile:<device_id> (MR-004).
		decidedBy := by
		if strings.HasPrefix(by, store.MobileActor) {
			decidedBy = ""
		}
		a.write(func(s *store.Store) error { return s.DecideApproval(ap.ID, status, decidedBy, at) })
		a.resolveInbox(func(i store.InboxItem) bool { return i.SubjectID == ap.ID })
		label := map[string]string{"approved": T("diizinkan"), "approved_always": T("diizinkan terus"), "denied": T("ditolak"), "expired": T("kedaluwarsa")}[status]
		if strings.HasPrefix(by, store.MobileActor) {
			label += T(" dari HP")
		}
		a.logChatEvent(ch, "approval."+status, "approval", ap.ID, r.Tool+" "+label+": "+summary(r.Summary, 80), by)
	}
}

// seen resolves the finished/failed-run items of a session the owner opened.
func (a *app) seen(ch *chat) {
	a.resolveInbox(func(i store.InboxItem) bool {
		return i.SessionID == ch.uid && (i.Kind == "run_done" || i.Kind == "run_failed")
	})
}

// pendingApprovals lists the chats waiting for the owner's answer now.
func (a *app) pendingApprovals() []*chat {
	var out []*chat
	for _, ch := range a.chats {
		if ch.pending != nil {
			out = append(out, ch)
		}
	}
	return out
}
