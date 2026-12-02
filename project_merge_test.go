package main

import (
	"strings"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// OSS-009: a copy of a project that another device made (records sync) is
// merged into the earlier one: the session linked to the copy follows, the
// copy is archived (not deleted), the Projects page lists the name once, and
// saving the kept project is not blocked by the archived copy.
func TestDuplicateProjectMergeInApp(t *testing.T) {
	a, _, st := storeApp(t, fakeRunner{name: "claude"})
	orig := store.Project{ID: store.NewID(), Name: "Site", ContextDir: "/work/site"}
	if err := st.SaveProject(orig); err != nil {
		t.Fatal(err)
	}
	time.Sleep(5 * time.Millisecond) // the copy is created later
	dup := store.Project{ID: store.NewID(), Name: "site", MainSession: "chat-9"}
	if err := st.SaveProject(dup); err != nil {
		t.Fatal(err)
	}
	a.cur().projects = []string{dup.ID}
	if err := a.loadOps(st); err != nil {
		t.Fatal(err)
	}

	res, err := mergeProjects(st)
	if err != nil || !res.Changed || len(res.Merged) != 1 || res.Merged[0].Canonical != orig.ID {
		t.Fatalf("merge %+v %v", res, err)
	}
	if err := a.loadOps(st); err != nil {
		t.Fatal(err)
	}
	a.applyProjectMerges(res)
	if got := a.cur().projects; len(got) != 1 || got[0] != orig.ID {
		t.Fatalf("session links %v", got)
	}
	if !a.mergedDuplicate(dup.ID) {
		t.Fatal("copy not known as merged")
	}
	copyP, i := a.projectByID(dup.ID)
	if i < 0 || copyP.Archived.IsZero() {
		t.Fatalf("copy deleted or still active: %+v", copyP)
	}
	kept, _ := a.projectByID(orig.ID)
	if kept.MainSession != "chat-9" || kept.ContextDir != "/work/site" {
		t.Fatalf("kept project did not take what it lacked: %+v", kept)
	}
	if ev := a.ops.events[0]; ev.Kind != "project.merged" || !strings.Contains(ev.Summary, "Project dobel digabung") {
		t.Fatalf("event %+v", ev)
	}

	a.route = route{view: viewProjects}
	tt := ui.NewTester(a.view, 1440, 900)
	n := 0
	for _, s := range tt.Texts() {
		if strings.EqualFold(s, "Site") {
			n++
		}
	}
	if n != 1 || tt.HasText("diarsipkan") {
		t.Fatalf("Site shown %d times: %v", n, tt.Texts())
	}

	kept.Description = "x"
	if err := a.saveProject(kept, "project.updated", "x"); err != nil {
		t.Fatalf("saving the kept project: %v", err)
	}
	if again, _ := mergeProjects(st); again.Changed {
		t.Fatalf("second merge %+v", again)
	}
}
