package main

import (
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// The Inbox is every item waiting for the owner, across sessions (and
// later workflows and tasks): permission prompts answered in place, failed
// runs, runs that finished while the owner looked elsewhere.

func (a *app) inboxView(c *ui.Context, p *palette) {
	items := a.scopedInbox()
	sub := T("Keputusan dan kejadian yang menunggumu, dari semua agent.")
	page(c, p, T("Inbox"), sub, func() {
		if len(items) > 0 {
			ghostButton(c, p, T("Tandai semua selesai"), func() {
				a.resolveInbox(func(i store.InboxItem) bool { return i.Kind != "approval" && a.sessionInScope(i.SessionID) })
			})
		}
	}, func() {
		var live []*chat
		for _, ch := range a.pendingApprovals() {
			if a.inScope(ch) {
				live = append(live, ch)
			}
		}
		if len(live) > 0 {
			card(c, p, Tf("MENUNGGU IZIN · %d", len(live)), func() {
				for _, ch := range live {
					c.Key("approve:" + ch.uid)
					a.approvalRow(c, p, ch)
				}
			}).FillWidth()
		}
		var rest []store.InboxItem
		for _, it := range items {
			if it.Kind != "approval" {
				rest = append(rest, it)
			}
		}
		card(c, p, Tf("KEJADIAN · %d", len(rest)), func() {
			for _, it := range rest {
				c.Key("inbox:" + it.ID)
				a.inboxRow(c, p, it, false)
			}
			if len(rest) == 0 {
				empty(c, p, T("Inbox bersih"), T("Run yang gagal atau selesai saat kamu melihat hal lain muncul di sini sampai sesinya dibuka."))
			}
		}).FillWidth()
	})
}

func (a *app) inboxRow(c *ui.Context, p *palette, it store.InboxItem, compact bool) {
	mark, tone := "✓", p.ok
	if it.Kind == "run_failed" {
		mark, tone = "✗", p.danger
	} else if it.Kind == "approval" {
		mark, tone = "!", p.warn
	} else if it.Kind == "capture" || it.Kind == "capture_review" {
		mark, tone = "✎", p.accent
	}
	ui.Row(c).FillWidth().Padding(8, 10).Gap(10).AlignItems(ui.Start).Radius(10).Background(p.base).Border(1, p.line).Children(func() {
		ui.Text(c, mark).Font(monoFont).FontSize(13).TextColor(tone).Width(12)
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Children(func() {
				ui.Text(c, it.Title).FontSize(12.5).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, ago(a.now(), it.Created)).Font(monoFont).FontSize(10.5).TextColor(p.faint)
			})
			if it.Body != "" {
				t := ui.Text(c, it.Body).FontSize(12).TextColor(p.muted).Wrap()
				if compact {
					t.SingleLine()
				}
			}
			if !compact {
				ui.Row(c).Gap(4).Children(func() {
					_, i := a.chatByUID(it.SessionID)
					if i >= 0 {
						link(c, p, T("Buka sesi"), func() { a.openSession(i) })
					}
					id := it.ID
					link(c, p, T("Tandai selesai"), func() { a.resolveInbox(func(x store.InboxItem) bool { return x.ID == id }) })
				})
			}
		})
		if compact {
			if _, i := a.chatByUID(it.SessionID); i >= 0 {
				link(c, p, T("Buka"), func() { a.openSession(i) })
			}
		}
	})
}
