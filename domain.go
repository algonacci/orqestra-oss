package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

func timeZero() time.Time { return time.Time{} }

// domainView is one operational domain's dashboard: what exists for it
// today (sessions linked to it, participating entities) and honest empty
// states for the modules that arrive later.
func (a *app) domainView(c *ui.Context, p *palette) {
	var name, desc, key string
	for _, d := range a.ops.domains {
		if d.ID == a.route.id {
			name, desc, key = d.Name, d.Description, d.Key
		}
	}
	if name == "" {
		page(c, p, T("Domain tidak ditemukan"), T("Domain ini sudah dihapus atau berasal dari device lain."), nil, func() {})
		return
	}
	_ = key
	id := a.route.id
	page(c, p, name, desc, func() {
		ghostButton(c, p, T("Atur domain"), func() { a.navigate(route{view: viewDomains}) })
		primaryButton(c, p, T("Sesi baru di domain ini"), func() { a.sessionInDomain(id, name) })
	}, func() {
		card(c, p, T("SESI AGENT"), func() {
			shown := 0
			for i, ch := range a.chats {
				if !contains(ch.domains, a.route.id) || !a.inScope(ch) {
					continue
				}
				c.Key("s:" + ch.uid)
				mark, tone := "○", p.faint
				if ch.busy {
					mark, tone = "●", p.accent
				}
				a.activityRow(c, p, mark, tone, a.runnerOf(ch).Name(), chatTitle(ch), ago(a.now(), ch.updated), func() { a.openSession(i) })
				shown++
			}
			if shown == 0 {
				empty(c, p, T("Belum ada sesi di domain ini"), T("Mulai dengan \"Sesi baru di domain ini\", atau centang domain ini di Inspector sebuah sesi."))
			}
		}).FillWidth()
		card(c, p, T("ENTITAS YANG IKUT"), func() {
			shown := 0
			for _, e := range a.ops.entities {
				if contains(e.Domains, a.route.id) && e.Archived.IsZero() {
					c.Key("e:" + e.ID)
					id := e.ID
					b := ui.ButtonBase(c).FillWidth().Padding(5, 8).Radius(8).Label(e.Name)
					b.OnClick(func() { a.forms.selEntity = id; a.navigate(route{view: viewEntities}) })
					if b.Hovered() {
						b.Background(p.hover)
					}
					b.Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icBuilding).FontSize(13).TextColor(p.muted)
							ui.Text(c, e.Name).FontSize(12.5).TextColor(p.text)
						})
					})
					shown++
				}
			}
			if shown == 0 {
				empty(c, p, T("Belum ada entitas di domain ini"), T("Partisipasi entitas di domain diatur dari Inspector entitas."))
			}
		}).FillWidth()
		card(c, p, "PROJECT, TASK, WORKFLOW, KNOWLEDGE", func() {
			k := a.ops.counts
			empty(c, p, Tf("%d project aktif · %d task terbuka di seluruh workspace", k.ActiveProjects, k.OpenTasks),
				T("Belum ada metrik bisnis domain (pipeline, kas, rekrutmen) sampai ada integrasi yang mengisinya."))
		}).FillWidth()
	})
}

// plannedView is a module that is not built yet: say what it will hold and
// when, and show the real data that exists for it today (usually none).
func (a *app) plannedView(c *ui.Context, p *palette) {
	type plan struct{ title, what, when string }
	plans := map[viewID]plan{
		viewMyWork:    {T("Pekerjaan saya"), T("Task dan approval yang ditugaskan kepadamu, lintas domain dan entitas."), T("Belum dibangun.")},
		viewProjects:  {T("Project"), T("Project dengan entitas dan domain utama, entitas/domain yang ikut, milestone, deliverable, dan penugasan ke manusia atau agent."), T("Belum dibangun.")},
		viewTasks:     {T("Task"), T("Task dalam board dan list, dependensi, penugasan ke manusia atau agent, dan sesi agent yang mengerjakannya."), T("Belum dibangun; tabel task dan penugasan sudah ada di database.")},
		viewCalendar:  {T("Kalender"), T("Tenggat task dan milestone project dalam tampilan kalender."), T("Belum dibangun.")},
		viewWorkflows: {T("Workflow"), T("Trigger, cabang kondisi, node agent, node approval manusia, integrasi, jadwal, dan histori eksekusi."), T("Belum dibangun.")},
		viewKnowledge: {T("Knowledge"), T("Dokumen perusahaan, per entitas, dan per domain; sumber knowledge dan pencarian."), T("Belum dibangun.")},
	}
	pl, ok := plans[a.route.view]
	if !ok {
		pl = plan{T("Belum tersedia"), "", ""}
	}
	page(c, p, pl.title, pl.what, nil, func() {
		card(c, p, "STATUS", func() {
			empty(c, p, T("Belum dibangun"), pl.when)
			if a.route.view == viewProjects || a.route.view == viewTasks || a.route.view == viewMyWork {
				k := a.ops.counts
				ui.Text(c, Tf("Di database sekarang: %d project aktif, %d task terbuka.", k.ActiveProjects, k.OpenTasks)).
					Font(monoFont).FontSize(11.5).TextColor(p.muted)
			}
		}).FillWidth()
		card(c, p, T("YANG SUDAH JALAN"), func() {
			ui.Text(c, T("Pekerjaan agent hari ini berjalan sebagai sesi di Agent → Sesi; setiap giliran tercatat di Run, dan izin masuk Inbox.")).
				FontSize(12.5).TextColor(p.muted).Wrap()
			ui.Row(c).Gap(4).Children(func() {
				link(c, p, T("Buka Sesi"), func() { a.navigate(route{view: viewSessions}) })
				link(c, p, T("Buka Inbox"), func() { a.navigate(route{view: viewInbox}) })
			})
		}).FillWidth()
	})
}

// sessionInDomain opens Agent → Sesi on an empty session linked to the
// domain, and to the entity in scope so it stays in view.
func (a *app) sessionInDomain(domainID, name string) {
	if a.closed || a.quitting || a.modal() {
		return
	}
	a.freshSession()
	ch := a.cur()
	if a.route.view != viewSessions || !ch.empty() {
		return
	}
	if !contains(ch.domains, domainID) {
		a.toggleSessionLink(ch, &ch.domains, domainID, "domain "+name)
	}
	if e := a.prefs.Scope; e != "" && !contains(ch.entities, e) {
		ename, _ := a.scopeEntity()
		a.toggleSessionLink(ch, &ch.entities, e, T("entitas ")+ename)
	}
	ch.focus = true
}
