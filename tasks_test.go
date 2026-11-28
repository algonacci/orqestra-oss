package main

import (
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// tasksApp is a store-backed app with the owner's clients and one client
// project, on the Task page.
func tasksApp(t *testing.T) (*app, *store.Store, store.Project) {
	t.Helper()
	a, _, st := storeApp(t, fakeRunner{name: "claude"}, fakeRunner{name: "opencode"})
	if err := a.addClient("Acme"); err != nil {
		t.Fatal(err)
	}
	acme := a.ops.clients[0].ID
	pr := store.Project{ID: store.NewID(), Name: "Acme HR", Client: acme, ContextDir: "/"}
	if err := a.saveProject(pr, "project.created", "x"); err != nil {
		t.Fatal(err)
	}
	a.route = route{view: viewTasks}
	return a, st, pr
}

// A task is typed and Entered; it starts in Todo with nobody on it, with
// the filtered client and project, on the board and in the store.
func TestQuickAddTaskOnBoard(t *testing.T) {
	a, st, pr := tasksApp(t)
	a.tasks.client, a.tasks.project = pr.Client, pr.ID
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("Belum ada task") {
		t.Fatalf("empty page: %v", tt.Texts())
	}
	if err := tt.Click("Tambah task"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Absen manual karyawan")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.ops.tasks) != 1 {
		t.Fatalf("tasks %d", len(a.ops.tasks))
	}
	got := a.ops.tasks[0]
	if got.Status != "todo" || len(got.Assignees) != 0 || got.Project != pr.ID || got.Client != pr.Client || a.tasks.quick != "" {
		t.Fatalf("task %+v", got)
	}
	if !tt.HasText("TODO") || !tt.HasText("Absen manual karyawan") || !tt.HasText("Acme HR") {
		t.Fatalf("board: %v", tt.Texts())
	}
	stored, _ := st.Tasks()
	if len(stored) != 1 || stored[0].Title != "Absen manual karyawan" {
		t.Fatalf("stored %+v", stored)
	}
	if a.ops.counts.OpenTasks != 1 {
		t.Fatalf("open tasks %d", a.ops.counts.OpenTasks)
	}
	// The list shows it too, and the context menu moves it.
	if err := tt.Click("Tampilan List"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.RightClick("Task Absen manual karyawan"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Pindah ke", "Review"); err != nil {
		t.Fatalf("%v: %v", err, tt.Menu())
	}
	tt.Frame()
	if a.ops.tasks[0].Status != "in_review" {
		t.Fatalf("status %q", a.ops.tasks[0].Status)
	}
}

// The task page edits text and due date, tags the owner and an agent, and
// "Kerjakan dengan agent" opens a session on the task, linked to its
// project and client, with the task as the draft.
func TestTaskPageAndWorkOnIt(t *testing.T) {
	a, st, pr := tasksApp(t)
	task := store.Task{ID: store.NewID(), Title: "Export payroll", Status: "todo", Project: pr.ID, Client: pr.Client}
	if err := a.saveTask(task, "task.created", "x"); err != nil {
		t.Fatal(err)
	}
	a.openTask(task.ID)
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("Export payroll") || !tt.HasText("PENERIMA") {
		t.Fatalf("task page: %v", tt.Texts())
	}
	if err := tt.Click("Deskripsi task"); err != nil {
		t.Fatal(err)
	}
	tt.Type("CSV per divisi")
	a.tasks.dueText = "2026-12-05"
	tt.Frame()
	if err := tt.Click("Simpan perubahan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	got, _ := a.taskByID(task.ID)
	if got.Description != "CSV per divisi" || got.Due.Format("2006-01-02") != "2026-12-05" {
		t.Fatalf("saved %+v", got)
	}
	a.tasks.dueText = "5 Des"
	a.saveDraft()
	if a.tasks.err == "" {
		t.Fatal("a bad date was accepted")
	}
	a.tasks.dueText = "2026-12-05"
	a.tasks.err = ""
	tt.Frame()
	if err := tt.Click("Tag Saya"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if got, _ := a.taskByID(task.ID); !contains(got.Assignees, a.ops.owner) {
		t.Fatalf("not tagged: %v", got.Assignees)
	}
	a.workOnTask(task.ID, 1)
	ch := a.cur()
	if ch.task != task.ID || ch.agent != 1 || ch.dir != "/" || !contains(ch.projects, pr.ID) || !contains(ch.clients, pr.Client) {
		t.Fatalf("session %+v", ch)
	}
	if a.route.view != viewSessions || ch.input == "" || ch.title != "Export payroll" {
		t.Fatalf("route %v input %q", a.route, ch.input)
	}
	got, _ = a.taskByID(task.ID)
	if got.Status != "in_progress" || !contains(got.Assignees, store.AgentPrincipal("opencode")) || !contains(got.Assignees, a.ops.owner) {
		t.Fatalf("after work: %+v", got)
	}
	stored, _ := st.Tasks()
	if len(stored[0].Assignees) != 2 {
		t.Fatalf("stored assignees %v", stored[0].Assignees)
	}
	// The task page lists the session.
	a.openTask(task.ID)
	tt.Frame()
	if !tt.HasText("Export payroll") || tt.HasText("Belum ada sesi") {
		t.Fatalf("sessions: %v", tt.Texts())
	}
}

// Pekerjaan saya, Kalender and Klien read the same tasks.
func TestMyWorkCalendarClients(t *testing.T) {
	a, _, pr := tasksApp(t)
	now := a.now()
	mine := store.Task{ID: store.NewID(), Title: "Punya saya", Status: "todo", Assignees: []string{a.ops.owner}, Due: startOfDay(now).AddDate(0, 0, 2), Client: pr.Client}
	late := store.Task{ID: store.NewID(), Title: "Telat", Status: "todo", Due: startOfDay(now).AddDate(0, 0, -3), Project: pr.ID, Client: pr.Client}
	done := store.Task{ID: store.NewID(), Title: "Sudah", Status: "done", Assignees: []string{a.ops.owner}, Due: now}
	for _, x := range []store.Task{mine, late, done} {
		if err := a.saveTask(x, "task.created", "x"); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(a.view, 1440, 900)
	a.navigate(route{view: viewMyWork})
	tt.Frame()
	if !tt.HasText("Punya saya") || !tt.HasText("Telat") || tt.HasText("Sudah") {
		t.Fatalf("my work: %v", tt.Texts())
	}
	a.navigate(route{view: viewCalendar})
	tt.Frame()
	if !tt.HasText("TERLAMBAT") || !tt.HasText("Telat") || !tt.HasText("Punya saya") || tt.HasText("Sudah") {
		t.Fatalf("calendar: %v", tt.Texts())
	}
	a.navigate(route{view: viewClients})
	tt.Frame()
	if !tt.HasText("Acme") || !tt.HasText("Acme HR") || !tt.HasText("2 task terbuka") {
		t.Fatalf("clients: %v", tt.Texts())
	}
	if err := tt.Click("Task Acme"); err != nil {
		t.Fatal(err)
	}
	if a.route.view != viewTasks || a.tasks.client != pr.Client {
		t.Fatalf("client link: %v %q", a.route, a.tasks.client)
	}
	_ = time.Now
}

// Clients are added and removed in the Klien page; removing one keeps its
// work.
func TestClientsAddAndRemove(t *testing.T) {
	a, st, pr := tasksApp(t)
	a.navigate(route{view: viewClients})
	tt := ui.NewTester(a.view, 1440, 900)
	if err := tt.Click("Nama klien baru"); err != nil {
		t.Fatal(err)
	}
	tt.Type("Globex")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.ops.clients) != 2 || !tt.HasText("Globex") {
		t.Fatalf("clients %v", a.ops.clients)
	}
	if err := a.addClient("globex"); err == nil {
		t.Fatal("duplicate client accepted")
	}
	if err := tt.Click("Hapus klien Acme"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.clientName(pr.Client) != "" || tt.HasText("Acme HR") {
		t.Fatalf("not removed: %v", tt.Texts())
	}
	if p, _ := a.projectByID(pr.ID); p.Client != "" {
		t.Fatalf("project still has the client: %+v", p)
	}
	cs, _ := st.Clients()
	ps, _ := st.Projects()
	if len(cs) != 1 || cs[0].Name != "Globex" || len(ps) != 1 {
		t.Fatalf("stored clients %v projects %d", cs, len(ps))
	}
}
