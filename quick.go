package main

import (
	"github.com/egoist/mygo/ui"
)

// Quick Launch is a page of cards to every place in the app, above the
// Command Center. It only navigates: an entity
// card sets the scope and opens the Command Center, a domain card opens the
// domain. Numbers on cards are counts of what exists, never metrics.

const quickCardWidth = 236

type quickCard struct {
	key, title, sub, meta string
	ic                    *ui.SVG
	tone                  ui.Color // meta color; zero = faint
	active                bool     // the current scope, for entity cards
	open                  func()
}

func (a *app) quickLaunch(c *ui.Context, p *palette) {
	w, _ := c.Size()
	cols := max(1, int(a.mainWidth(w)-56)/(quickCardWidth+12))
	page(c, p, T("Quick Launch"), T("Satu klik ke entitas, domain, dan halaman kerja."), nil, func() {
		inbox := len(a.ops.inbox)
		inboxMeta, inboxTone := T("kosong"), ui.Color{}
		if inbox > 0 {
			inboxMeta, inboxTone = Tf("%d menunggu", inbox), p.muted
			if a.waitingApprovals() > 0 {
				inboxTone = p.warn
			}
		}
		running := a.runningCount()
		runMeta := T("tidak ada yang jalan")
		if running > 0 {
			runMeta = Tf("%d jalan", running)
		}
		a.quickSection(c, p, T("MULAI"), cols, []quickCard{
			{key: "new", title: T("Sesi agent baru"), sub: "Claude Code, opencode, pi", ic: icPlus, open: a.newSession},
			{key: "cc", title: T("Command Center"), sub: T("Ringkasan operasional"), ic: icGauge, open: func() { a.navigate(route{view: viewCommand}) }},
			{key: "inbox", title: T("Inbox"), sub: T("Izin dan kejadian"), meta: inboxMeta, tone: inboxTone, ic: icInbox, open: func() { a.navigate(route{view: viewInbox}) }},
			{key: "sessions", title: T("Sesi"), sub: T("Semua sesi agent"), meta: runMeta, ic: icChat, open: func() { a.navigate(route{view: viewSessions}) }},
		})

		if projects := a.quickProjects(); len(projects) > 0 {
			a.quickSection(c, p, T("PROJECT · ruang kerja"), cols, projects)
		}
		if chats := a.quickChats(); len(chats) > 0 {
			a.quickSection(c, p, T("CHAT UTAMA · konteks entitas sudah termuat"), cols, chats)
		}

		var entities []quickCard
		for _, e := range a.ops.entities {
			if !e.Archived.IsZero() {
				continue
			}
			id, name := e.ID, e.Name
			sessions := 0
			for _, ch := range a.chats {
				if contains(ch.entities, id) {
					sessions++
				}
			}
			entities = append(entities, quickCard{key: "e:" + id, title: name, ic: icBuilding,
				sub: Tf("%d domain", len(e.Domains)), meta: Tf("%d sesi", sessions),
				active: a.prefs.Scope == id,
				open:   func() { a.setScope(id); a.navigate(route{view: viewCommand}) }})
		}
		if len(entities) == 0 {
			card(c, p, T("ENTITAS"), func() {
				empty(c, p, T("Belum ada entitas"), T("Tambahkan di Sistem → Entitas; kartunya muncul di sini."))
			}).FillWidth()
		} else {
			if a.prefs.Scope != "" {
				entities = append(entities, quickCard{key: "e:all", title: T("Semua entitas"), sub: T("Lepas cakupan"), ic: icGrid,
					open: func() { a.setScope(""); a.navigate(route{view: viewCommand}) }})
			}
			a.quickSection(c, p, T("ENTITAS · buka Command Center dengan cakupan ini"), cols, entities)
		}

		var domains []quickCard
		for _, d := range a.ops.domains {
			if !d.Archived.IsZero() {
				continue
			}
			r := route{view: viewDomain, id: d.ID}
			meta := "—"
			if n := a.domainSessionCount(d.ID); n > 0 {
				meta = Tf("%d sesi", n)
			}
			domains = append(domains, quickCard{key: "d:" + d.ID, title: d.Name, sub: d.Description, meta: meta,
				ic: domainIcon(d.Key), open: func() { a.navigate(r) }})
		}
		if len(domains) > 0 {
			a.quickSection(c, p, T("DOMAIN OPERASIONAL"), cols, domains)
		}

		a.quickSection(c, p, T("AI WORKFORCE & SISTEM"), cols, []quickCard{
			{key: "agents", title: T("Agent"), sub: T("Runtime, akun, limit"), ic: icBot, open: func() { a.navigate(route{view: viewAgents}) }},
			{key: "runs", title: T("Run"), sub: T("Setiap giliran agent"), ic: icActivity, open: func() { a.navigate(route{view: viewRuns}) }},
			{key: "entities", title: T("Entitas"), sub: T("Kelola identitas bisnis"), ic: icBuilding, open: func() { a.navigate(route{view: viewEntities}) }},
			{key: "domains", title: T("Domain operasional"), sub: T("Tambah, ganti nama, urutkan"), ic: icGrid, open: func() { a.navigate(route{view: viewDomains}) }},
			{key: "settings", title: T("Pengaturan"), sub: T("Tema, notifikasi, data"), ic: icSettings, open: func() { a.navigate(route{view: viewSettings}) }},
		})
	})
}

func (a *app) quickSection(c *ui.Context, p *palette, heading string, cols int, cards []quickCard) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Text(c, heading).Font(monoFont).FontSize(10.5).FontWeight(600).TextColor(p.faint)
		ui.Grid(c).Columns(cols).Gap(12).FillWidth().Children(func() {
			for _, qc := range cards {
				c.Key("quick:" + qc.key)
				a.quickTile(c, p, qc)
			}
		})
	})
}

func (a *app) quickTile(c *ui.Context, p *palette, qc quickCard) {
	b := ui.ButtonBase(c).FillWidth().Height(92).Padding(12, 14).Radius(12).Background(p.raised).Border(1, p.line).Label(qc.title)
	b.OnClick(qc.open)
	switch {
	case qc.active:
		b.Background(p.soft).Border(1, p.accent)
	case b.Hovered():
		b.Background(p.hover)
	}
	if b.FocusVisible() {
		b.Border(2, p.accent)
	}
	b.Children(func() {
		ui.Column(c).Fill().Gap(4).Children(func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, qc.ic).FontSize(16).TextColor(p.accent)
				ui.Text(c, qc.title).FontSize(13.5).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
				if qc.active {
					pill(c, p, T("cakupan"), p.accent)
				}
			})
			if qc.sub != "" {
				ui.Text(c, qc.sub).FontSize(11.5).TextColor(p.muted).SingleLine().MinWidth(0)
			}
			ui.Spacer(c)
			if qc.meta != "" {
				tone := qc.tone
				if tone == (ui.Color{}) {
					tone = p.faint
				}
				ui.Text(c, qc.meta).Font(monoFont).FontSize(10.5).TextColor(tone)
			}
		})
	})
}
