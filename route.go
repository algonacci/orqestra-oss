package main

import (
	"github.com/egoist/mygo/ui"
)

// Navigation: one route says what the main area shows. Views read the
// route and the app's in-memory model; navigate is the only way to change
// it, so back/forward, the nav, the palette and notifications agree.

type viewID int

const (
	viewCommand viewID = iota
	viewInbox
	viewMyWork
	viewDomain // id = domain ID
	viewProjects
	viewTasks
	viewCalendar
	viewAgents
	viewSessions
	viewRuns
	viewWorkflows
	viewKnowledge
	viewEntities
	viewDomains
	viewSettings
	viewQuick       // Quick Launch: cards to every place, above the Command Center
	viewProject     // id = project ID: the project's workspace
	viewBoard       // id = project ID + "/" + board ID (board.go)
	viewAgentModels // Sistem → Agent & model (agentprefs.go)
	viewTask        // id = task ID (tasks_view.go)
	viewClients     // Pekerjaan → Klien
	viewInboxItem
)

type route struct {
	view viewID
	id   string
}

type navItem struct {
	r     route
	label string
	ic    *ui.SVG
	key   string // shortcut digit, "" for none
}

// Context panel tabs. The Inspector is the default; the Agent tab opens only
// when asked for.
const (
	tabInspector = iota
	tabAgent
)

const historyKeep = 50

// navigate shows r and remembers where the owner came from.
func (a *app) navigate(r route) {
	if a.closed || a.modal() {
		return
	}
	if r == a.route {
		return
	}
	a.back = append(a.back, a.route)
	if len(a.back) > historyKeep {
		a.back = a.back[len(a.back)-historyKeep:]
	}
	a.forward = nil
	a.show(r)
}

func (a *app) show(r route) {
	a.route = r
	if a.spaceRoute == nil {
		a.spaceRoute = map[string]route{}
	}
	a.spaceRoute[spaceOf(r.view)] = r
	if r.view == viewProject {
		a.loadManifest(r.id)
	}
	if r.view == viewBoard {
		a.openBoard(r.id)
	}
	if r.view == viewProjects {
		a.loadManifests()
	}
	if r.view == viewSessions {
		a.cur().focus = true
		a.seen(a.cur())
		if a.panelTab == tabAgent {
			a.panelTab = tabInspector // the session is in the main area already
		}
	}
}

func (a *app) goBack() {
	if n := len(a.back); n > 0 && !a.modal() {
		a.forward = append(a.forward, a.route)
		r := a.back[n-1]
		a.back = a.back[:n-1]
		a.show(r)
	}
}

func (a *app) goForward() {
	if n := len(a.forward); n > 0 && !a.modal() {
		a.back = append(a.back, a.route)
		r := a.forward[n-1]
		a.forward = a.forward[:n-1]
		a.show(r)
	}
}

// freshSession opens Agent → Sesi on an empty session (owner, 28 Nov:
// "maunya new session kosongan", not the last chat): an empty one that
// exists is reused, otherwise one is made with the current agent and folder.
// Picking a session in the list (openSession) still opens that session.
func (a *app) freshSession() {
	if a.closed || a.quitting || a.modal() {
		return
	}
	idx := -1
	for i, ch := range a.chats {
		if ch.draft() {
			idx = i
			break
		}
	}
	if idx >= 0 {
		a.selectChat(idx)
	} else {
		a.openChat(a.newSessionAgent(), a.cur().dir)
	}
	a.navigate(route{view: viewSessions})
	a.cur().focus = true
}

// openSession shows the session at index i in Agent → Sesi.
func (a *app) openSession(i int) {
	a.selectChat(i)
	a.navigate(route{view: viewSessions})
}

func (a *app) togglePanel() {
	a.changePrefs(func(s *settings) { s.PanelOpen = !s.PanelOpen })
}

// askAgent opens the Agent tab of the context panel, on demand.
func (a *app) askAgent() {
	if a.route.view == viewSessions {
		a.cur().focus = true
		return
	}
	if !a.prefs.PanelOpen {
		a.changePrefs(func(s *settings) { s.PanelOpen = true })
	}
	a.panelTab = tabAgent
	a.cur().focus = true
}

func (a *app) setScope(entityID string) {
	a.changePrefs(func(s *settings) { s.Scope = entityID })
}

// scopeEntity is the entity the views are filtered to, if any.
func (a *app) scopeEntity() (name string, ok bool) {
	if a.prefs.Scope == "" {
		return "", false
	}
	for _, e := range a.ops.entities {
		if e.ID == a.prefs.Scope {
			return e.Name, true
		}
	}
	return "", false
}

// inScope reports whether ch belongs to the selected entity scope.
func (a *app) inScope(ch *chat) bool {
	if _, ok := a.scopeEntity(); !ok {
		return true
	}
	return contains(ch.entities, a.prefs.Scope)
}

// Spaces split the app into a few rooms. The rail on the far left switches the room; the
// sidebar lists only that room's pages, so no list is longer than a screen
// and the session list lives beside the chat instead of in its own column.
type space struct {
	id    string
	label string
	ic    *ui.SVG
}

var (
	spaces = []space{
		{"home", N("Beranda"), icGauge},
		{"agent", N("Agent"), icBot},
		{"ops", N("Operasi"), icGrid},
		{"work", N("Pekerjaan"), icLayers},
		{"knowledge", N("Pengetahuan"), icBook},
	}
	systemSpace = space{"system", N("Sistem"), icSettings}
)

// spaceOf is the room a view belongs to.
func spaceOf(v viewID) string {
	switch v {
	case viewQuick, viewCommand, viewInbox, viewInboxItem, viewMyWork:
		return "home"
	case viewAgents, viewSessions, viewRuns:
		return "agent"
	case viewDomain:
		return "ops"
	case viewProjects, viewProject, viewBoard, viewTasks, viewCalendar, viewTask, viewClients:
		return "work"
	case viewWorkflows, viewKnowledge:
		return "knowledge"
	}
	return "system"
}

func spaceByID(id string) space {
	for _, s := range spaces {
		if s.id == id {
			return s
		}
	}
	return systemSpace
}

type navSection struct {
	space string
	title string
	items []navItem
}

// navSections are every page by room, in rail order; the sidebar shows the
// current room's, the palette all of them.
func (a *app) navSections() []navSection {
	var domains []navItem
	for _, d := range a.ops.domains {
		if d.Archived.IsZero() {
			domains = append(domains, navItem{r: route{viewDomain, d.ID}, label: d.Name, ic: domainIcon(d.Key)})
		}
	}
	return []navSection{
		{"home", "", []navItem{
			{route{viewQuick, ""}, T("Quick Launch"), icZap, "0"},
			{route{viewCommand, ""}, T("Command Center"), icGauge, "1"},
			{route{viewInbox, ""}, T("Inbox"), icInbox, "2"},
			{route{viewMyWork, ""}, T("Pekerjaan saya"), icCheckCircle, ""},
		}},
		{"agent", "", []navItem{
			{route{viewSessions, ""}, T("Sesi"), icChat, "3"},
			{route{viewAgents, ""}, T("Agent"), icBot, ""},
			{route{viewRuns, ""}, T("Run"), icActivity, ""},
		}},
		{"ops", N("DOMAIN"), domains},
		{"work", "", []navItem{
			{route{viewProjects, ""}, T("Project"), icLayers, ""},
			{route{viewTasks, ""}, T("Task"), icList, ""},
			{route{viewCalendar, ""}, T("Kalender"), icCalendar, ""},
			{route{viewClients, ""}, T("Klien"), icBriefcase, ""},
		}},
		{"work", N("PAPAN"), a.boardNav()},
		{"knowledge", "", []navItem{
			{route{viewWorkflows, ""}, T("Workflow"), icWorkflow, ""},
			{route{viewKnowledge, ""}, T("Knowledge"), icBook, ""},
		}},
		{"system", "", []navItem{
			{route{viewSettings, ""}, T("Pengaturan"), icSettings, ""},
			{route{viewAgentModels, ""}, T("Agent & model"), icBot, ""},
			{route{viewEntities, ""}, T("Entitas"), icBuilding, ""},
			{route{viewDomains, ""}, T("Domain operasional"), icGrid, ""},
		}},
	}
}

// openSpace shows the page last open in a room, or its first page.
func (a *app) openSpace(id string) {
	if r, ok := a.spaceRoute[id]; ok {
		if r.view == viewSessions {
			a.freshSession()
			return
		}
		a.navigate(r)
		return
	}
	if id == "agent" {
		a.freshSession()
		return
	}
	for _, sec := range a.navSections() {
		if sec.space == id && len(sec.items) > 0 {
			a.navigate(sec.items[0].r)
			return
		}
	}
}

// title is the breadcrumb of the current route: section › page.
func (a *app) title(r route) (section, page string) {
	switch r.view {
	case viewQuick:
		return "", T("Quick Launch")
	case viewCommand:
		return "", T("Command Center")
	case viewInbox:
		return "", T("Inbox")
	case viewInboxItem:
		if it, ok := a.inboxByID(r.id); ok {
			return T("Inbox"), it.Title
		}
		return "", T("Inbox")
	case viewMyWork:
		return "", T("Pekerjaan saya")
	case viewDomain:
		for _, d := range a.ops.domains {
			if d.ID == r.id {
				return T("Operasi"), d.Name
			}
		}
		return T("Operasi"), T("Domain")
	case viewProjects:
		return T("Pekerjaan"), T("Project")
	case viewProject:
		if pr, i := a.projectByID(r.id); i >= 0 {
			return T("Project"), pr.Name
		}
		return T("Pekerjaan"), T("Project")
	case viewBoard:
		pid, _ := splitBoardID(r.id)
		pr, _ := a.projectByID(pid)
		if _, d, ok := a.boardDef(r.id); ok {
			return pr.Name, d.Title
		}
		return T("Pekerjaan"), T("Papan")
	case viewTasks:
		return T("Pekerjaan"), T("Task")
	case viewCalendar:
		return T("Pekerjaan"), T("Kalender")
	case viewClients:
		return T("Pekerjaan"), T("Klien")
	case viewTask:
		if t, i := a.taskByID(r.id); i >= 0 {
			return T("Task"), t.Title
		}
		return T("Pekerjaan"), T("Task")
	case viewAgents:
		return T("Agent"), T("Agent")
	case viewSessions:
		return T("Agent"), T("Sesi")
	case viewRuns:
		return T("Agent"), T("Run")
	case viewWorkflows:
		return "", T("Workflow")
	case viewKnowledge:
		return "", T("Knowledge")
	case viewEntities:
		return T("Sistem"), T("Entitas")
	case viewDomains:
		return T("Sistem"), T("Domain operasional")
	case viewSettings:
		return T("Sistem"), T("Pengaturan")
	case viewAgentModels:
		return T("Sistem"), T("Agent & model")
	}
	return "", ""
}

func domainIcon(key string) *ui.SVG {
	switch key {
	case "sales":
		return icTrending
	case "marketing":
		return icMegaphone
	case "development":
		return icCode
	case "rnd":
		return icFlask
	case "finance":
		return icWallet
	case "hr":
		return icUsers
	case "business_ops":
		return icBriefcase
	case "customer_success":
		return icHeart
	}
	return icGrid
}
