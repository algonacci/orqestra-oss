package main

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// storeApp is a test app whose database writes run at once on a real store.
func storeApp(t *testing.T, runners ...agent.Runner) (*app, *fakeHost, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "orqestra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a, h := newTestApp(runners...)
	if err := a.loadOps(st); err != nil {
		t.Fatal(err)
	}
	a.record = func(fn func(*store.Store) error) {
		if err := fn(st); err != nil {
			t.Errorf("write: %v", err)
		}
	}
	return a, h, st
}

func TestRunsRecordTheirOwnShare(t *testing.T) {
	// opencode-style session totals: the second run costs the difference.
	cumulative := func(in int, cost float64) []agent.Event {
		return []agent.Event{{Kind: agent.Session, SessionID: "s"}, {Kind: agent.Done, SessionID: "s", Usage: agent.Usage{Input: in}, CostUSD: cost, Cumulative: true}}
	}
	a, h, st := storeApp(t, fakeRunner{name: "opencode", events: cumulative(100, 0.10)})
	a.cur().input = "satu"
	a.send()
	h.drain(t, a.cur())
	a.runners[0] = fakeRunner{name: "opencode", events: cumulative(250, 0.25)}
	a.cur().input = "dua"
	a.send()
	h.drain(t, a.cur())
	runs, err := st.RunsSince(time.Now().Add(-time.Hour))
	if err != nil || len(runs) != 2 {
		t.Fatalf("%+v %v", runs, err)
	}
	last := runs[0]
	if runs[0].Started.Equal(runs[1].Started) && runs[0].Prompt == "satu" {
		last = runs[1]
	}
	if last.Status != "done" || last.Input != 150 || last.CostUSD < 0.149 || last.CostUSD > 0.151 {
		t.Fatalf("second run share wrong: %+v", last)
	}
	if len(a.ops.runs) != 2 || a.ops.runs[0].Status != "done" {
		t.Fatalf("read model: %+v", a.ops.runs)
	}
}

func TestApprovalGoesThroughInbox(t *testing.T) {
	a, h, st := storeApp(t, askRunner{reqs: make(chan agent.Request, 4), answers: make(chan agent.Approval, 4)})
	a.cur().input = "jalankan"
	a.send()
	h.next(t) // the approval request reaches the UI thread
	if len(a.ops.inbox) != 1 || a.ops.inbox[0].Kind != "approval" {
		t.Fatalf("inbox %+v", a.ops.inbox)
	}
	a.answer(a.cur(), true, false)
	h.drain(t, a.cur())
	open, _ := st.OpenInbox()
	approvals := func(items []store.InboxItem) (n int) {
		for _, i := range items {
			if i.Kind == "approval" {
				n++
			}
		}
		return n
	}
	if approvals(a.ops.inbox) != 0 || approvals(open) != 0 {
		t.Fatalf("answered approval still open: %+v %+v", a.ops.inbox, open)
	}
	ev, _ := st.RecentEvents(10)
	kinds := map[string]bool{}
	for _, e := range ev {
		kinds[e.Kind] = true
	}
	if !kinds["approval.requested"] || !kinds["approval.approved"] || !kinds["run.done"] {
		t.Fatalf("journal %+v", kinds)
	}
}

func TestFailedRunWaitsInInboxUntilOpened(t *testing.T) {
	a, h, _ := storeApp(t, fakeRunner{name: "claude", events: []agent.Event{{Kind: agent.Error, Text: "provider down"}}})
	a.cur().input = "x"
	a.send()
	h.drain(t, a.cur())
	if len(a.ops.inbox) != 1 || a.ops.inbox[0].Kind != "run_failed" || a.ops.runs[0].Status != "error" {
		t.Fatalf("%+v %+v", a.ops.inbox, a.ops.runs)
	}
	a.selectChat(0)
	if len(a.ops.inbox) != 0 {
		t.Fatal("opening the session did not acknowledge the failure")
	}
}

// events from a session carry its entity, so the entity scope still
// shows them after the session is deleted, and approval events (subject:
// the approval) show in scope at all, also after a reload from the store.
func TestScopedEventsOutliveTheirSession(t *testing.T) {
	a, h, st := storeApp(t, fakeRunner{name: "claude", events: turn("halo dunia", "s-1")})
	a.forms.entityName = "Acme"
	a.addEntity()
	acme := a.ops.entities[len(a.ops.entities)-1].ID
	ch := a.cur()
	ch.entities = []string{acme}
	ch.input = "kerjakan"
	a.send()
	h.drain(t, ch)
	_, done := a.requestApproval(ch, agent.ApprovalRequest{Tool: "Bash", Summary: "npm test"})
	done("approved", a.ops.owner)
	a.openChat(0, "/")
	a.deleteChat(ch.id)
	a.prefs.Scope = acme
	kinds := func(evs []store.Event) map[string]bool {
		m := map[string]bool{}
		for _, e := range evs {
			m[e.Kind] = true
		}
		return m
	}
	for _, src := range []string{"memory", "store"} {
		if src == "store" {
			if err := a.loadOps(st); err != nil {
				t.Fatal(err)
			}
		}
		k := kinds(a.scopedEvents())
		if !k["run.done"] || !k["approval.requested"] || !k["approval.approved"] || !k["session.deleted"] {
			t.Fatalf("%s: scoped events %v", src, k)
		}
	}
	// Another entity's scope does not see them.
	a.forms.entityName = "Globex"
	a.addEntity()
	a.prefs.Scope = a.ops.entities[len(a.ops.entities)-1].ID
	if k := kinds(a.scopedEvents()); k["run.done"] || k["approval.requested"] {
		t.Fatalf("leaked into another scope: %v", k)
	}
}

func TestInboxKeepsNewlines(t *testing.T) {
	a, h, st := storeApp(t, fakeRunner{name: "claude", events: []agent.Event{{Kind: agent.Error, Text: "Aman.\n- satu\n- dua"}}})
	a.cur().input = "x"
	a.send()
	h.drain(t, a.cur())
	if got := a.ops.inbox[0].Body; got != "Aman.\n- satu\n- dua" {
		t.Fatalf("body %q", got)
	}
	items, err := st.OpenInbox()
	if err != nil || len(items) != 1 || items[0].Body != "Aman.\n- satu\n- dua" {
		t.Fatalf("stored %+v %v", items, err)
	}
}

func TestInboxDetailsAddressPersistedMarkdown(t *testing.T) {
	a, h, _ := storeApp(t, fakeRunner{name: "claude", events: []agent.Event{{Kind: agent.Error, Text: "See the next step.\n\n- **Retry the job**"}}})
	a.cur().input = "run"
	a.send()
	h.drain(t, a.cur())
	item := a.ops.inbox[0]
	a.navigate(route{view: viewInbox})
	tt := ui.NewTester(a.view, 1260, 820)
	if err := tt.Click(item.Title); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route != (route{view: viewInboxItem, id: item.ID}) || !tt.HasText("Retry the job") {
		t.Fatalf("inbox details did not render: %v", tt.Texts())
	}
}
