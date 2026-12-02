package store

import (
	"testing"
	"time"
)

func mergeSummary(name string) string { return "merged " + name }

// at makes s stamp the next writes with ms.
func at(s *Store, ms int64) { s.now = func() time.Time { return time.UnixMilli(ms) } }

func saveAt(t *testing.T, s *Store, ms int64, p Project) {
	t.Helper()
	at(s, ms)
	if err := s.SaveProject(p); err != nil {
		t.Fatal(err)
	}
}

func projectsByID(t *testing.T, s *Store) map[string]Project {
	t.Helper()
	ps, err := s.Projects()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Project{}
	for _, p := range ps {
		out[p.ID] = p
	}
	return out
}

func mustMerge(t *testing.T, s *Store) ProjectMerges {
	t.Helper()
	res, err := s.MergeDuplicateProjects(mergeSummary)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func entityFor(t *testing.T, s *Store, id string) {
	t.Helper()
	if err := s.SaveEntity(Entity{ID: id, Name: "E " + id[:4]}); err != nil {
		t.Fatal(err)
	}
}

const (
	entA = "00b46335-4b86-47ee-b561-01b899d57972"
	entB = "ad939935-3752-402b-bcc1-84d394247a40"
)

// The same three copies saved in different orders keep the same one: the
// earliest; equal times keep the smallest ID.
func TestMergeCanonicalIgnoresOrder(t *testing.T) {
	orig := Project{ID: "a9db9fa2-0000-4000-8000-000000000000", Name: "CRM-Acme", Entity: entA, ContextDir: "/sb/CRM-Acme", MainSession: "chat-1"}
	win := Project{ID: "be655295-0000-4000-8000-000000000000", Name: "CRM-Acme", Entity: entA}
	tieLow := Project{ID: "11111111-0000-4000-8000-000000000000", Name: "crm-acme", Entity: entA}
	tieHigh := Project{ID: "ffffffff-0000-4000-8000-000000000000", Name: "CRM-Acme ", Entity: entA}
	type saved struct {
		p  Project
		ms int64
	}
	orders := [][]saved{
		{{orig, 1000}, {win, 5000}, {tieHigh, 9000}, {tieLow, 9000}},
		{{tieLow, 9000}, {tieHigh, 9000}, {win, 5000}, {orig, 1000}},
		{{win, 5000}, {tieLow, 9000}, {orig, 1000}, {tieHigh, 9000}},
	}
	for i, order := range orders {
		s, _ := testStore(t)
		entityFor(t, s, entA)
		for _, x := range order {
			saveAt(t, s, x.ms, x.p)
		}
		at(s, 20000)
		res := mustMerge(t, s)
		if len(res.Merged) != 1 || res.Merged[0].Canonical != orig.ID || len(res.Merged[0].Duplicates) != 3 {
			t.Fatalf("order %d: %+v", i, res.Merged)
		}
		if res.Merged[0].Duplicates[0] != win.ID || res.Merged[0].Duplicates[1] != tieLow.ID {
			t.Fatalf("order %d: duplicates not in created/ID order: %v", i, res.Merged[0].Duplicates)
		}
	}

	// Ties alone: the smallest ID.
	s, _ := testStore(t)
	entityFor(t, s, entA)
	saveAt(t, s, 9000, tieHigh)
	saveAt(t, s, 9000, tieLow)
	if res := mustMerge(t, s); len(res.Merged) != 1 || res.Merged[0].Canonical != tieLow.ID {
		t.Fatalf("tie: %+v", res.Merged)
	}
}

// Tasks and session links move to the kept project; the copies are
// archived (not deleted) with one event each and go out to sync; the kept
// project takes a folder and support chat it lacked; a second run writes
// nothing.
func TestMergeRepointsAndArchives(t *testing.T) {
	s, _ := testStore(t)
	entityFor(t, s, entA)
	orig := Project{ID: "3d295da0-0000-4000-8000-000000000000", Name: "HR-Acme", Entity: entA}
	dup := Project{ID: "c351a0fb-0000-4000-8000-000000000000", Name: "HR-Acme", Entity: entA, ContextDir: "/sb/HR", MainSession: "chat-9"}
	saveAt(t, s, 1000, orig)
	saveAt(t, s, 2000, dup)
	task := Task{ID: NewID(), Title: "t", Status: "todo", Project: dup.ID}
	if err := s.SaveTask(task); err != nil {
		t.Fatal(err)
	}
	both := Session{ID: "s-both", LocalID: 1, Runtime: "claude", Doc: []byte(`{}`), Projects: []string{orig.ID, dup.ID}}
	one := Session{ID: "s-dup", LocalID: 2, Runtime: "claude", Doc: []byte(`{}`), Projects: []string{dup.ID}}
	if err := s.SaveSessions(Sessions{List: []Session{both, one}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`DELETE FROM sync_dirty`); err != nil {
		t.Fatal(err)
	}

	at(s, 10000)
	res := mustMerge(t, s)
	if !res.Changed || len(res.Merged) != 1 || res.Remap[dup.ID] != orig.ID {
		t.Fatalf("merge %+v", res)
	}
	ps := projectsByID(t, s)
	if len(ps) != 2 {
		t.Fatalf("a project was deleted: %d left", len(ps))
	}
	if ps[dup.ID].Archived.IsZero() || !ps[orig.ID].Archived.IsZero() {
		t.Fatalf("archived: orig %v dup %v", ps[orig.ID].Archived, ps[dup.ID].Archived)
	}
	if ps[orig.ID].ContextDir != "/sb/HR" || ps[orig.ID].MainSession != "chat-9" {
		t.Fatalf("kept project did not take folder/chat: %+v", ps[orig.ID])
	}
	ts, _ := s.Tasks()
	if len(ts) != 1 || ts[0].Project != orig.ID {
		t.Fatalf("task %+v", ts)
	}
	ss, _ := s.LoadSessions()
	for _, x := range ss.List {
		if len(x.Projects) != 1 || x.Projects[0] != orig.ID {
			t.Fatalf("session %s links %v", x.ID, x.Projects)
		}
	}
	var evs int
	s.db.QueryRow(`SELECT count(*) FROM events WHERE kind = 'project.merged' AND subject_id = ? AND summary = 'merged HR-Acme'`, dup.ID).Scan(&evs)
	if evs != 1 {
		t.Fatalf("events %d", evs)
	}
	pending, _ := s.PendingRecords(100)
	kinds := map[string]int{}
	for _, r := range pending {
		kinds[r.Kind]++
	}
	if kinds["project"] != 2 || kinds["task"] != 1 || kinds["event"] != 1 {
		t.Fatalf("pending %v", kinds)
	}
	if err := s.ClearPending(pending); err != nil {
		t.Fatal(err)
	}

	at(s, 20000)
	again := mustMerge(t, s)
	if again.Changed || len(again.Merged) != 0 || again.Remap[dup.ID] != orig.ID {
		t.Fatalf("second run %+v", again)
	}
	if n, _ := s.PendingCount(); n != 0 {
		t.Fatalf("second run left %d pending", n)
	}
}

// Same name, different entities: nothing is merged, the name is reported.
func TestMergeLeavesOtherEntities(t *testing.T) {
	s, _ := testStore(t)
	entityFor(t, s, entA)
	entityFor(t, s, entB)
	a := Project{ID: NewID(), Name: "Website", Entity: entA}
	b := Project{ID: NewID(), Name: "website", Entity: entB}
	saveAt(t, s, 1000, a)
	saveAt(t, s, 2000, b)
	s.db.Exec(`DELETE FROM sync_dirty`)
	res := mustMerge(t, s)
	if res.Changed || len(res.Merged) != 0 || len(res.Skipped) != 1 {
		t.Fatalf("%+v", res)
	}
	for _, p := range projectsByID(t, s) {
		if !p.Archived.IsZero() {
			t.Fatalf("archived %+v", p)
		}
	}
	if n, _ := s.PendingCount(); n != 0 {
		t.Fatalf("pending %d", n)
	}
}

// StableID is the same for the same parts, and a UUID.
func TestStableID(t *testing.T) {
	id := StableID("project.merged", "p-1")
	if id != StableID("project.merged", "p-1") || id == StableID("project.merged", "p-2") {
		t.Fatal("not deterministic")
	}
	if len(id) != 36 || id[14] != '5' || id[8] != '-' {
		t.Fatalf("not a UUID: %s", id)
	}
}

// The Mac has the original; a fresh device made a newer copy and sends it.
// The Mac merges on pull, and the fresh device follows on its next pull:
// both end with the original active and the copy archived, its task moved.
func TestMergeConvergesThroughRecords(t *testing.T) {
	mac, _ := testStore(t)
	win, _ := testStore(t)
	sv := newServer()
	for _, s := range []*Store{mac, win} {
		entityFor(t, s, entA)
	}
	orig := Project{ID: "a9db9fa2-0000-4000-8000-000000000000", Name: "CRM-Acme", Entity: entA}
	saveAt(t, mac, 1000, orig)
	sv.push(t, mac)
	copyP := Project{ID: "be655295-0000-4000-8000-000000000000", Name: "CRM-Acme", Entity: entA}
	saveAt(t, win, 5000, copyP)
	if err := win.SaveTask(Task{ID: NewID(), Title: "t", Status: "todo", Project: copyP.ID}); err != nil {
		t.Fatal(err)
	}
	sv.push(t, win)

	round := func(s *Store, ms int64) ProjectMerges {
		t.Helper()
		at(s, ms)
		if _, err := s.ApplyRecords(sv.pull(s), nil); err != nil {
			t.Fatal(err)
		}
		res := mustMerge(t, s)
		sv.push(t, s)
		return res
	}
	if res := round(mac, 10000); len(res.Merged) != 1 || res.Merged[0].Canonical != orig.ID {
		t.Fatalf("mac %+v", res)
	}
	round(win, 11000)
	for name, s := range map[string]*Store{"mac": mac, "win": win} {
		ps := projectsByID(t, s)
		if len(ps) != 2 || !ps[orig.ID].Archived.IsZero() || ps[copyP.ID].Archived.IsZero() {
			t.Fatalf("%s: %+v", name, ps)
		}
		ts, _ := s.Tasks()
		if len(ts) != 1 || ts[0].Project != orig.ID {
			t.Fatalf("%s tasks %+v", name, ts)
		}
	}
	// Nothing left to do on either side.
	for _, s := range []*Store{mac, win} {
		if res := round(s, 20000); res.Changed {
			t.Fatalf("not converged: %+v", res)
		}
	}
}
