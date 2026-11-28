package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// The Command Center is the landing page. Every number on it comes from the
// database or from sessions running now; where no data exists yet it says
// so instead of showing a placeholder metric.

func (a *app) chatByUID(uid string) (*chat, int) {
	for i, ch := range a.chats {
		if ch.uid == uid {
			return ch, i
		}
	}
	return nil, -1
}

func (a *app) domainSessionCount(id string) int {
	n := 0
	for _, ch := range a.chats {
		if contains(ch.domains, id) && a.inScope(ch) {
			n++
		}
	}
	return n
}

// scopedRuns are the recorded runs inside the entity scope, newest first.
func (a *app) scopedRuns(since time.Time) []store.Run {
	var out []store.Run
	for _, r := range a.ops.runs {
		if r.Started.Before(since) {
			break
		}
		if a.sessionInScope(r.SessionID) {
			out = append(out, r)
		}
	}
	return out
}

func (a *app) scopedEvents() []store.Event {
	if _, ok := a.scopeEntity(); !ok {
		return a.ops.events
	}
	var out []store.Event
	for _, e := range a.ops.events {
		switch {
		case e.EntityID == a.prefs.Scope, e.SubjectKind == "entity" && e.SubjectID == a.prefs.Scope:
			out = append(out, e)
		case e.SubjectKind == "session" && a.sessionInScope(e.SubjectID):
			out = append(out, e)
		}
	}
	return out
}

func (a *app) scopedInbox() []store.InboxItem {
	var out []store.InboxItem
	for _, i := range a.ops.inbox {
		if a.sessionInScope(i.SessionID) {
			out = append(out, i)
		}
	}
	return out
}

// ccWide is the main-area width from which the Command Center uses two
// columns. It is measured on the main area, not the window: with the
// sidebar and the Inspector open a 1180 px window leaves ~620 px, too
// narrow for two columns of rows with titles.
const ccWide = 900

func (a *app) commandCenter(c *ui.Context, p *palette) {
	w, _ := c.Size()
	wide := a.mainWidth(w) >= ccWide
	scope := T("semua entitas")
	if name, ok := a.scopeEntity(); ok {
		scope = name
	}
	sub := T("Operasional") + " · " + scope + " · " + a.now().Format("Mon, 2 Jan 2006")
	page(c, p, T("Command Center"), sub, func() {
		primaryButton(c, p, T("Sesi agent baru"), a.newSession)
	}, func() {
		// Two independent columns, not rows of pairs: cards of different
		// heights stack under each other instead of leaving holes beside
		// the shorter one. The left column is what needs attention and
		// what moved; the right column is state.
		if wide {
			ui.Row(c).FillWidth().Gap(14).AlignItems(ui.Start).Children(func() {
				ui.Column(c).Grow(3).MinWidth(0).Gap(14).Children(func() {
					a.needsYou(c, p)
					a.agentActivity(c, p)
					a.recentEvents(c, p)
				})
				ui.Column(c).Grow(2).MinWidth(0).Gap(14).Children(func() {
					a.health(c, p)
					a.activeWork(c, p)
					a.byDomain(c, p)
				})
			})
			return
		}
		ui.Column(c).FillWidth().Gap(14).Children(func() {
			a.needsYou(c, p)
			a.agentActivity(c, p)
			a.activeWork(c, p)
			a.health(c, p)
			a.byDomain(c, p)
			a.recentEvents(c, p)
		})
	})
}

func (a *app) needsYou(c *ui.Context, p *palette) {
	waiting := a.pendingApprovals()
	items := a.scopedInbox()
	card(c, p, Tf("PERLU KAMU · %d", len(items)), func() {
		shown := 0
		for _, ch := range waiting {
			if !a.inScope(ch) {
				continue
			}
			c.Key("approve:" + ch.uid)
			a.approvalRow(c, p, ch)
			shown++
		}
		for _, it := range items {
			if it.Kind == "approval" || shown >= 6 {
				continue // live approvals are above, with their buttons
			}
			c.Key("inbox:" + it.ID)
			a.inboxRow(c, p, it, true)
			shown++
		}
		if shown == 0 {
			empty(c, p, T("Tidak ada yang menunggu keputusanmu"), T("Izin agent, run yang gagal, dan run yang selesai di luar pandanganmu muncul di sini."))
		}
		if len(items) > shown {
			link(c, p, Tf("Lihat semua %d di Inbox", len(items)), func() { a.navigate(route{view: viewInbox}) })
		}
	}).FillWidth()
}

// approvalRow is one live permission prompt with its answers inline.
func (a *app) approvalRow(c *ui.Context, p *palette, ch *chat) {
	r := ch.pending.req
	ui.Column(c).FillWidth().Padding(10, 12).Gap(8).Radius(10).Background(p.base).Border(1, p.warn).Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icAlert).FontSize(13).TextColor(p.warn)
			ui.Text(c, Tf("%s minta izin · %s", a.runnerOf(ch).Name(), r.Tool)).FontSize(12.5).FontWeight(600).TextColor(p.text).SingleLine()
			ui.Text(c, chatTitle(ch)).FontSize(12).TextColor(p.muted).SingleLine().Grow(1).MinWidth(0)
		})
		ui.Text(c, r.Summary).Font(monoFont).FontSize(11.5).TextColor(p.text).Wrap().Selectable().FillWidth().
			Padding(6, 8).Radius(6).Background(p.raised)
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			_, i := a.chatByUID(ch.uid)
			link(c, p, T("Buka sesi"), func() { a.openSession(i) })
			ui.Spacer(c)
			ghostButton(c, p, T("Tolak"), func() { a.answer(ch, false, false) })
			primaryButton(c, p, T("Izinkan"), func() { a.answer(ch, true, false) })
		})
	})
}

func (a *app) health(c *ui.Context, p *palette) {
	today := a.scopedRuns(startOfDay(a.now()))
	week := a.scopedRuns(startOfDay(a.now()).AddDate(0, 0, -6))
	card(c, p, T("KESEHATAN OPERASIONAL"), func() {
		line := func(label, value string, tone ui.Color) {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Text(c, label).FontSize(12.5).TextColor(p.muted).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, value).Font(monoFont).FontSize(12).TextColor(tone).SingleLine()
			})
		}
		running := 0
		for _, ch := range a.chats {
			if ch.busy && a.inScope(ch) {
				running++
			}
		}
		line(T("Agent jalan sekarang"), fmt.Sprint(running), p.text)
		if len(today) == 0 {
			line(T("Run hari ini"), T("belum ada"), p.faint)
		} else {
			ok, failed := 0, 0
			for _, r := range today {
				switch r.Status {
				case "done":
					ok++
				case "error", "interrupted":
					failed++
				}
			}
			tone := p.text
			if failed > 0 {
				tone = p.warn
			}
			line(T("Run hari ini"), Tf("%d · %d selesai · %d gagal", len(today), ok, failed), tone)
		}
		sum := func(rs []store.Run) (c float64) {
			for _, r := range rs {
				c += r.CostUSD
			}
			return c
		}
		line(T("Biaya hari ini / 7 hari"), fmt.Sprintf("$%.2f / $%.2f", sum(today), sum(week)), p.text)
		for _, pr := range a.profiles {
			if l, ok := a.limits[pr.Name]; ok && l.Known() {
				c.Key("limit:" + pr.Name)
				line("Claude "+pr.Name, limitText(l), p.text)
			}
		}
		if len(a.profiles) == 0 {
			line(T("Akun Claude"), T("tidak ada profil"), p.faint)
		}
	}).FillWidth()
}

func (a *app) activeWork(c *ui.Context, p *palette) {
	k := a.ops.counts
	card(c, p, T("PEKERJAAN AKTIF"), func() {
		shown := 0
		for _, pr := range a.ops.projects {
			if !pr.Archived.IsZero() || !a.projectInScope(pr) {
				continue
			}
			shown++
			r := route{view: viewProject, id: pr.ID}
			c.Key("aw:" + pr.ID)
			mark, tone := "▸", p.accent
			meta := Tf("%d sesi", len(a.projectSessions(pr.ID)))
			for _, i := range a.projectSessions(pr.ID) {
				if a.chats[i].pending != nil {
					mark, tone, meta = "!", p.warn, T("menunggu izin")
				}
			}
			a.activityRow(c, p, mark, tone, a.entityName(pr.Entity), pr.Name, meta, func() { a.navigate(r) })
		}
		if shown == 0 {
			empty(c, p, T("Belum ada project"),
				T("Buat project di Pekerjaan → Project."))
			link(c, p, T("Buka Project"), func() { a.navigate(route{view: viewProjects}) })
		}
		if k.OpenTasks > 0 {
			ui.Text(c, Tf("%d task terbuka · %d lewat tenggat", k.OpenTasks, k.OverdueTasks)).FontSize(12).TextColor(p.muted)
		}
	}).FillWidth()
}

// activitySessions are the sessions in scope that have something to show
// (a message or a running turn), most relevant first: running, waiting for
// permission, then most recently updated. Sessions without any recorded run
// (imported, or from before runs were recorded) are included: the card used
// to read only runs and looked empty while sessions existed.
func (a *app) activitySessions() []int {
	var out []int
	for i, ch := range a.chats {
		if !a.inScope(ch) || (!ch.busy && len(ch.msgs) == 0) {
			continue
		}
		out = append(out, i)
	}
	rank := func(ch *chat) int {
		switch {
		case ch.pending != nil:
			return 0
		case ch.busy:
			return 1
		}
		return 2
	}
	sort.SliceStable(out, func(i, j int) bool {
		x, y := a.chats[out[i]], a.chats[out[j]]
		if rx, ry := rank(x), rank(y); rx != ry {
			return rx < ry
		}
		return x.updated.After(y.updated)
	})
	return out
}

func (a *app) agentActivity(c *ui.Context, p *palette) {
	// One row per session with its latest run, not one row per run: a
	// session with five turns used to fill the card five times.
	last := map[string]store.Run{}
	for _, r := range a.ops.runs { // newest first
		if _, ok := last[r.SessionID]; !ok {
			last[r.SessionID] = r
		}
	}
	sessions := a.activitySessions()
	card(c, p, Tf("AKTIVITAS AGENT · %d SESI", len(sessions)), func() {
		for n, i := range sessions {
			if n >= 8 {
				break
			}
			ch := a.chats[i]
			mark, tone := "·", p.faint
			r, ok := last[ch.uid]
			at := ch.updated
			if ok && r.Started.After(at) {
				at = r.Started
			}
			meta := ago(a.now(), at)
			switch {
			case ch.pending != nil:
				mark, tone, meta = "!", p.warn, T("menunggu izin")
			case ch.busy:
				mark, tone, meta = "●", p.accent, T("bekerja")
			case ok:
				mark, tone = runMark(p, r.Status)
			}
			if !ch.busy && ch.pending == nil && ch.costUSD > 0 {
				meta += fmt.Sprintf(" · $%.2f", ch.costUSD)
			}
			c.Key("act:" + ch.uid)
			a.activityRow(c, p, mark, tone, a.runnerOf(ch).Name(), chatTitle(ch), meta, func() { a.openSession(i) })
		}
		if len(sessions) == 0 {
			empty(c, p, T("Belum ada sesi agent"), T("Sesi yang kamu mulai atau impor muncul di sini, dengan status giliran terakhirnya."))
		}
		ui.Row(c).Gap(4).Children(func() {
			if len(sessions) > 8 {
				linkButton(c, p, Tf("Semua %d sesi", len(sessions)), func() { a.navigate(route{view: viewSessions}) })
			}
			linkButton(c, p, T("Semua run"), func() { a.navigate(route{view: viewRuns}) })
		})
	}).FillWidth()
}

func runMark(p *palette, status string) (string, ui.Color) {
	switch status {
	case "done":
		return "✓", p.ok
	case "error":
		return "✗", p.danger
	case "interrupted":
		return "!", p.warn
	case "stopped":
		return "■", p.muted
	}
	return "●", p.accent
}

func runtimeName(a *app, id string) string {
	for _, r := range a.runners {
		if r.ID() == id {
			return r.Name()
		}
	}
	return id
}

func (a *app) activityRow(c *ui.Context, p *palette, mark string, tone ui.Color, who, title, meta string, open func()) {
	b := ui.ButtonBase(c).FillWidth().Padding(6, 8).Radius(8).Label(who + " · " + title)
	b.OnClick(open)
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, mark).Font(monoFont).FontSize(12).TextColor(tone).Width(12)
			ui.Text(c, strings.ToLower(who)).Font(monoFont).FontSize(11).TextColor(p.muted).SingleLine()
			ui.Text(c, title).FontSize(12.5).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			ui.Text(c, meta).Font(monoFont).FontSize(10.5).TextColor(p.faint).SingleLine().MaxWidth(200)
		})
	})
}

func (a *app) byDomain(c *ui.Context, p *palette) {
	card(c, p, T("PER DOMAIN"), func() {
		idle := 0
		for _, d := range a.ops.domains {
			if !d.Archived.IsZero() {
				continue
			}
			sessions, running := 0, 0
			for _, ch := range a.chats {
				if contains(ch.domains, d.ID) && a.inScope(ch) {
					sessions++
					if ch.busy {
						running++
					}
				}
			}
			// Domains without sessions are one line at the bottom, not ten
			// rows of dashes.
			if sessions == 0 {
				idle++
				continue
			}
			r := route{view: viewDomain, id: d.ID}
			c.Key("domain:" + d.ID)
			b := ui.ButtonBase(c).FillWidth().Padding(5, 8).Radius(8).Label(d.Name)
			b.OnClick(func() { a.navigate(r) })
			if b.Hovered() {
				b.Background(p.hover)
			}
			b.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Icon(c, domainIcon(d.Key)).FontSize(13).TextColor(p.muted)
					ui.Text(c, d.Name).FontSize(12.5).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
					meta := Tf("%d sesi", sessions)
					if running > 0 {
						meta += Tf(" · %d jalan", running)
					}
					ui.Text(c, meta).Font(monoFont).FontSize(10.5).TextColor(p.faint).SingleLine()
				})
			})
		}
		total := 0
		for _, d := range a.ops.domains {
			if d.Archived.IsZero() {
				total++
			}
		}
		switch {
		case total > 0 && idle == total:
			ui.Text(c, T("Belum ada sesi yang dihubungkan ke domain. Hubungkan lewat Inspector sebuah sesi.")).
				FontSize(11.5).TextColor(p.faint).Wrap()
		case idle > 0:
			ui.Text(c, Tf("%d domain lain belum punya sesi", idle)).FontSize(11.5).TextColor(p.faint).Padding(0, 8)
		}
		link(c, p, T("Semua domain"), func() { a.navigate(route{view: viewDomains}) })
	}).FillWidth()
}

func (a *app) recentEvents(c *ui.Context, p *palette) {
	card(c, p, T("KEJADIAN TERBARU"), func() {
		evs := a.scopedEvents()
		for i, e := range evs {
			if i >= 10 {
				break
			}
			c.Key("event:" + e.ID)
			ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, e.At.Format("15:04")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
				ui.Text(c, e.Summary).FontSize(12.5).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
			})
		}
		if len(evs) == 0 {
			empty(c, p, T("Belum ada kejadian"), T("Run, izin, dan perubahan entitas dicatat di jurnal operasional yang tidak bisa diubah."))
		}
	}).FillWidth()
}

// link is a text button in the accent color.
func link(c *ui.Context, p *palette, label string, action func()) {
	ui.Row(c).Children(func() { linkButton(c, p, label, action) })
}

func linkButton(c *ui.Context, p *palette, label string, action func()) {
	b := ui.ButtonBase(c).Height(26).Padding(0, 6).Radius(6).Label(label)
	b.OnClick(action)
	if b.Hovered() {
		b.Background(p.hover)
	}
	if b.FocusVisible() {
		b.Border(2, p.accent)
	}
	b.Children(func() { ui.Text(c, label).FontSize(12).TextColor(p.accent) })
}
