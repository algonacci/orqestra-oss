package store

import "testing"

var acme = Client{ID: "c1a2b3c4-0000-4000-8000-000000000001", Name: "Acme"}

// Tasks start without anyone on them; the owner and agents can be tagged
// later; done records when.
func TestTasks(t *testing.T) {
	s, _ := testStore(t)
	if err := s.SaveClient(acme); err != nil {
		t.Fatal(err)
	}
	p := Project{ID: NewID(), Name: "Acme HR", Client: acme.ID}
	if err := s.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	task := Task{ID: NewID(), Title: "Manual attendance", Project: p.ID, Client: acme.ID, Priority: 9}
	if err := s.SaveTask(task); err != nil {
		t.Fatal(err)
	}
	ts, err := s.Tasks()
	if err != nil || len(ts) != 1 {
		t.Fatalf("tasks %v %v", ts, err)
	}
	got := ts[0]
	if got.Status != "todo" || got.Priority != 4 || got.Project != p.ID || got.Client != acme.ID || len(got.Assignees) != 0 {
		t.Fatalf("saved %+v", got)
	}
	got.Assignees = []string{s.Owner, AgentPrincipal("claude")}
	got.Status = "done"
	if err := s.SaveTask(got); err != nil {
		t.Fatal(err)
	}
	ts, _ = s.Tasks()
	if len(ts[0].Assignees) != 2 || ts[0].Completed.IsZero() {
		t.Fatalf("tagged %+v", ts[0])
	}
	if err := s.SaveTask(Task{ID: NewID(), Title: " "}); err == nil {
		t.Fatal("empty title accepted")
	}
	if err := s.SaveTask(Task{ID: NewID(), Title: "x", Status: "later"}); err == nil {
		t.Fatal("unknown status accepted")
	}
	// Removing a client keeps its work.
	if err := s.DeleteClient(acme.ID); err != nil {
		t.Fatal(err)
	}
	ps, _ := s.Projects()
	ts, _ = s.Tasks()
	cs, _ := s.Clients()
	if len(cs) != 0 || len(ps) != 1 || ps[0].Client != "" || len(ts) != 1 || ts[0].Client != "" {
		t.Fatalf("after delete: clients %v projects %+v tasks %+v", cs, ps, ts)
	}
}
