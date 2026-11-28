package main

import (
	"fmt"
	"strings"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// The Inspector is the default content of the context panel: the
// properties of what the main area has selected.

func (a *app) inspector(c *ui.Context, p *palette) {
	switch a.route.view {
	case viewSessions:
		a.sessionInspector(c, p, a.cur())
	case viewEntities:
		if _, i := a.entityByID(a.forms.selEntity); i >= 0 {
			a.entityInspector(c, p, a.ops.entities[i])
			return
		}
		a.workspaceInspector(c, p)
	case viewProject:
		if pr, i := a.projectByID(a.route.id); i >= 0 {
			a.projectInspector(c, p, pr)
			return
		}
		a.workspaceInspector(c, p)
	case viewDomain:
		for _, d := range a.ops.domains {
			if d.ID == a.route.id {
				a.domainInspector(c, p, d)
				return
			}
		}
		a.workspaceInspector(c, p)
	default:
		a.workspaceInspector(c, p)
	}
}

func inspectorTitle(c *ui.Context, p *palette, kind, title string) {
	ui.Column(c).FillWidth().Gap(2).Children(func() {
		ui.Text(c, kind).Font(monoFont).FontSize(10).TextColor(p.faint)
		ui.Text(c, title).FontSize(15).FontWeight(650).TextColor(p.text).Wrap()
	})
}

func (a *app) workspaceInspector(c *ui.Context, p *palette) {
	inspectorTitle(c, p, "WORKSPACE", T("Operasional"))
	scope := T("Semua entitas")
	if name, ok := a.scopeEntity(); ok {
		scope = name
	}
	property(c, p, T("CAKUPAN"), scope)
	active := 0
	for _, e := range a.ops.entities {
		if e.Archived.IsZero() {
			active++
		}
	}
	domains := 0
	for _, d := range a.ops.domains {
		if d.Archived.IsZero() {
			domains++
		}
	}
	property(c, p, T("ENTITAS"), Tf("%d aktif", active))
	property(c, p, "DOMAIN", Tf("%d aktif", domains))
	property(c, p, T("SESI AGENT"), Tf("%d sesi · %d jalan", len(a.chats), a.runningCount()))
	ui.Text(c, T("Pilih sesi, entitas, atau domain untuk melihat detailnya di sini.")).FontSize(12).TextColor(p.faint).Wrap()
}

func (a *app) sessionInspector(c *ui.Context, p *palette, ch *chat) {
	inspectorTitle(c, p, T("SESI AGENT"), chatTitle(ch))
	status := ch.status
	if status == "" {
		status = "Siap"
	}
	property(c, p, "STATUS", statusLabel(status))
	property(c, p, "RUNTIME", a.runnerOf(ch).Name())
	property(c, p, "MODEL", a.modelLabel(ch))
	if acc := a.accountLabel(ch); acc != "" {
		property(c, p, T("AKUN"), acc)
	}
	property(c, p, T("FOLDER KERJA"), tildePath(expandHome(ch.dir)))
	session := T("belum ada (sesi baru)")
	if ch.sessionID != "" {
		session = ch.sessionID
	}
	property(c, p, T("SESI RUNTIME"), session)
	if line := a.usageLine(ch); line != "" {
		property(c, p, T("PEMAKAIAN"), line)
	}
	if ch.turns > 0 {
		property(c, p, T("GILIRAN"), fmt.Sprint(ch.turns))
	}
	ui.Divider(c)
	ui.Text(c, T("KONTEKS BISNIS")).Font(monoFont).FontSize(10).TextColor(p.faint)
	ui.Text(c, T("Entitas dan domain tempat sesi ini bekerja. Menentukan cakupan dan halaman domain yang menampilkannya.")).
		FontSize(11.5).TextColor(p.muted).Wrap()
	ui.Text(c, T("Entitas")).FontSize(12).FontWeight(600).TextColor(p.text)
	shown := 0
	for _, e := range a.ops.entities {
		if e.Archived.IsZero() || contains(ch.entities, e.ID) {
			shown++
		}
	}
	if shown > 0 {
		ui.Column(c).FillWidth().Children(func() {
			for _, e := range a.ops.entities {
				if !e.Archived.IsZero() && !contains(ch.entities, e.ID) {
					continue
				}
				c.Key("se:" + e.ID)
				id := e.ID
				toggleRow(c, p, e.Name, contains(ch.entities, id), func() { a.toggleSessionLink(ch, &ch.entities, id, T("entitas ")+e.Name) })
			}
		})
	} else {
		ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("Belum ada entitas.")).FontSize(12).TextColor(p.faint)
			linkButton(c, p, T("Tambah"), func() { a.navigate(route{view: viewEntities}) })
		})
	}
	ui.Text(c, "Domain").FontSize(12).FontWeight(600).TextColor(p.text)
	ui.Column(c).FillWidth().Children(func() {
		for _, d := range a.ops.domains {
			if !d.Archived.IsZero() && !contains(ch.domains, d.ID) {
				continue
			}
			c.Key("sd:" + d.ID)
			id := d.ID
			toggleRow(c, p, d.Name, contains(ch.domains, id), func() { a.toggleSessionLink(ch, &ch.domains, id, "domain "+d.Name) })
		}
	})
	ui.Divider(c)
	if !ch.busy && !ch.empty() {
		link(c, p, T("Hapus sesi…"), func() { a.askDelete(ch.id) })
	}
}

// toggleSessionLink adds or removes id from one of ch's context lists.
func (a *app) toggleSessionLink(ch *chat, list *[]string, id, what string) {
	verb := T("dihubungkan ke")
	if contains(*list, id) {
		var kept []string
		for _, v := range *list {
			if v != id {
				kept = append(kept, v)
			}
		}
		*list = kept
		verb = T("dilepas dari")
	} else {
		*list = append(*list, id)
	}
	a.logChatEvent(ch, "session.context", "session", ch.uid, T("Sesi ")+chatTitle(ch)+" "+verb+" "+what, a.ops.owner)
	a.persist()
}

func toggleRow(c *ui.Context, p *palette, label string, on bool, toggle func()) {
	b := ui.ButtonBase(c).FillWidth().Height(28).Padding(0, 6).Radius(6).Label(label)
	b.OnClick(toggle)
	if b.Hovered() {
		b.Background(p.hover)
	}
	if b.FocusVisible() {
		b.Border(2, p.accent)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			box := ui.Column(c).Size(14, 14).Radius(4).Border(1, p.line).Center()
			if on {
				box.Background(p.accent).Children(func() { ui.Icon(c, icCheck).FontSize(10).TextColor(p.onAccent) })
			}
			ui.Text(c, label).FontSize(12.5).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
		})
	})
}

func (a *app) entityInspector(c *ui.Context, p *palette, e store.Entity) {
	inspectorTitle(c, p, T("ENTITAS"), e.Name)
	property(c, p, "SLUG", e.Slug)
	property(c, p, "WORKSPACE", T("Operasional (bersama)"))
	sessions := 0
	for _, ch := range a.chats {
		if contains(ch.entities, e.ID) {
			sessions++
		}
	}
	property(c, p, T("SESI"), Tf("%d sesi terhubung", sessions))
	ui.Divider(c)
	ui.Text(c, T("Ikut di domain")).FontSize(12).FontWeight(600).TextColor(p.text)
	ui.Column(c).FillWidth().Children(func() {
		for _, d := range a.ops.domains {
			if !d.Archived.IsZero() && !contains(e.Domains, d.ID) {
				continue
			}
			c.Key("ed:" + d.ID)
			id := d.ID
			toggleRow(c, p, d.Name, contains(e.Domains, id), func() { a.toggleEntityDomain(e.ID, id) })
		}
	})
	ui.Divider(c)
	a.workspaceRows(c, p, e)
	ui.Divider(c)
	ui.Row(c).Gap(4).Children(func() {
		if a.prefs.Scope != e.ID && e.Archived.IsZero() {
			link(c, p, T("Jadikan cakupan"), func() { a.setScope(e.ID) })
		}
		if e.Archived.IsZero() {
			link(c, p, T("Arsipkan"), func() { a.archiveEntity(e.ID, true) })
		} else {
			link(c, p, T("Pulihkan"), func() { a.archiveEntity(e.ID, false) })
		}
	})
	var history []string
	for _, ev := range a.ops.events {
		if ev.EntityID == e.ID && len(history) < 6 {
			history = append(history, ev.At.Format("02 Jan 15:04")+" · "+ev.Summary)
		}
	}
	if len(history) > 0 {
		property(c, p, T("RIWAYAT"), strings.Join(history, "\n"))
	}
}

func (a *app) domainInspector(c *ui.Context, p *palette, d store.Domain) {
	inspectorTitle(c, p, T("DOMAIN OPERASIONAL"), d.Name)
	property(c, p, T("KUNCI"), d.Key)
	if d.Description != "" {
		property(c, p, T("DESKRIPSI"), d.Description)
	}
	origin := T("dibuat owner")
	if d.Seeded {
		origin = T("domain awal (bisa diubah)")
	}
	property(c, p, T("ASAL"), origin)
	property(c, p, T("SESI"), Tf("%d sesi terhubung", a.domainSessionCount(d.ID)))
}
