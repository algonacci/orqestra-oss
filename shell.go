package main

import (
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	railWidth  = 56
	navWidth   = 248
	panelWidth = 308
)

// The view is rebuilt often. Keep durable state in app, not in ui.Element.
func (a *app) view(c *ui.Context) {
	setLang(a.prefs.Language)
	p := a.pal()
	c.SetTheme(theme(p, a.dark()))
	a.shortcuts(c)
	w, _ := c.Size()
	ui.Column(c).Fill().Background(p.base).Children(func() {
		a.titleBar(c, p)
		a.banners(c, p)
		ui.Row(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			a.rail(c, p)
			if a.prefs.SidebarOpen {
				a.nav(c, p)
			}
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() { a.mainView(c, p) })
			// At small widths the panel goes before the work area is cut.
			if a.panelShown(w) {
				a.contextPanel(c, p)
			}
		})
		a.statusBar(c, p)
	})
	a.commandDialogs(c)
}

// panelShown: the context panel needs the window to leave the main area
// at least 600 px; below that it hides (the toggle and ⌘I still work).
func (a *app) panelShown(w float32) bool {
	return a.prefs.PanelOpen && w >= 1000
}

// mainWidth is what the main area gets of a window w wide.
func (a *app) mainWidth(window float32) float32 {
	w := window - railWidth
	if a.prefs.SidebarOpen {
		w -= navWidth
	}
	if a.panelShown(window) {
		w -= panelWidth
	}
	return w
}

func (a *app) banners(c *ui.Context, p *palette) {
	for _, msg := range []string{a.historyError, a.importError} {
		if msg == "" {
			continue
		}
		ui.Row(c).FillWidth().Padding(8, 16).Gap(12).Background(p.side).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
			ui.Text(c, msg).TextColor(p.danger).FontSize(12).Wrap().Selectable().Grow(1).MinWidth(0)
			if msg == a.historyError && a.saveHistory != nil {
				ghostButton(c, p, T("Coba simpan lagi"), a.persist)
			}
		})
	}
}

func (a *app) mainView(c *ui.Context, p *palette) {
	switch a.route.view {
	case viewQuick:
		a.quickLaunch(c, p)
	case viewProjects:
		a.projectsView(c, p)
	case viewProject:
		a.projectView(c, p)
	case viewBoard:
		a.boardView(c, p)
	case viewCommand:
		a.commandCenter(c, p)
	case viewInbox:
		a.inboxView(c, p)
	case viewInboxItem:
		a.inboxItemView(c, p)
	case viewSessions:
		a.sessionsView(c, p)
	case viewAgents:
		a.agentsView(c, p)
	case viewRuns:
		a.runsView(c, p)
	case viewDomain:
		a.domainView(c, p)
	case viewEntities:
		a.entitiesView(c, p)
	case viewDomains:
		a.domainsView(c, p)
	case viewSettings:
		a.settingsView(c, p)
	case viewAgentModels:
		a.agentModelsView(c, p)
	case viewTasks:
		a.tasksView(c, p)
	case viewTask:
		a.taskView(c, p)
	case viewMyWork:
		a.myWorkView(c, p)
	case viewCalendar:
		a.calendarView(c, p)
	case viewClients:
		a.clientsView(c, p)
	default:
		a.plannedView(c, p)
	}
}

// titleBar spans the window: traffic-light inset, nav toggle, history,
// breadcrumb, entity scope, search, Inbox and the context panel toggle.
func (a *app) titleBar(c *ui.Context, p *palette) {
	bar := c.TitleBar()
	ui.Row(c).Height(max(bar.Height, headerHeight)).Shrink(0).FillWidth().Padding(0, headerSide(bar.Right), 0, headerSide(bar.Left)).Gap(6).
		AlignItems(ui.Center).Background(p.side).BorderWidth(0, 0, 1, 0).BorderColor(p.line).DragWindow().Children(func() {
		iconButton(c, p, icSidebar, T("Navigasi"), a.toggleSidebar).Tooltip(T("Navigasi") + " · " + shortcutHint("B"))
		back := iconButton(c, p, icBack, T("Kembali"), a.goBack).Tooltip(T("Kembali") + " · " + shortcutHint("["))
		back.Disabled(len(a.back) == 0)
		fwd := iconButton(c, p, icRight, T("Maju"), a.goForward).Tooltip(T("Maju") + " · " + shortcutHint("]"))
		fwd.Disabled(len(a.forward) == 0)
		section, page := a.title(a.route)
		ui.Row(c).Gap(6).AlignItems(ui.Center).Padding(0, 0, 0, 6).MinWidth(0).Children(func() {
			if section != "" {
				ui.Text(c, section).FontSize(13).TextColor(p.muted).SingleLine()
				ui.Icon(c, icRight).FontSize(11).TextColor(p.faint)
			}
			ui.Text(c, page).FontSize(13).FontWeight(600).TextColor(p.text).SingleLine().MinWidth(0)
		})
		ui.Spacer(c)
		a.scopeSwitcher(c, p)
		search := ui.ButtonBase(c).Height(30).Padding(0, 10).Radius(8).Border(1, p.line).Background(p.base).Label(T("Cari dan perintah"))
		search.OnClick(a.openCommands)
		if search.Hovered() {
			search.Background(p.hover)
		}
		search.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icSearch).FontSize(13).TextColor(p.muted)
				ui.Text(c, T("Cari atau jalankan…")).FontSize(12.5).TextColor(p.muted)
				ui.Text(c, shortcutHint("K")).Font(monoFont).FontSize(11).TextColor(p.faint)
			})
		})
		n := len(a.ops.inbox)
		inbox := ui.ButtonBase(c).Height(30).Padding(0, 8).Radius(8).Label(Tf("Inbox, %d menunggu", n))
		inbox.OnClick(func() { a.navigate(route{view: viewInbox}) })
		inbox.Tooltip("Inbox · " + shortcutHint("2"))
		if inbox.Hovered() {
			inbox.Background(p.hover)
		}
		inbox.Children(func() {
			ui.Row(c).Gap(5).AlignItems(ui.Center).Children(func() {
				tone := p.muted
				if a.waitingApprovals() > 0 {
					tone = p.warn
				}
				ui.Icon(c, icInbox).FontSize(15).TextColor(tone)
				if n > 0 {
					ui.Text(c, strconv.Itoa(n)).Font(monoFont).FontSize(11).FontWeight(600).TextColor(tone)
				}
			})
		})
		iconButton(c, p, icPanel, T("Panel konteks"), a.togglePanel).Tooltip(T("Panel konteks") + " · " + shortcutHint("I"))
	})
}

// waitingApprovals counts permission prompts waiting now.
func (a *app) waitingApprovals() int {
	return len(a.pendingApprovals())
}

func (a *app) scopeSwitcher(c *ui.Context, p *palette) {
	label := T("Semua entitas")
	if name, ok := a.scopeEntity(); ok {
		label = name
	}
	b := ui.ButtonBase(c).Height(30).Padding(0, 10).Radius(8).Border(1, p.line).Label(T("Cakupan entitas: ") + label)
	b.OnClick(func() { a.scopeMenu = !a.scopeMenu })
	b.Tooltip(T("Saring semua tampilan ke satu entitas"))
	if b.Hovered() || a.scopeMenu {
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icBuilding).FontSize(13).TextColor(p.accent)
			ui.Text(c, label).FontSize(12.5).TextColor(p.text).SingleLine().MaxWidth(180)
			ui.Icon(c, icDown).FontSize(10).TextColor(p.faint)
		})
	})
	ui.PopoverBase(c, b, &a.scopeMenu, func(panel ui.Element) {
		panel.AttachTo(b, ui.AnchorBottomRight, ui.AnchorTopRight).MarginY(6).
			Width(260).Padding(6).Gap(1).Radius(12).Background(p.raised).Border(1, p.line).
			Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.28))
		row := func(id, name string) {
			c.Key("scope:" + id)
			r := ui.ButtonBase(c).FillWidth().Height(32).Padding(0, 8).Radius(8).Label(T("Cakupan ") + name)
			r.OnClick(func() { a.scopeMenu = false; a.setScope(id) })
			if r.Hovered() {
				r.Background(p.hover)
			}
			r.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, name).FontSize(13).TextColor(p.text).SingleLine()
					ui.Spacer(c)
					if a.prefs.Scope == id {
						ui.Icon(c, icCheck).FontSize(14).TextColor(p.accent)
					}
				})
			})
		}
		row("", T("Semua entitas"))
		active := 0
		for _, e := range a.ops.entities {
			if e.Archived.IsZero() {
				row(e.ID, e.Name)
				active++
			}
		}
		if active == 0 {
			ui.Text(c, T("Belum ada entitas. Tambahkan Contoso, Northwind, atau entitas lain di Sistem → Entitas.")).
				FontSize(11.5).TextColor(p.muted).Wrap().Padding(6, 8)
		}
		m := ui.ButtonBase(c).FillWidth().Height(32).Padding(0, 8).Radius(8).Label(T("Kelola entitas"))
		m.OnClick(func() { a.scopeMenu = false; a.navigate(route{view: viewEntities}) })
		if m.Hovered() {
			m.Background(p.hover)
		}
		m.Children(func() {
			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icSettings).FontSize(13).TextColor(p.muted)
				ui.Text(c, T("Kelola entitas…")).FontSize(12.5).TextColor(p.text)
			})
		})
	})
}

// rail switches the room: one icon per space, Sistem at the bottom.
func (a *app) rail(c *ui.Context, p *palette) {
	cur := spaceOf(a.route.view)
	ui.Column(c).Width(railWidth).FillHeight().Padding(10, 0).Gap(6).AlignItems(ui.Center).
		Background(p.side).BorderWidth(0, 1, 0, 0).BorderColor(p.line).Children(func() {
		for _, sp := range spaces {
			c.Key("rail:" + sp.id)
			a.railButton(c, p, sp, sp.id == cur)
		}
		ui.Spacer(c)
		c.Key("rail:system")
		a.railButton(c, p, systemSpace, cur == "system")
	})
}

func (a *app) railButton(c *ui.Context, p *palette, sp space, active bool) {
	b := ui.ButtonBase(c).Size(40, 40).Center().Radius(10).Label(T(sp.label)).Tooltip(T(sp.label))
	b.OnClick(func() {
		if active && !a.prefs.SidebarOpen {
			a.toggleSidebar()
			return
		}
		a.openSpace(sp.id)
	})
	switch {
	case active:
		b.Background(p.soft)
	case b.Hovered():
		b.Background(p.hover)
	}
	tone := p.muted
	if active {
		tone = p.accent
	}
	// A dot for what waits in the room: approvals and the Inbox at home,
	// running agents in Agent.
	var dot ui.Color
	show := false
	switch sp.id {
	case "home":
		if len(a.ops.inbox) > 0 {
			dot, show = p.muted, true
		}
		if a.waitingApprovals() > 0 {
			dot = p.warn
		}
	case "agent":
		if a.waitingApprovals() > 0 {
			dot, show = p.warn, true
		} else if a.runningCount() > 0 {
			dot, show = p.accent, true
		}
	}
	b.Children(func() {
		ui.Icon(c, sp.ic).FontSize(19).TextColor(tone)
		if show {
			ui.Column(c).Absolute().Top(6).Right(6).Size(8, 8).Radius(4).Background(dot)
		}
	})
}

// nav is the current room's sidebar: its title, its pages and, in the
// Agent room, the sessions grouped by what they need.
func (a *app) nav(c *ui.Context, p *palette) {
	cur := spaceOf(a.route.view)
	sp := spaceByID(cur)
	ui.Column(c).Width(navWidth).FillHeight().Background(p.side).BorderWidth(0, 1, 0, 0).BorderColor(p.line).Children(func() {
		ui.Row(c).FillWidth().Padding(16, 16, 8, 18).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T(sp.label)).FontSize(16).FontWeight(650).TextColor(p.text).Grow(1)
			if cur == "agent" {
				b := iconButton(c, p, icPlus, T("Sesi baru"), a.newSession)
				b.Tooltip(T("Sesi baru") + " · " + shortcutHint("N"))
			}
		})
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(0, 8, 12, 8).Gap(1).Children(func() {
				for _, sec := range a.navSections() {
					if sec.space != cur || (sec.title == "PAPAN" && len(sec.items) == 0) {
						continue
					}
					if sec.title != "" {
						ui.Text(c, T(sec.title)).Font(monoFont).FontSize(10).TextColor(p.faint).Padding(14, 10, 5, 10)
					}
					for _, it := range sec.items {
						if it.r.view == viewAgents || it.r.view == viewRuns {
							continue
						}
						c.Key(fmt.Sprintf("nav:%d:%s", it.r.view, it.r.id))
						a.navRow(c, p, it)
					}
					if sec.space == "ops" && len(sec.items) == 0 {
						ui.Text(c, T("Semua domain diarsipkan")).FontSize(11.5).TextColor(p.faint).Padding(2, 10)
					}
				}
				if cur == "agent" {
					a.sessionGroups(c, p)
				}
			})
		})
	})
}

// sessionGroups lists the sessions in scope: those waiting for the owner,
// those working, then the rest by last activity.
func (a *app) sessionGroups(c *ui.Context, p *palette) {
	var asking, running, rest []int
	for i, ch := range a.chats {
		if (!a.inScope(ch) && i != a.active) || ch.draft() {
			continue
		}
		switch {
		case ch.pending != nil:
			asking = append(asking, i)
		case ch.busy:
			running = append(running, i)
		default:
			rest = append(rest, i)
		}
	}
	group := func(title string, idx []int) {
		if len(idx) == 0 {
			return
		}
		sort.SliceStable(idx, func(i, j int) bool { return a.chats[idx[i]].updated.After(a.chats[idx[j]].updated) })
		ui.Text(c, fmt.Sprintf("%s · %d", T(title), len(idx))).Font(monoFont).FontSize(10).TextColor(p.faint).Padding(16, 10, 5, 10)
		for _, i := range idx {
			c.Key(a.chats[i].id)
			a.chatRow(c, p, i, a.chats[i])
		}
	}
	group(N("PERLU IZIN"), asking)
	group(N("SEDANG JALAN"), running)
	sort.SliceStable(rest, func(i, j int) bool { return a.chats[rest[i]].updated.After(a.chats[rest[j]].updated) })
	groups, loose := a.folderGroups(rest)
	for _, folder := range groups {
		c.Key("folder:" + folder.dir)
		ui.Column(c).FillWidth().Gap(2).Children(func() {
			a.folderHeader(c, p, folder)
			if !a.folderCollapsed(folder.dir) {
				for _, i := range folder.idx {
					c.Key(a.chats[i].id)
					a.chatRow(c, p, i, a.chats[i])
				}
			}
		})
	}
	link(c, p, T("Tambah folder"), a.addFolder)
	group(N("SESI"), loose)
	if name, ok := a.scopeEntity(); ok && len(asking)+len(running)+len(rest) == 0 {
		empty(c, p, T("Belum ada sesi untuk ")+name, Tf("Hubungkan sesi ke entitas ini lewat Inspector (%s).", shortcutHint("I")))
	}
}

func (a *app) navRow(c *ui.Context, p *palette, it navItem) {
	active := a.route.view == it.r.view && (it.r.id == "" || a.route.id == it.r.id) ||
		it.r.view == viewInbox && a.route.view == viewInboxItem ||
		it.r.view == viewSessions && (a.route.view == viewAgents || a.route.view == viewRuns)
	b := ui.ButtonBase(c).FillWidth().Height(30).Padding(0, 10).Radius(7).Label(it.label)
	b.OnClick(func() {
		if it.r.view == viewSessions {
			a.freshSession() // a new empty session, not the last chat
			return
		}
		a.navigate(it.r)
	})
	if it.key != "" {
		b.Tooltip(it.label + " · " + shortcutHint(it.key))
	}
	switch {
	case active:
		b.Background(p.soft)
	case b.Hovered():
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(9).AlignItems(ui.Center).Children(func() {
			tone := p.muted
			if active {
				tone = p.accent
			}
			ui.Icon(c, it.ic).FontSize(14).TextColor(tone)
			ui.Text(c, it.label).FontSize(13).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			switch it.r.view {
			case viewInbox:
				if n := len(a.ops.inbox); n > 0 {
					tone := p.muted
					if a.waitingApprovals() > 0 {
						tone = p.warn
					}
					ui.Text(c, strconv.Itoa(n)).Font(monoFont).FontSize(10.5).TextColor(tone)
				}
			case viewSessions:
				if n := a.runningCount(); n > 0 {
					ui.Column(c).Size(6, 6).Radius(3).Background(p.accent)
					ui.Text(c, strconv.Itoa(n)).Font(monoFont).FontSize(10.5).TextColor(p.muted)
				}
			case viewDomain:
				if n := a.domainSessionCount(it.r.id); n > 0 {
					ui.Text(c, strconv.Itoa(n)).Font(monoFont).FontSize(10.5).TextColor(p.faint)
				}
			}
		})
	})
}

func (a *app) runningCount() int {
	n := 0
	for _, ch := range a.chats {
		if ch.busy {
			n++
		}
	}
	return n
}

// statusBar: sync, running agents, today's cost, the current account's limit.
func (a *app) statusBar(c *ui.Context, p *palette) {
	ui.Row(c).FillWidth().Height(26).Padding(0, 12).Gap(14).AlignItems(ui.Center).Background(p.side).
		BorderWidth(1, 0, 0, 0).BorderColor(p.line).Children(func() {
		item := func(text string, tone ui.Color) {
			ui.Text(c, text).Font(monoFont).FontSize(10.5).TextColor(tone).SingleLine()
		}
		if n := a.runningCount(); n > 0 {
			item(Tf("%d agent jalan", n), p.accent)
		} else {
			item(T("tidak ada agent jalan"), p.faint)
		}
		cost, runs := a.costSince(startOfDay(a.now()))
		item(Tf("hari ini $%.2f · %d run", cost, runs), p.muted)
		ui.Spacer(c)
		if acc := a.accountOf(a.cur()); acc != "" {
			if l, ok := a.limits[acc]; ok && l.Known() {
				item("claude "+acc+" · "+limitText(l), p.muted)
			}
		}
	})
}

func startOfDay(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// costSince sums the recorded runs started at or after t, in scope.
func (a *app) costSince(t time.Time) (float64, int) {
	var cost float64
	n := 0
	for _, r := range a.ops.runs {
		if r.Started.Before(t) {
			break // newest first
		}
		if !a.sessionInScope(r.SessionID) {
			continue
		}
		cost += r.CostUSD
		n++
	}
	return cost, n
}

// sessionInScope applies the entity scope to a session by UID; sessions
// deleted since stay visible only without a scope.
func (a *app) sessionInScope(uid string) bool {
	if _, ok := a.scopeEntity(); !ok {
		return true
	}
	for _, ch := range a.chats {
		if ch.uid == uid {
			return a.inScope(ch)
		}
	}
	return false
}

func (a *app) contextPanel(c *ui.Context, p *palette) {
	ui.Column(c).Width(panelWidth).FillHeight().Background(p.side).BorderWidth(0, 0, 0, 1).BorderColor(p.line).Children(func() {
		ui.Row(c).FillWidth().Height(38).Padding(0, 8).Gap(2).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
			tab := func(id int, label string) {
				b := ui.ButtonBase(c).Height(28).Padding(0, 10).Radius(7).Label(label)
				b.OnClick(func() { a.panelTab = id })
				if a.panelTab == id {
					b.Background(p.base)
				} else if b.Hovered() {
					b.Background(p.hover)
				}
				b.Children(func() {
					tone := p.muted
					if a.panelTab == id {
						tone = p.text
					}
					ui.Text(c, label).FontSize(12.5).FontWeight(600).TextColor(tone)
				})
			}
			tab(tabInspector, "Inspector")
			if a.panelTab == tabAgent {
				tab(tabAgent, "Agent")
			}
			ui.Spacer(c)
			if a.panelTab == tabAgent {
				iconButton(c, p, icX, T("Tutup panel agent"), func() { a.panelTab = tabInspector })
			} else if a.route.view != viewSessions {
				b := iconButton(c, p, icSparkles, T("Tanya agent"), a.askAgent)
				b.Tooltip(T("Buka sesi agent di panel ini"))
			}
		})
		if a.panelTab == tabAgent && a.route.view != viewSessions {
			a.agentPanel(c, p)
			return
		}
		ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(14).Gap(14).Children(func() { a.inspector(c, p) })
		})
	})
}

// agentPanel is the current session, compact, beside whatever the main
// area shows. It opens only on request.
func (a *app) agentPanel(c *ui.Context, p *palette) {
	ch := a.cur()
	ui.Row(c).FillWidth().Padding(8, 12).Gap(6).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
		ui.Text(c, chatTitle(ch)).FontSize(12.5).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
		link := ui.ButtonBase(c).Height(24).Padding(0, 8).Radius(6).Label(T("Buka di Sesi"))
		link.OnClick(func() { a.navigate(route{view: viewSessions}) })
		if link.Hovered() {
			link.Background(p.hover)
		}
		link.Children(func() { ui.Text(c, T("Buka penuh")).FontSize(11.5).TextColor(p.accent) })
	})
	a.timeline(c, p, true)
	a.composer(c, p, true)
}

// page is the frame of a main-area page: a header with a title, a line of
// context and actions, then scrolling content.
func page(c *ui.Context, p *palette, title, sub string, actions func(), body func()) {
	ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).FillWidth().Padding(22, 28, 28, 28).Gap(18).Children(func() {
			ui.Row(c).FillWidth().Gap(12).AlignItems(ui.Center).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, title).FontSize(22).FontWeight(650).TextColor(p.text)
					if sub != "" {
						ui.Text(c, sub).FontSize(13).TextColor(p.muted).Wrap()
					}
				})
				if actions != nil {
					actions()
				}
			})
			body()
		})
	})
}

// card is a bordered block with a small monospace heading.
func card(c *ui.Context, p *palette, heading string, body func()) ui.Element {
	return ui.Column(c).Padding(14, 16).Gap(10).Radius(12).Background(p.raised).Border(1, p.line).Children(func() {
		if heading != "" {
			ui.Text(c, heading).Font(monoFont).FontSize(10.5).FontWeight(600).TextColor(p.faint)
		}
		body()
	})
}

// empty is an honest empty state: what is missing and how it appears.
func empty(c *ui.Context, p *palette, title, body string) {
	ui.Column(c).FillWidth().Padding(14, 4).Gap(4).Children(func() {
		ui.Text(c, title).FontSize(13).FontWeight(600).TextColor(p.text)
		if body != "" {
			ui.Text(c, body).FontSize(12.5).TextColor(p.muted).Wrap()
		}
	})
}

// pill is a small status label.
func pill(c *ui.Context, p *palette, text string, tone ui.Color) {
	ui.Text(c, text).Font(monoFont).FontSize(10.5).TextColor(tone).Padding(2, 7).Radius(10).Border(1, p.line)
}

func property(c *ui.Context, p *palette, label, value string) {
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		ui.Text(c, label).Font(monoFont).FontSize(10).TextColor(p.faint)
		ui.Text(c, value).FontSize(12.5).TextColor(p.text).Wrap().Selectable()
	})
}
