package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/egoist/mygo/ui"
)

// fakeWorker is the orqestra-sync API in memory, enough for two app
// instances to sync through it (the real Worker is tested in cloudsync).
type fakeWorker struct {
	mu       sync.Mutex
	index    map[string][2]any // uid -> updated_ms, device
	bodies   map[string][]byte
	sessions map[string][]byte
	leases   map[string]string
}

func newFakeWorker() (*fakeWorker, *httptest.Server) {
	w := &fakeWorker{index: map[string][2]any{}, bodies: map[string][]byte{}, sessions: map[string][]byte{}, leases: map[string]string{}}
	return w, httptest.NewServer(w)
}

func (w *fakeWorker) ServeHTTP(rw http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/v1/"), "/")
	switch {
	case parts[0] == "chats" && len(parts) == 1:
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		var out []map[string]any
		for uid, v := range w.index {
			if v[0].(int64) > since {
				out = append(out, map[string]any{"uid": uid, "updated_ms": v[0], "device": v[1]})
			}
		}
		var leases []map[string]any
		for uid, d := range w.leases {
			leases = append(leases, map[string]any{"uid": uid, "device": d, "expires_ms": time.Now().Add(time.Hour).UnixMilli()})
		}
		json.NewEncoder(rw).Encode(map[string]any{"chats": out, "leases": leases, "now": time.Now().UnixMilli()})
	case parts[0] == "chats" && r.Method == http.MethodPut:
		ms, _ := strconv.ParseInt(r.Header.Get("x-updated-ms"), 10, 64)
		if v, ok := w.index[parts[1]]; ok && v[0].(int64) > ms {
			rw.WriteHeader(http.StatusConflict)
			return
		}
		b, _ := io.ReadAll(r.Body)
		w.bodies[parts[1]], w.index[parts[1]] = b, [2]any{ms, r.Header.Get("x-device")}
	case parts[0] == "chats":
		b, ok := w.bodies[parts[1]]
		if !ok {
			rw.WriteHeader(http.StatusNotFound)
		}
		rw.Write(b)
	case parts[0] == "sessions" && r.Method == http.MethodDelete:
		for k := range w.sessions {
			if strings.HasPrefix(k, parts[1]+"/") {
				delete(w.sessions, k)
			}
		}
		delete(w.leases, parts[1])
	case parts[0] == "sessions" && r.Method == http.MethodPut:
		b, _ := io.ReadAll(r.Body)
		w.sessions[strings.Join(parts[1:], "/")] = b
	case parts[0] == "sessions":
		b, ok := w.sessions[strings.Join(parts[1:], "/")]
		if !ok {
			rw.WriteHeader(http.StatusNotFound)
		}
		rw.Write(b)
	case parts[0] == "leases" && r.Method == http.MethodPost:
		var body struct{ Device string }
		json.NewDecoder(r.Body).Decode(&body)
		if d, ok := w.leases[parts[1]]; ok && d != body.Device {
			rw.WriteHeader(http.StatusConflict)
			json.NewEncoder(rw).Encode(map[string]any{"device": d, "expires_ms": time.Now().Add(time.Hour).UnixMilli()})
			return
		}
		w.leases[parts[1]] = body.Device
	case parts[0] == "leases":
		if w.leases[parts[1]] == r.URL.Query().Get("device") {
			delete(w.leases, parts[1])
		}
	}
}

func syncedApp(t *testing.T, srv *httptest.Server, device string, runner agent.Runner) (*app, *fakeHost) {
	a, h := newTestApp(runner)
	a.after = func(time.Duration, func()) {} // pulls are driven by hand
	a.sync = cloudsync.New(cloudsync.Config{URL: srv.URL, Device: device, Token: "t"})
	return a, h
}

// A chat made on one device appears on the other with its transcript and
// session, and while one device runs it the other is refused.
func TestTwoDevicesShareChats(t *testing.T) {
	w, srv := newFakeWorker()
	defer srv.Close()
	turn := []agent.Event{{Kind: agent.Session, SessionID: "s-1"}, {Kind: agent.Text, Text: "jawaban dari macbook"}, {Kind: agent.Done, SessionID: "s-1"}}
	mac, mh := syncedApp(t, srv, "macbook", fakeRunner{events: turn})
	desk, dh := syncedApp(t, srv, "desk", fakeRunner{block: true})

	ch := mac.cur()
	ch.input = "tanya"
	mac.send()
	mh.drain(t, ch)
	mh.next(t) // pushChat result
	if !strings.HasPrefix(mac.syncStatus, "sinkron: macbook ·") {
		t.Fatalf("push status %q", mac.syncStatus)
	}

	desk.pull()
	dh.next(t)
	var got *chat
	for _, c := range desk.chats {
		if c.uid == ch.uid {
			got = c
		}
	}
	if got == nil || got.sessionID != "s-1" || len(got.msgs) != 2 || got.msgs[1].text != "jawaban dari macbook" {
		t.Fatalf("desk did not receive the chat: %+v", got)
	}
	tt := ui.NewTester(desk.view, 1440, 860)
	if !tt.HasText("tanya") {
		t.Fatal("pulled chat not in the sidebar")
	}

	// macbook holds the lease: desk's turn is refused with the holder's name.
	w.mu.Lock()
	w.leases[ch.uid] = "macbook"
	w.mu.Unlock()
	desk.selectChat(indexOf(desk, got))
	got.input = "lanjut"
	desk.send()
	dh.drain(t, got)
	if last := got.msgs[len(got.msgs)-1]; last.role != roleError || !strings.Contains(last.text, "macbook") {
		t.Fatalf("lease not enforced: %+v", last)
	}
}

func indexOf(a *app, ch *chat) int {
	for i, c := range a.chats {
		if c == ch {
			return i
		}
	}
	return -1
}

func TestPortableDir(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	_ = a
	got := portableDir("/home/bob/code/orqestra")
	if !strings.HasSuffix(got, "/code/orqestra") || strings.HasPrefix(got, "/home/bob") && !strings.HasPrefix(defaultDir(), "/home/bob") {
		t.Fatalf("got %q", got)
	}
	if got := portableDir(`C:\Users\bob\code\orqestra`); !strings.HasSuffix(filepath.ToSlash(got), "/code/orqestra") || strings.Contains(got, `\`) && runtime.GOOS != "windows" {
		t.Fatalf("windows path %q", got)
	}
	if portableDir("/srv/other") != "/srv/other" {
		t.Fatal("unrelated path rewritten")
	}
}

// A remote copy older than the local one, or a running local chat, is kept.
func TestMergeKeepsNewerAndRunning(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	ch := a.cur()
	ch.title, ch.updated = "lokal", time.Now()
	old := savedChat{UID: ch.uid, Agent: "Fake", Title: "remote lama", Updated: ch.updated.Add(-time.Minute)}
	a.mergeRemote([]savedChat{old})
	if ch.title != "lokal" {
		t.Fatal("older remote replaced the local chat")
	}
	ch.busy = true
	a.mergeRemote([]savedChat{{UID: ch.uid, Agent: "Fake", Title: "remote baru", Updated: time.Now().Add(time.Minute)}})
	if ch.title != "lokal" {
		t.Fatal("a running chat was replaced")
	}
}

// A chat deleted on one device leaves the other one at its next pull, with
// its sessions gone from the server; an older copy cannot bring it back.
func TestDeleteReachesOtherDevice(t *testing.T) {
	w, srv := newFakeWorker()
	defer srv.Close()
	turn := []agent.Event{{Kind: agent.Session, SessionID: "s-1"}, {Kind: agent.Text, Text: "ok"}, {Kind: agent.Done, SessionID: "s-1"}}
	mac, mh := syncedApp(t, srv, "macbook", fakeRunner{events: turn})
	desk, dh := syncedApp(t, srv, "desk", fakeRunner{})
	ch := mac.cur()
	ch.input = "hapus aku nanti"
	mac.send()
	mh.drain(t, ch)
	mh.next(t)
	w.mu.Lock()
	w.sessions[ch.uid+"/claude/s-1"] = []byte("x")
	w.mu.Unlock()
	desk.pull()
	dh.next(t)
	var copyOnMini savedChat
	for _, c := range desk.chats {
		if c.uid == ch.uid {
			copyOnMini = desk.savedOf(c)
		}
	}
	if copyOnMini.UID == "" {
		t.Fatal("desk did not get the chat")
	}

	mac.now = func() time.Time { return time.Now().Add(time.Second) } // the deletion is newer than the turn
	tt := ui.NewTester(mac.view, 1440, 860)
	if err := tt.RightClick("hapus aku nanti"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Hapus sesi…"); err != nil {
		t.Fatal(err)
	}
	if !mac.deleting || !tt.HasText("Hapus “hapus aku nanti”?") {
		t.Fatalf("no confirmation: %v", tt.Texts())
	}
	if err := tt.Click("Hapus"); err != nil {
		t.Fatal(err)
	}
	if len(mac.chats) != 1 || mac.cur().uid == ch.uid || !mac.cur().empty() {
		t.Fatalf("chat not deleted: %d chats", len(mac.chats))
	}
	mh.next(t) // tombstone pushed
	if !mac.deleted[ch.uid].Synced {
		t.Fatalf("tombstone not synced: %+v", mac.deleted)
	}
	w.mu.Lock()
	_, left := w.sessions[ch.uid+"/claude/s-1"]
	w.mu.Unlock()
	if left {
		t.Fatal("session copy left on the server")
	}
	if h := mac.snapshot(); h.Deleted[ch.uid].At.IsZero() {
		t.Fatal("tombstone not in the archive")
	}

	desk.pull()
	dh.next(t)
	for _, c := range desk.chats {
		if c.uid == ch.uid {
			t.Fatal("deleted chat still on desk")
		}
	}
	desk.mergeRemote([]savedChat{copyOnMini})
	for _, c := range desk.chats {
		if c.uid == ch.uid {
			t.Fatal("an older copy brought the deleted chat back")
		}
	}
}

// A chat another device is running shows it before anyone types, and a turn
// refused by the lease gives the prompt back instead of keeping it.
func TestHeldChatShownAndPromptKept(t *testing.T) {
	w, srv := newFakeWorker()
	defer srv.Close()
	desk, dh := syncedApp(t, srv, "desk", fakeRunner{})
	ch := desk.cur()
	w.mu.Lock()
	w.leases[ch.uid] = "macbook"
	w.leases["ffffffff-0000"] = "desk" // this device's own lease is not shown
	w.mu.Unlock()
	desk.pull()
	dh.next(t)
	tt := ui.NewTester(desk.view, 1440, 860)
	if !tt.HasText("di macbook") || !strings.Contains(strings.Join(tt.Texts(), "|"), "Sedang jalan di macbook") {
		t.Fatalf("held chat not shown: %v", tt.Texts())
	}
	if len(desk.held) != 1 {
		t.Fatalf("own lease counted: %+v", desk.held)
	}
	ch.input = "jangan hilang"
	desk.send()
	dh.drain(t, ch)
	if ch.input != "jangan hilang" || len(ch.msgs) != 1 || ch.msgs[0].role != roleError {
		t.Fatalf("prompt not given back: %q %+v", ch.input, ch.msgs)
	}
	w.mu.Lock()
	_, pushed := w.bodies[ch.uid]
	w.mu.Unlock()
	if pushed {
		t.Fatal("a refused turn was pushed over the holder's chat")
	}
}

// Entity/domain links are local (not in the sync body): a newer copy pulled
// from another device updates the transcript and keeps them.
func TestMergeKeepsLocalContextLinks(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	ch := a.cur()
	ch.title, ch.updated = "lokal", time.Now()
	ch.entities, ch.domains = []string{"ent-1"}, []string{"dom-1"}
	a.mergeRemote([]savedChat{{UID: ch.uid, Agent: "claude", Title: "dari mac", Updated: time.Now().Add(time.Minute),
		Messages: []savedMessage{{Role: roleUser, Text: "halo"}}}})
	if ch.title != "dari mac" || len(ch.msgs) != 1 {
		t.Fatal("newer remote not applied")
	}
	if len(ch.entities) != 1 || ch.entities[0] != "ent-1" || len(ch.domains) != 1 || ch.domains[0] != "dom-1" {
		t.Fatalf("links lost on pull: %v %v", ch.entities, ch.domains)
	}
	if h := a.snapshot(); h.Links[ch.uid].Entities[0] != "ent-1" {
		t.Fatal("links missing from the next save")
	}
}

// A session from before sync was set up (imported, or never run since)
// reaches the other devices on the first pull, without a new turn.
func TestFirstPullBackfillsOldChats(t *testing.T) {
	_, srv := newFakeWorker()
	defer srv.Close()
	desk, dh := syncedApp(t, srv, "desk", fakeRunner{})
	old := desk.cur()
	old.title = "sesi lama"
	old.add(roleUser, "pertanyaan lama", "")
	old.add(roleAssistant, "jawaban lama", "")
	old.turns, old.updated = 1, time.Now().Add(-time.Hour)
	desk.pull()
	dh.next(t) // pull result: backfill pushes the old chat
	dh.next(t) // push result
	if !strings.HasPrefix(desk.syncStatus, "sinkron: desk") || strings.Contains(desk.syncStatus, "gagal") {
		t.Fatalf("push status %q", desk.syncStatus)
	}
	tablet, qh := syncedApp(t, srv, "tablet", fakeRunner{})
	tablet.pull()
	qh.next(t)
	for _, c := range tablet.chats {
		if c.uid == old.uid && c.title == "sesi lama" && len(c.msgs) == 2 {
			return
		}
	}
	t.Fatalf("old chat not on the second device: %d chats", len(tablet.chats))
}

func TestDeleteAllSkipsRunningAndNewSessions(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	idle := a.cur()
	idle.add(roleUser, "completed work", "")
	a.openChat(0, idle.dir)
	startedWhileConfirming := a.cur()
	startedWhileConfirming.add(roleUser, "work ready to start", "")
	a.deleteIDs = a.idleSessionIDs()

	startedWhileConfirming.busy = true
	a.openChat(0, idle.dir)
	newChat := a.cur()
	newChat.add(roleUser, "new session", "")
	a.deleteConfirmedChats()

	if len(a.chats) != 2 || a.cur() != newChat || a.chats[1] != startedWhileConfirming {
		t.Fatalf("bulk delete did not preserve active work and new sessions: %+v", a.chats)
	}
	if _, ok := a.deleted[idle.uid]; !ok || len(a.deleted) != 1 {
		t.Fatalf("unexpected tombstones: %+v", a.deleted)
	}
}
