package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/algonacci/orqestra-oss/store"
)

// fakeRelay is the Worker's relay as far as the desktop uses it.
type fakeRelay struct {
	mu        sync.Mutex
	published []string
	answer    string // the phone's decision for every approval, "" = open
	closes    []string
	job       *cloudsync.RelayJob
	done      map[string]map[string]string
}

func (f *fakeRelay) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var body map[string]string
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		p := r.URL.Path
		switch {
		case p == "/v1/relay/approvals":
			var in map[string]any
			_ = json.Unmarshal(b, &in)
			f.published = append(f.published, in["id"].(string))
			io.WriteString(w, `{}`)
		case strings.HasSuffix(p, "/close"):
			f.closes = append(f.closes, body["status"]+":"+body["decision"])
			if f.answer != "" {
				w.WriteHeader(http.StatusConflict)
				json.NewEncoder(w).Encode(map[string]any{"approval": map[string]string{"id": strings.Split(p, "/")[4], "state": "answered", "decision": f.answer, "answered_by": "mobile:dP"}})
				return
			}
			io.WriteString(w, `{}`)
		case strings.HasPrefix(p, "/v1/relay/approvals/"):
			state := "open"
			if f.answer != "" {
				state = "answered"
			}
			json.NewEncoder(w).Encode(map[string]any{"approval": map[string]string{"id": strings.TrimPrefix(p, "/v1/relay/approvals/"), "state": state, "decision": f.answer, "answered_by": "mobile:dP"}})
		case p == "/v1/relay/jobs/claim":
			json.NewEncoder(w).Encode(map[string]any{"job": f.job})
			f.job = nil
		case strings.HasSuffix(p, "/done"):
			if f.done == nil {
				f.done = map[string]map[string]string{}
			}
			f.done[strings.Split(p, "/")[4]] = body
			io.WriteString(w, `{}`)
		default:
			io.WriteString(w, `{}`) // leases, chats, sessions, records
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// relayApp is a signed-in app whose timers fire by hand.
func relayApp(t *testing.T, f *fakeRelay, runners ...agent.Runner) (*app, *fakeHost, *[]func()) {
	a, h, _ := storeApp(t, runners...)
	srv := f.server(t)
	a.sync = cloudsync.New(cloudsync.Config{URL: srv.URL, Device: "desk", Token: "t"})
	a.account = &cloudsync.Account{DeviceID: "dA"}
	var later []func()
	a.after = func(_ time.Duration, fn func()) { later = append(later, fn) }
	return a, h, &later
}

func fire(later *[]func()) {
	fns := *later
	*later = nil
	for _, fn := range fns {
		fn()
	}
}

// waitFor waits for a fire-and-forget request to reach the fake relay.
func waitFor(t *testing.T, f *fakeRelay, ok func() bool) {
	t.Helper()
	for i := 0; i < 300; i++ {
		f.mu.Lock()
		done := ok()
		f.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for the relay")
}

func lastEvent(a *app, kind string) store.Event {
	for _, e := range a.ops.events {
		if e.Kind == kind {
			return e
		}
	}
	return store.Event{}
}

// The phone's allow reaches the waiting agent as allow once, recorded as
// the phone, and no rule is kept (MR-002..MR-004).
func TestRelayPhoneAnswersApproval(t *testing.T) {
	f := &fakeRelay{}
	run := askRunner{reqs: make(chan agent.Request, 4), answers: make(chan agent.Approval, 4)}
	a, h, later := relayApp(t, f, run)
	ch := a.cur()
	ch.input = "jalankan e2e"
	a.send()
	<-run.reqs
	for ch.pending == nil {
		h.next(t)
	}
	h.next(t) // publish result
	if len(f.published) != 1 || !ch.pending.relayed {
		t.Fatalf("not published: %v", f.published)
	}
	fire(later) // poll: still open
	h.next(t)
	h.next(t)
	if ch.pending == nil || len(*later) != 1 {
		t.Fatal("poll did not continue while open")
	}
	f.answer = "allow"
	fire(later)
	h.next(t)
	h.next(t)
	if ans := <-run.answers; !ans.Allow || ans.Always {
		t.Fatalf("answer %+v", ans)
	}
	h.drain(t, ch)
	if len(ch.allowRules) != 0 {
		t.Fatalf("relay answer kept a rule: %v", ch.allowRules)
	}
	if e := lastEvent(a, "approval.approved"); e.Actor != "mobile:dP" {
		t.Fatalf("actor %q", e.Actor)
	}
	if len(f.closes) != 0 {
		t.Fatalf("closed an approval the phone answered: %v", f.closes)
	}
}

// MR-002: an answer for another turn, another request or a stopped turn is
// dropped.
func TestRelayAnswerOnlyForTheSameRequest(t *testing.T) {
	f := &fakeRelay{}
	run := askRunner{reqs: make(chan agent.Request, 4), answers: make(chan agent.Approval, 4)}
	a, h, _ := relayApp(t, f, run)
	ch := a.cur()
	ch.input = "jalankan"
	a.send()
	<-run.reqs
	for ch.pending == nil {
		h.next(t)
	}
	h.next(t)
	pa := ch.pending
	allow := cloudsync.RelayApproval{ID: pa.id, State: "answered", Decision: "allow", AnsweredBy: "mobile:dP"}
	if a.relayAnswered(ch, ch.gen+1, pa, allow) {
		t.Fatal("answer for another turn delivered")
	}
	other := &pendingApproval{id: "other", reply: make(chan agent.Approval, 1)}
	if a.relayAnswered(ch, ch.gen, other, cloudsync.RelayApproval{ID: "other", Decision: "allow"}) {
		t.Fatal("answer for another request delivered")
	}
	if a.relayAnswered(ch, ch.gen, pa, cloudsync.RelayApproval{ID: pa.id, Decision: "always"}) {
		t.Fatal("decision other than allow/deny delivered")
	}
	gen := ch.gen
	a.stop()
	if ans := <-run.answers; ans.Allow {
		t.Fatal("stop allowed")
	}
	if a.relayAnswered(ch, gen, pa, allow) {
		t.Fatal("answer after stop delivered")
	}
	waitFor(t, f, func() bool { return len(f.closes) > 0 })
	if len(f.closes) != 1 || f.closes[0] != "cancelled:" {
		t.Fatalf("stop did not close it on the relay: %v", f.closes)
	}
}

// The owner clicks Tolak after the phone allowed: the phone came first.
func TestRelayPhoneBeatsLocalClick(t *testing.T) {
	f := &fakeRelay{}
	run := askRunner{reqs: make(chan agent.Request, 4), answers: make(chan agent.Approval, 4)}
	a, h, _ := relayApp(t, f, run)
	ch := a.cur()
	ch.input = "jalankan"
	a.send()
	<-run.reqs
	for ch.pending == nil {
		h.next(t)
	}
	h.next(t)
	f.answer = "allow"
	a.answer(ch, false, false)
	if ch.pending == nil || !ch.pending.deciding {
		t.Fatal("local answer delivered before the relay close")
	}
	h.next(t)
	if ans := <-run.answers; !ans.Allow {
		t.Fatal("local deny won over the phone's earlier allow")
	}
	if f.closes[0] != "answered_local:deny" {
		t.Fatalf("close %v", f.closes)
	}
	if e := lastEvent(a, "approval.approved"); e.Actor != "mobile:dP" {
		t.Fatalf("actor %q", e.Actor)
	}
}

func TestRelayNewChatUsesTheProjectFolder(t *testing.T) {
	reqs := make(chan agent.Request, 4)
	f := &fakeRelay{}
	a, h, _ := relayApp(t, f, fakeRunner{name: "claude", reqs: reqs, events: turn("halo dunia", "s-1")})
	a.installedRunners, a.runnerPaths = []bool{true}, []string{"claude"}
	shown := a.cur()
	dir := t.TempDir()
	a.ops.projects = append(a.ops.projects,
		store.Project{ID: "p-none", Name: "Tanpa folder"},
		store.Project{ID: "p-gone", Name: "Hilang", ContextDir: dir + "/hilang"},
		store.Project{ID: "p-ok", Name: "Site", ContextDir: dir, Entity: "e-1"})
	n := len(a.chats)

	// MR-007: no folder here, a missing folder, an unknown runtime: failed,
	// and no agent runs.
	for _, j := range []cloudsync.RelayJob{
		{ID: "j1", Kind: "new_chat", ProjectID: "p-none", Runtime: "claude", Text: "x", CreatedBy: "mobile:dP"},
		{ID: "j2", Kind: "new_chat", ProjectID: "p-gone", Runtime: "claude", Text: "x"},
		{ID: "j3", Kind: "new_chat", ProjectID: "p-ok", Runtime: "codex", Text: "x"},
		{ID: "j4", Kind: "new_chat", ProjectID: "p-unknown", Runtime: "claude", Text: "x"},
	} {
		if uid, failed := a.runJob(j); uid != "" || failed == "" {
			t.Fatalf("%s: %q %q", j.ID, uid, failed)
		}
	}
	if len(a.chats) != n || len(reqs) != 0 {
		t.Fatal("a failed job made a chat or ran an agent")
	}
	if _, failed := a.runJob(cloudsync.RelayJob{Kind: "new_chat", ProjectID: "p-gone", Runtime: "claude", Text: "x"}); failed != "the project's folder is not on this device" {
		t.Fatalf("reason %q", failed)
	}
	if e := lastEvent(a, "relay.failed"); !strings.HasPrefix(e.Actor, "mobile:") {
		t.Fatalf("actor %q", e.Actor)
	}

	uid, failed := a.runJob(cloudsync.RelayJob{ID: "j5", Kind: "new_chat", ProjectID: "p-ok", Runtime: "claude", Text: "buat ringkasan", CreatedBy: "mobile:dP"})
	if failed != "" || uid == "" {
		t.Fatalf("%q", failed)
	}
	if r := <-reqs; r.Dir != dir || r.Prompt != "buat ringkasan" {
		t.Fatalf("ran in %q with %q", r.Dir, r.Prompt)
	}
	ch, _ := a.chatByUID(uid)
	h.drain(t, ch)
	if a.cur() != shown {
		t.Fatal("the new chat took the owner's view")
	}
	if len(ch.projects) != 1 || ch.projects[0] != "p-ok" || ch.entities[0] != "e-1" {
		t.Fatalf("context %v %v", ch.projects, ch.entities)
	}
	if e := lastEvent(a, "relay.new_chat"); e.Actor != "mobile:dP" {
		t.Fatalf("actor %q", e.Actor)
	}
}

// A message while the chat works is queued like typing during a turn, and
// the owner's draft stays.
func TestRelayMessageQueuesWhileBusy(t *testing.T) {
	f := &fakeRelay{}
	a, h, later := relayApp(t, f, fakeRunner{name: "opencode", block: true})
	ch := a.cur()
	ch.uid = "a1b2c3d4-0000-4000-8000-000000000001"
	ch.input = "jalan"
	a.send()
	ch.input = "draf owner"
	f.job = &cloudsync.RelayJob{ID: "m1", Kind: "message", ChatUID: ch.uid, Text: "lanjut dari HP", CreatedBy: "mobile:dP"}
	a.startRelay()
	fire(later)
	h.next(t) // claim
	h.next(t) // run the job
	waitFor(t, f, func() bool { return f.done["m1"] != nil })
	q := ch.queuedMessages()
	if len(q) != 1 || q[0].text != "lanjut dari HP" || ch.input != "draf owner" {
		t.Fatalf("queued %v, draft %q", q, ch.input)
	}
	f.mu.Lock()
	d := f.done["m1"]
	f.mu.Unlock()
	if d["status"] != "ok" || d["chat_uid"] != ch.uid {
		t.Fatalf("done %v", d)
	}
	if e := lastEvent(a, "relay.message"); e.Actor != "mobile:dP" {
		t.Fatalf("actor %q", e.Actor)
	}
	a.stop()
}
