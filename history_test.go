package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

func TestHistoryRestartResumesCorrectAgent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orqestra", "orqestra.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, host := newTestApp(fakeRunner{name: "claude", events: turn("halo dunia", "session-a")}, fakeRunner{name: "opencode", events: turn("jawaban kedua", "session-b")})
	w := newHistoryWriter(saveSessions(st))
	a.saveHistory = w.submit
	a.cur().input = "pertama"
	a.send()
	host.drain(t, a.cur())
	a.setAgent(1)
	a.cur().input = "kedua"
	a.send()
	host.drain(t, a.cur())
	a.selectChat(1)
	a.cur().input = "draft belum dikirim"
	want := a.snapshot()
	a.requestQuit()
	for !host.closed {
		host.next(t)
	}
	a.shutdown()
	w.close()
	st.Close()

	st, err = store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	loaded, err := st.LoadSessions()
	if err != nil {
		t.Fatal(err)
	}
	h, err := fromStoreSessions(loaded)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(h, want) {
		t.Fatalf("archive mismatch: got %+v want %+v", h, want)
	}
	// A picker reorder must not route an old session to the wrong CLI.
	reqs := make(chan agent.Request, 1)
	b, bh := newTestApp(fakeRunner{name: "opencode"}, fakeRunner{name: "claude", reqs: reqs, events: turn("lanjutan", "session-a")})
	if err := b.restore(h); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(b.snapshot(), want) || b.anyBusy() || b.cur().agent != 1 {
		t.Fatal("restart lost state or restored runtime state")
	}
	tt := ui.NewTester(b.view, 1440, 860)
	if !tt.HasText("halo dunia") || !tt.HasText("kedua") {
		t.Fatalf("restored transcript/sidebar missing: %v", tt.Texts())
	}
	b.send()
	select {
	case req := <-reqs:
		if req.SessionID != "session-a" || req.Dir != "/" || req.Prompt != "draft belum dikirim" {
			t.Fatalf("wrong resumed request: %+v", req)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("restored chat did not send")
	}
	bh.drain(t, b.cur())
	b.newChat()
	if b.cur().id <= want.Chats[0].ID {
		t.Fatal("new chat reused a restored ID")
	}
}

func TestHistoryInterruptedAndSnapshotOwnership(t *testing.T) {
	a, h := newTestApp(fakeRunner{name: "claude", events: []agent.Event{
		{Kind: agent.Session, SessionID: "partial-session"},
		{Kind: agent.TextDelta, Text: "partial"},
	}, block: true})
	a.cur().input = "work"
	a.send()
	h.next(t)
	h.next(t)
	snapshot := a.snapshot()
	a.apply(a.cur(), a.cur().gen, agent.Event{Kind: agent.TextDelta, Text: " changed"})
	if snapshot.Chats[0].Messages[1].Text != "partial" {
		t.Fatal("worker snapshot shares mutable UI state")
	}
	a.stop()
	h.next(t)
	b, _ := newTestApp(fakeRunner{name: "claude"})
	if err := b.restore(snapshot); err != nil {
		t.Fatal(err)
	}
	ch := b.cur()
	if ch.busy || ch.cancel != nil || ch.streaming != nil || ch.sessionID != "partial-session" || ch.status != "Terputus" {
		t.Fatalf("bad interrupted recovery: %+v", ch)
	}
	if len(ch.msgs) != 3 || ch.msgs[2].role != roleNotice {
		t.Fatal("interrupted turn not explained")
	}
	if err := b.restore(b.snapshot()); err != nil || len(b.cur().msgs) != 3 {
		t.Fatal("repeated restart duplicated the interruption notice")
	}
}

func TestHistoryWriterCoalescesAndQuitWaits(t *testing.T) {
	a, h := newTestApp(fakeRunner{name: "claude"})
	started, release := make(chan history, 1), make(chan struct{})
	var written []history
	w := newHistoryWriter(func(s history) error {
		if len(written) == 0 {
			started <- s
			<-release
		}
		written = append(written, s)
		return nil
	})
	a.saveHistory = w.submit
	a.cur().input = "old"
	a.persist()
	<-started
	a.cur().input = "intermediate"
	a.persist()
	a.cur().input = "final draft"
	a.requestQuit()
	if h.closed || !a.quitting || a.canSend() {
		t.Fatal("quit did not wait for disk acknowledgement")
	}
	a.newChat() // cannot replace the final snapshot while closing
	close(release)
	for !h.closed {
		h.next(t)
	}
	w.close()
	if len(written) != 2 || written[1].Chats[0].Draft != "final draft" || len(written[1].Chats) != 1 {
		t.Fatalf("writer lost newest state: %+v", written)
	}
}

func TestHistorySaveFailureKeepsWindowOpenAndRetries(t *testing.T) {
	a, h := newTestApp(fakeRunner{name: "claude"})
	var completion func(error)
	a.saveHistory = func(_ history, done func(error)) { completion = done }
	a.requestQuit()
	completion(errors.New("disk full"))
	h.next(t)
	if h.closed || a.quitting || !strings.Contains(a.historyError, "disk full") {
		t.Fatal("failed final save closed the window or hid the error")
	}
	tt := ui.NewTester(a.view, 1120, 760)
	if !tt.HasText("Chat belum tersimpan: disk full") {
		t.Fatal("save error not visible")
	}
	a.requestQuit()
	completion(nil)
	h.next(t)
	if !h.closed || a.historyError != "" {
		t.Fatal("successful retry did not finish quit")
	}
}

func TestHistoryRejectsCorruptionWithoutReplacingArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chats.json")
	a, _ := newTestApp(fakeRunner{name: "claude"})
	for _, data := range []string{
		`{"version":`, `{"version":2}`, `null`,
		`{"version":1,"active_chat":1,"chats":[{"id":1,"agent":"missing"}]}`,
		`{"version":1,"active_chat":2,"chats":[{"id":1,"agent":"claude"}]}`,
		`{"version":1,"active_chat":1,"chats":[{"id":1,"agent":"claude"},{"id":1,"agent":"claude"}]}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		before := a.snapshot()
		s, err := loadHistory(path)
		if err == nil {
			err = a.restore(s)
		}
		if err == nil || !reflect.DeepEqual(before, a.snapshot()) {
			t.Fatalf("invalid archive changed model: %s", data)
		}
		b, _ := os.ReadFile(path)
		if string(b) != data {
			t.Fatal("load overwrote original archive")
		}
	}
}

// The pre-SQLite archive is imported once, kept on disk under a new name,
// and merged without duplicating sessions the database already has.
func TestImportChatsJSONOnce(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "orqestra.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a, _ := newTestApp(fakeRunner{name: "claude"})
	a.cur().title, a.cur().uid = "lama", "uid-lama"
	a.cur().add(roleUser, "halo", "")
	old := a.snapshot()
	b, _ := json.Marshal(old)
	archive := filepath.Join(dir, "chats.json")
	if err := os.WriteFile(archive, b, 0o600); err != nil {
		t.Fatal(err)
	}
	// The database already holds another session with the same local ID.
	other := old
	other.Chats = []savedChat{{ID: old.Chats[0].ID, UID: "uid-baru", Agent: "claude", Title: "baru"}}
	if err := saveSessions(st)(other); err != nil {
		t.Fatal(err)
	}
	if err := importChatsJSON(st, archive, time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(archive + ".imported"); err != nil {
		t.Fatal("archive not kept as .imported")
	}
	if err := os.WriteFile(archive, b, 0o600); err != nil { // a stale copy reappears
		t.Fatal(err)
	}
	if err := importChatsJSON(st, archive, time.Now()); err != nil {
		t.Fatal(err)
	}
	loaded, _ := st.LoadSessions()
	h, err := fromStoreSessions(loaded)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := newTestApp(fakeRunner{name: "claude"})
	if err := c.restore(h); err != nil {
		t.Fatal(err)
	}
	if len(c.chats) != 2 || c.chats[1].title != "lama" || c.chats[1].msgs[0].text != "halo" || c.chats[0].id == c.chats[1].id {
		t.Fatalf("import wrong: %+v", h.Chats)
	}
	// A broken archive is reported and left alone.
	st2, _ := store.Open(filepath.Join(dir, "second.db"))
	defer st2.Close()
	if err := os.WriteFile(archive, []byte(`{"version":`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := importChatsJSON(st2, archive, time.Now()); err == nil || st2.Meta(importedChatsKey) != "" {
		t.Fatal("broken archive imported or marked done")
	}
	if b, _ := os.ReadFile(archive); string(b) != `{"version":` {
		t.Fatal("broken archive changed")
	}
}

func TestHistoryDraftAndFolderChangesSaveFromUI(t *testing.T) {
	a, h := newTestApp(fakeRunner{name: "claude"})
	var saved history
	var timers []func()
	a.saveHistory = func(h history, _ func(error)) { saved = h }
	a.after = func(_ time.Duration, fn func()) { timers = append(timers, fn) }
	// Typing saves once after the debounce delay, with the latest text.
	flush := func() {
		for _, fn := range timers {
			fn()
			h.next(t)
		}
		timers = nil
	}
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Type("draft")
	flush()
	if len(saved.Chats) != 1 || saved.Chats[0].Draft != "draft" {
		t.Fatal("typing did not save the bound draft")
	}
	if err := tt.Click("Folder kerja"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("/folder")
	flush()
	if saved.Chats[0].Dir != "/folder" {
		t.Fatalf("folder not saved: %q", saved.Chats[0].Dir)
	}
}
