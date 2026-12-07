package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

func TestLandsOnCommandCenterWithHonestEmptyStates(t *testing.T) {
	h := &fakeHost{updates: make(chan func(), 64)}
	a := newApp(h, []agent.Runner{fakeRunner{name: "claude"}})
	if a.route.view != viewCommand {
		t.Fatalf("landing route %+v", a.route)
	}
	tt := ui.NewTester(a.view, 1280, 820)
	for _, want := range []string{"PERLU KAMU · 0", "Tidak ada yang menunggu keputusanmu", "Belum ada project", "Belum ada sesi agent", "Belum ada kejadian", "Beranda", "Quick Launch"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	// The Inspector waits for ⌘I; the sidebar shows only the home room.
	if tt.HasText("Inspector") || tt.HasText("Kalender") {
		t.Fatal("landing page shows the Inspector or another room's pages")
	}
	// No chat on the landing page, and no agent panel until asked for.
	if tt.HasText("Mau kerjain apa?") || a.panelTab != tabInspector {
		t.Fatal("chat dominates the landing page")
	}
}

func TestNavigationBackForwardAndPalette(t *testing.T) {
	a, _, _ := storeApp(t, fakeRunner{name: "claude"})
	a.route = route{view: viewCommand}
	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("Inbox"); err != nil {
		t.Fatal(err)
	}
	if a.route.view != viewInbox {
		t.Fatalf("route %+v", a.route)
	}
	tt.Key(ui.Cmd, ui.Key3)
	if a.route.view != viewSessions {
		t.Fatalf("⌘3 route %+v", a.route)
	}
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	tt.Key(ui.Cmd, ui.KeyBracketLeft)
	if a.route.view != viewCommand || len(a.forward) != 2 {
		t.Fatalf("back: %+v fwd %d", a.route, len(a.forward))
	}
	tt.Key(ui.Cmd, ui.KeyBracketRight)
	if a.route.view != viewInbox {
		t.Fatalf("forward: %+v", a.route)
	}
	// Every domain page is reachable by name from the palette.
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("Buka Finance")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.route.view != viewDomain || !tt.HasText("Finance & Accounting") {
		t.Fatalf("palette nav: %+v", a.route)
	}
}

func TestApprovalAnsweredFromCommandCenter(t *testing.T) {
	run := askRunner{reqs: make(chan agent.Request, 4), answers: make(chan agent.Approval, 4)}
	a, h, _ := storeApp(t, run)
	a.cur().input = "deploy"
	a.send()
	<-run.reqs
	h.next(t)
	a.route = route{view: viewCommand}
	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("Claude Code minta izin · Bash") || !tt.HasText("npm run e2e") {
		t.Fatalf("approval not on the Command Center: %v", tt.Texts())
	}
	if err := tt.Click("Izinkan"); err != nil {
		t.Fatal(err)
	}
	if ans := <-run.answers; !ans.Allow {
		t.Fatal("not allowed")
	}
	h.drain(t, a.cur())
	if a.route.view != viewCommand {
		t.Fatal("answering navigated away")
	}
}

func TestEntityScopeFiltersSessions(t *testing.T) {
	a, h, st := storeApp(t, fakeRunner{name: "claude"})
	a.saveHistory = func(snap history, done func(error)) { done(saveSessions(st)(snap)) }
	a.cur().title = "Audit Northwind"
	a.cur().add(roleUser, "x", "")
	a.openChat(0, "/")
	a.cur().title = "Riset lain"
	a.cur().add(roleUser, "y", "")

	a.route = route{view: viewEntities}
	tt := ui.NewTester(a.view, 1440, 860)
	tt.Click("Nama entitas baru")
	tt.Type("Northwind")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if len(a.ops.entities) != 1 || a.ops.entities[0].Name != "Northwind" {
		t.Fatalf("entities %+v", a.ops.entities)
	}
	ent := a.ops.entities[0].ID
	a.forms.entityName = "northwind" // same slug: refused
	a.addEntity()
	if a.forms.entityErr == "" || len(a.ops.entities) != 1 {
		t.Fatal("duplicate entity accepted")
	}
	// Link the first session through its Inspector.
	a.openSession(1)
	a.prefs.PanelOpen = true
	tt.Frame()
	if err := tt.Click("Northwind"); err != nil {
		t.Fatal(err)
	}
	for len(h.updates) > 0 {
		h.next(t)
	}
	if !contains(a.chats[1].entities, ent) {
		t.Fatalf("link missing: %+v", a.chats[1].entities)
	}
	a.setScope(ent)
	tt.Frame()
	if !tt.HasText("Audit Northwind") || tt.HasText("Riset lain") {
		t.Fatalf("scope did not filter: %v", tt.Texts())
	}
	// The link is in the database, not in the synced document.
	saved, err := st.LoadSessions()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range saved.List {
		if s.ID == a.chats[1].uid {
			found = len(s.Entities) == 1 && s.Entities[0] == ent && !strings.Contains(string(s.Doc), ent)
		}
	}
	if !found {
		t.Fatalf("link not stored locally: %+v", saved.List)
	}
	ev, _ := st.RecentEvents(10)
	if len(ev) < 2 || ev[0].Kind != "session.context" {
		t.Fatalf("journal %+v", ev)
	}
}

func TestAgentPanelOpensOnDemand(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	a.route = route{view: viewCommand}
	a.prefs.PanelOpen = true
	tt := ui.NewTester(a.view, 1280, 820)
	if tt.HasText("Mau kerjain apa?") {
		t.Fatal("agent shown without asking")
	}
	if err := tt.Click("Tanya agent"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.panelTab != tabAgent || !tt.HasText("Mau kerjain apa?") || !tt.HasText("Command Center") {
		t.Fatal("agent panel did not open beside the Command Center")
	}
	if err := tt.Click("Tutup panel agent"); err != nil {
		t.Fatal(err)
	}
	if a.panelTab != tabInspector {
		t.Fatal("panel did not return to the Inspector")
	}
}

func TestDomainsAreEditableData(t *testing.T) {
	a, _, st := storeApp(t, fakeRunner{name: "claude"})
	if len(a.ops.domains) != 8 {
		t.Fatalf("seed %d", len(a.ops.domains))
	}
	sales := a.ops.domains[0]
	sales.Name = "Penjualan"
	if err := a.saveDomain(sales, "domain.updated", "rename"); err != nil {
		t.Fatal(err)
	}
	hr := a.ops.domains[5]
	hr.Archived = time.Now()
	if err := a.saveDomain(hr, "domain.archived", "archive"); err != nil {
		t.Fatal(err)
	}
	a.forms.domainName = "Legal"
	a.addDomain()
	a.moveDomain(len(a.ops.domains)-1, -1)
	a.route = route{view: viewDomain, id: sales.ID} // the Operasi room lists the domains
	tt := ui.NewTester(a.view, 1280, 820)
	if !tt.HasText("Penjualan") || tt.HasText("Human Resources") || !tt.HasText("Legal") {
		t.Fatalf("nav: %v", tt.Texts())
	}
	ds, _ := st.Domains()
	names := []string{}
	for _, d := range ds {
		names = append(names, d.Name)
	}
	if len(ds) != 9 || ds[0].Name != "Penjualan" || ds[7].Name != "Legal" || ds[5].Archived.IsZero() {
		t.Fatalf("stored %v", names)
	}
	a.forms.domainName = "penjualan"
	a.addDomain()
	if a.forms.domainErr == "" {
		t.Fatal("duplicate domain accepted")
	}
}

// Narrow windows drop the context panel before the transcript and composer
// get squeezed; the session list is in the Agent room's sidebar.
func TestNarrowWindowDropsSidePanelsFirst(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	a.cur().title = "tetap terlihat"
	a.cur().add(roleUser, "Existing conversation", "")
	a.route = route{view: viewSessions}
	a.prefs.PanelOpen = true
	for _, c := range []struct {
		w           float32
		panel, list bool
	}{{1440, true, true}, {1120, true, true}, {980, false, true}} {
		tt := ui.NewTester(a.view, int(c.w), 760)
		if got := tt.HasText("Inspector"); got != c.panel {
			t.Fatalf("%v: panel %v", c.w, got)
		}
		if got := tt.HasText("SESI · 1"); got != c.list {
			t.Fatalf("%v: list %v", c.w, got)
		}
		if !tt.HasText("Pesan") && !tt.HasText("Mau kerjain apa?") {
			t.Fatalf("%v: composer gone", c.w)
		}
	}
}

// Quick Launch sits above the Command Center and only navigates: an entity
// card sets the scope and opens the Command Center, a domain card its page.
func TestQuickLaunchCardsNavigate(t *testing.T) {
	a, _, _ := storeApp(t, fakeRunner{name: "claude"})
	a.route = route{view: viewCommand}
	a.forms.entityName = "Northwind"
	a.addEntity()
	ent := a.ops.entities[0].ID
	tt := ui.NewTester(a.view, 1440, 860)
	tt.Key(ui.Cmd, ui.Key0)
	tt.Frame()
	if a.route.view != viewQuick || !tt.HasText("ENTITAS · buka Command Center dengan cakupan ini") {
		t.Fatalf("⌘0: %+v", a.route)
	}
	if err := tt.Click("Northwind"); err != nil {
		t.Fatal(err)
	}
	if a.prefs.Scope != ent || a.route.view != viewCommand {
		t.Fatalf("entity card: scope %q route %+v", a.prefs.Scope, a.route)
	}
	a.navigate(route{view: viewQuick})
	tt.Frame()
	if err := tt.Click("Finance & Accounting"); err != nil {
		t.Fatal(err)
	}
	if a.route.view != viewDomain || a.route.id != a.ops.domains[4].ID {
		t.Fatalf("domain card: %+v", a.route)
	}
	// Nav order: Quick Launch first, then the Command Center.
	if s := a.navSections()[0].items; s[0].r.view != viewQuick || s[1].r.view != viewCommand {
		t.Fatal("Quick Launch is not above the Command Center")
	}
}

// An entity's main chat opens in its context folder, linked to the entity,
// once; later opens reuse it, and a deleted one is replaced.
func TestEntityMainChat(t *testing.T) {
	a, h, st := storeApp(t, fakeRunner{name: "claude"})
	a.saveHistory = func(snap history, done func(error)) { done(saveSessions(st)(snap)) }
	a.forms.entityName = "Acme Group"
	a.addEntity()
	id := a.ops.entities[0].ID
	a.openEntityChat(id) // no folder yet: goes to the entity to set one
	if a.route.view != viewEntities || a.forms.selEntity != id {
		t.Fatalf("without folder: %+v", a.route)
	}
	dir := t.TempDir()
	a.setEntityDir(id, "/nope/nope")
	if a.forms.dirErr == "" {
		t.Fatal("missing folder accepted")
	}
	a.setEntityDir(id, dir)
	a.openEntityChat(id)
	ch := a.cur()
	if a.route.view != viewSessions || ch.dir != dir || !contains(ch.entities, id) {
		t.Fatalf("main chat: route %+v dir %q links %v", a.route, ch.dir, ch.entities)
	}
	ch.add(roleUser, "pertanyaan HR", "")
	n := len(a.chats)
	a.navigate(route{view: viewQuick})
	a.openEntityChat(id)
	if len(a.chats) != n || a.cur() != ch {
		t.Fatal("second open did not reuse the main chat")
	}
	for len(h.updates) > 0 {
		h.next(t)
	}
	es, _ := st.Entities()
	if es[0].ContextDir != dir || es[0].MainSession != ch.uid {
		t.Fatalf("not stored: %+v", es[0])
	}
	a.deleteChat(ch.id)
	a.openEntityChat(id)
	if a.cur() == ch || a.cur().dir != dir {
		t.Fatal("deleted main chat not replaced")
	}
	tt := ui.NewTester(a.view, 1440, 860)
	a.navigate(route{view: viewQuick})
	tt.Frame()
	if !tt.HasText("CHAT UTAMA · konteks entitas sudah termuat") {
		t.Fatal("no main chat card on Quick Launch")
	}
}

// A project workspace: created under an entity, its manifest loaded from the
// context folder, checks run off the UI thread, the support chat fixed and
// linked, development only where the repo exists.
func TestProjectWorkspace(t *testing.T) {
	a, h, st := storeApp(t, fakeRunner{name: "claude"})
	a.saveHistory = func(snap history, done func(error)) { done(saveSessions(st)(snap)) }
	a.forms.entityName = "Acme Group"
	a.addEntity()
	ent := a.ops.entities[0].ID
	ctx, repo := t.TempDir(), t.TempDir()
	manifest := `{"version":1,"description":"HR untuk Acme","dev_dir":` + strconv.Quote(repo) + `,
	  "links":[{"label":"HR produksi","url":"https://hr.example"}],
	  "checks":[{"label":"Container","command":"docker ps"},{"label":"MySQL","command":"false"}]}`
	if err := os.WriteFile(filepath.Join(ctx, "orqestra.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	var ran []string
	var mu sync.Mutex // checks run on their own goroutines
	a.runCommand = func(_ context.Context, cmd string) (string, error) {
		mu.Lock()
		ran = append(ran, cmd)
		mu.Unlock()
		if cmd == "false" {
			return "inactive", errors.New("exit status 3")
		}
		return "Up 3 days (healthy)", nil
	}
	a.forms.projectName, a.forms.projectEntity = "Acme HR", ent
	a.addProject()
	pr := a.ops.projects[0]
	if a.route.view != viewProject || pr.Entity != ent {
		t.Fatalf("created: %+v %+v", a.route, pr)
	}
	a.setProjectDir(pr.ID, ctx)
	h.next(t) // manifest read
	r := a.rt(pr.ID)
	if r.m == nil || len(r.m.Checks) != 2 || !r.devExists {
		t.Fatalf("manifest: %+v err %q", r.m, r.err)
	}
	a.runChecks(pr.ID)
	h.next(t)
	h.next(t)
	if !r.checks["Container"].ok || r.checks["MySQL"].ok || r.checks["MySQL"].out != "inactive" || len(ran) != 2 {
		t.Fatalf("checks: %+v", r.checks)
	}
	tt := ui.NewTester(a.view, 1440, 900)
	for _, want := range []string{"HR untuk Acme", "Up 3 days (healthy)", "HR produksi", "Sesi development baru", "Mulai chat support"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	a.openProjectChat(pr.ID, false)
	ch := a.cur()
	if ch.dir != ctx || !contains(ch.projects, pr.ID) || !contains(ch.entities, ent) {
		t.Fatalf("support chat: %q %v %v", ch.dir, ch.projects, ch.entities)
	}
	ch.add(roleUser, "absen error", "")
	a.navigate(route{view: viewProject, id: pr.ID})
	a.openProjectChat(pr.ID, false)
	if a.cur() != ch {
		t.Fatal("support chat not reused")
	}
	a.openProjectChat(pr.ID, true)
	if dev := a.cur(); dev == ch || dev.dir != repo || !contains(dev.projects, pr.ID) {
		t.Fatalf("dev session: %q", dev.dir)
	}
	for len(h.updates) > 0 {
		h.next(t)
	}
	ps, _ := st.Projects()
	if len(ps) != 1 || ps[0].ContextDir != ctx || ps[0].MainSession != ch.uid {
		t.Fatalf("stored: %+v", ps)
	}
	saved, _ := st.LoadSessions()
	linked := 0
	for _, s := range saved.List {
		if len(s.Projects) == 1 {
			linked++
		}
	}
	if linked != 2 {
		t.Fatalf("session-project links stored: %d", linked)
	}
	// Without the repo on this device, development is not offered.
	os.RemoveAll(repo)
	a.rt(pr.ID).dir = ""
	a.loadManifest(pr.ID)
	h.next(t)
	a.route = route{view: viewProject, id: pr.ID}
	tt.Frame()
	if !tt.HasText("Repo belum ada di device ini: " + repo + ". Clone dulu bila ingin mengembangkan dari sini.") {
		t.Fatalf("missing repo not explained: %v", tt.Texts())
	}
}

// A scope that hides every project says so instead of "no projects".
func TestProjectsHiddenByScopeAreExplained(t *testing.T) {
	a, _, _ := storeApp(t, fakeRunner{name: "claude"})
	for _, n := range []string{"Northwind", "Acme Group"} {
		a.forms.entityName = n
		a.addEntity()
	}
	var northwind, acme string
	for _, e := range a.ops.entities {
		if e.Name == "Northwind" {
			northwind = e.ID
		} else {
			acme = e.ID
		}
	}
	a.forms.projectName, a.forms.projectEntity = "Acme HR", acme
	a.addProject()
	a.setScope(northwind)
	a.route = route{view: viewProjects}
	tt := ui.NewTester(a.view, 1440, 900)
	if tt.HasText("Belum ada project") || !tt.HasText("1 project tersembunyi oleh cakupan Northwind") {
		t.Fatalf("%v", tt.Texts())
	}
	a.forms.projectName = "Acme HR"
	a.addProject()
	if !strings.Contains(a.forms.projectErr, "tersembunyi oleh cakupan") {
		t.Fatalf("duplicate error: %q", a.forms.projectErr)
	}
	tt.Frame() // the duplicate error above moved the layout
	if err := tt.Click("Tampilkan semua entitas"); err != nil {
		t.Fatal(err)
	}
	if a.prefs.Scope != "" {
		t.Fatal("scope not cleared")
	}
}

// Changing the context folder after the support chat exists: an untouched
// chat moves along; one that already talked is left and replaced.
func TestSupportChatFollowsContextFolder(t *testing.T) {
	a, _, _ := storeApp(t, fakeRunner{name: "claude"})
	repo, notes, other := t.TempDir(), t.TempDir(), t.TempDir()
	a.forms.projectName = "Acme HR"
	a.addProject()
	id := a.ops.projects[0].ID
	a.setProjectDir(id, repo) // the wrong folder first, as on 24 Nov
	a.openProjectChat(id, false)
	first := a.cur()
	a.setProjectDir(id, notes)
	if first.dir != notes {
		t.Fatalf("empty support chat did not move: %q", first.dir)
	}
	a.openProjectChat(id, false)
	if a.cur() != first {
		t.Fatal("moved chat not reused")
	}
	first.add(roleUser, "pertanyaan HR", "")
	a.setProjectDir(id, other)
	if first.dir != notes {
		t.Fatal("a chat that talked was moved")
	}
	a.openProjectChat(id, false)
	if a.cur() == first || a.cur().dir != other {
		t.Fatalf("no new support chat in the new folder: %q", a.cur().dir)
	}
}

// A support chat left in an old folder by an earlier build moves on open.
func TestSupportChatMovesOnOpen(t *testing.T) {
	a, _, _ := storeApp(t, fakeRunner{name: "claude"})
	repo, notes := t.TempDir(), t.TempDir()
	a.forms.projectName = "Acme HR"
	a.addProject()
	id := a.ops.projects[0].ID
	a.setProjectDir(id, repo)
	a.openProjectChat(id, false)
	ch := a.cur()
	ch.dir = repo
	p, _ := a.projectByID(id)
	p.ContextDir = notes // changed by a build without followDir
	_ = a.saveProject(p, "x", "")
	a.openProjectChat(id, false)
	if a.cur() != ch || ch.dir != notes {
		t.Fatalf("support chat not moved on open: %q", ch.dir)
	}
}

// Sessions without any recorded run (imported, or from before runs were
// recorded) still show on the Command Center, one row per session.
func TestCommandCenterListsSessionsWithoutRuns(t *testing.T) {
	h := &fakeHost{updates: make(chan func(), 64)}
	a := newApp(h, []agent.Runner{fakeRunner{name: "claude"}})
	a.cur().title = "Sesi hasil impor"
	a.cur().add(roleUser, "halo", "")
	a.cur().updated = a.now().Add(-2 * time.Hour)
	if len(a.ops.runs) != 0 {
		t.Fatalf("runs %d", len(a.ops.runs))
	}
	for _, size := range [][2]int{{1280, 820}, {1920, 1080}} {
		tt := ui.NewTester(a.view, size[0], size[1])
		for _, want := range []string{"AKTIVITAS AGENT · 1 SESI", "Sesi hasil impor"} {
			if !tt.HasText(want) {
				t.Fatalf("%v: missing %q: %v", size, want, tt.Texts())
			}
		}
		if tt.HasText("Belum ada sesi agent") {
			t.Fatalf("%v: empty state shown with a session", size)
		}
	}
}

func TestAgoShowsLocalDate(t *testing.T) {
	wib := time.FixedZone("WIB", 7*3600)
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, wib)
	at := time.Date(2026, 11, 24, 23, 55, 0, 0, time.UTC) // 25 Nov 06:55 WIB
	if got := ago(now, at); got != "25 Nov" {
		t.Fatalf("ago = %q", got)
	}
}

// The rail switches rooms; each room's sidebar lists only its pages and a
// room reopens on the page last shown in it.
func TestRoomsSwitchAndRemember(t *testing.T) {
	a, _, _ := storeApp(t, fakeRunner{name: "claude"})
	a.navigate(route{view: viewCommand})
	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("Pekerjaan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.view != viewProjects || !tt.HasText("Kalender") || tt.HasText("Command Center") && !tt.HasText("Project") {
		t.Fatalf("work room: %+v %v", a.route, tt.Texts())
	}
	if err := tt.Click("Kalender"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("Agent"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if spaceOf(a.route.view) != "agent" || tt.HasText("Kalender") {
		t.Fatalf("agent room: %+v", a.route)
	}
	if err := tt.Click("Pekerjaan"); err != nil {
		t.Fatal(err)
	}
	if a.route.view != viewCalendar {
		t.Fatalf("room did not reopen its last page: %+v", a.route)
	}
	for _, sec := range a.navSections() {
		for _, it := range sec.items {
			if spaceOf(it.r.view) != sec.space {
				t.Fatalf("%s listed in room %s but belongs to %s", it.label, sec.space, spaceOf(it.r.view))
			}
		}
	}
}

// Agent → Sesi opens on an empty session, reusing one that exists; the
// list still opens a past session.
func TestAgentRoomOpensFreshSession(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	a.cur().title = "Lama"
	a.cur().add(roleUser, "pesan lama", "")
	a.navigate(route{view: viewCommand})
	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("Agent"); err != nil { // the rail
		t.Fatal(err)
	}
	tt.Frame()
	if a.route.view != viewSessions || !a.cur().empty() || len(a.chats) != 2 {
		t.Fatalf("route %+v, empty %v, chats %d", a.route, a.cur().empty(), len(a.chats))
	}
	if err := tt.Click("Lama"); err != nil { // the session list
		t.Fatal(err)
	}
	if a.cur().title != "Lama" {
		t.Fatal("the list did not open the past session")
	}
	tt.Frame()
	tt.Key(ui.Cmd, ui.Key3) // Sesi (⌘3); the breadcrumb also reads "Sesi"
	if !a.cur().empty() || len(a.chats) != 2 {
		var titles []string
		for _, c := range a.chats {
			titles = append(titles, c.title+"/"+strconv.Itoa(len(c.msgs)))
		}
		t.Fatalf("empty session not reused: %d chats %v active %d route %+v", len(a.chats), titles, a.active, a.route)
	}
}

// a domain page starts a session already linked to that domain (and
// to the entity in scope, so the session stays in view).
func TestSessionFromDomainPage(t *testing.T) {
	a, h, _ := storeApp(t, fakeRunner{name: "claude", events: turn("halo dunia", "s-1")})
	old := a.cur()
	old.input = "sesi lama"
	a.send()
	h.drain(t, old)
	sales := a.ops.domains[0]
	a.forms.entityName = "Acme"
	a.addEntity()
	entity := a.ops.entities[len(a.ops.entities)-1]
	a.prefs.Scope = entity.ID
	a.route = route{view: viewDomain, id: sales.ID}
	tt := ui.NewTester(a.view, 1280, 820)
	if err := tt.Click("Sesi baru di domain ini"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	ch := a.cur()
	if ch == old || !ch.empty() || a.route.view != viewSessions {
		t.Fatalf("no fresh session: route %v", a.route)
	}
	if !contains(ch.domains, sales.ID) || !contains(ch.entities, entity.ID) || contains(old.domains, sales.ID) {
		t.Fatalf("links: domains %v entities %v", ch.domains, ch.entities)
	}
	// The domain page lists it.
	a.route = route{view: viewDomain, id: sales.ID}
	tt.Frame()
	if !tt.HasText("Sesi baru") {
		t.Fatalf("domain page: %v", tt.Texts())
	}
}
