package main

import (
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
)

// sessionsView is Agent → Sesi: the open
// session (transcript and composer). This was the whole app before the
// shell; it is now one view of it.
func (a *app) sessionsView(c *ui.Context, p *palette) {
	// The session list is in the Agent room's sidebar (shell.go), so the
	// conversation has the whole main area.
	ui.Row(c).Grow(1).MinHeight(0).FillWidth().Children(func() {
		ui.Column(c).Grow(1).MinWidth(0).FillHeight().Children(func() {
			a.sessionHeader(c, p)
			a.timeline(c, p, false)
			a.composer(c, p, false)
		})
	})
}

// sessionHeader holds the open session's folder and agent session ID.
func (a *app) sessionHeader(c *ui.Context, p *palette) {
	ch := a.cur()
	ui.Row(c).FillWidth().Height(44).Padding(0, 14).Gap(10).AlignItems(ui.Center).BorderWidth(0, 0, 1, 0).BorderColor(p.line).Children(func() {
		a.folderPicker(c, p)
		ui.Spacer(c)
		linkButton(c, p, T("Agent"), func() { a.navigate(route{view: viewAgents}) })
		linkButton(c, p, T("Run"), func() { a.navigate(route{view: viewRuns}) })
		session := T("sesi baru")
		if ch.sessionID != "" {
			session = short(ch.sessionID)
		}
		ui.Text(c, session).Font(monoFont).FontSize(11).TextColor(p.faint)
	})
}

func short(id string) string {
	if r := []rune(id); len(r) > 12 {
		return string(r[:12]) + "…"
	}
	return id
}

func (a *app) chatRow(c *ui.Context, p *palette, i int, ch *chat) {
	title := ch.title
	if title == "" {
		title = T("Sesi baru")
	}
	if a.renaming == ch.id {
		in := ui.TextInputBase(c, &a.renameText).Label(T("Nama sesi")).Placeholder(title).FillWidth().Height(32).
			Padding(0, 10).Radius(8).Background(p.base).Border(1, p.accent).FontSize(13).TextColor(p.text)
		if a.renameFocus {
			a.renameFocus = false
			in.Focus().SetTextSelection(0, len([]rune(a.renameText)))
		}
		in.OnTextKey(func(k ui.TextKey) bool {
			switch {
			case k.Key == ui.KeyEnter && k.Mods == 0:
				a.renameText = k.Text()
				a.renameChat()
				return true
			case k.Key == ui.KeyEscape:
				a.renaming, a.renameText = 0, ""
				return true
			}
			return false
		})
		return
	}
	b := ui.ButtonBase(c).FillWidth().Padding(8, 10).Radius(8).Label(title)
	b.OnClick(func() { a.openSession(i) })
	b.ContextMenu(func(m *ui.Menu) {
		if m.Item(T("Ganti nama…")).Disabled(ch.empty()).Chosen() {
			a.startRename(ch.id)
		}
		if m.Item(T("Hapus sesi…")).Disabled(ch.busy || ch.empty()).Chosen() {
			a.askDelete(ch.id)
		}
	})
	switch {
	case i == a.active:
		b.Background(p.soft)
	case b.Hovered():
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Column(c).FillWidth().Gap(3).Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Text(c, title).FontSize(13).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
				if ch.pending != nil {
					ui.Column(c).Size(7, 7).Radius(4).Background(p.warn).Tooltip(T("Menunggu izin"))
				} else if ch.busy {
					ui.Column(c).Size(7, 7).Radius(4).Background(p.accent)
				}
			})
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, strings.ToLower(a.runnerOf(ch).Name())).Font(monoFont).FontSize(10.5).TextColor(p.muted)
				ui.Text(c, ago(a.now(), ch.updated)).Font(monoFont).FontSize(10.5).TextColor(p.faint)
				if l, ok := a.heldBy(ch); ok {
					ui.Text(c, Tf("di %s", l.Device)).Font(monoFont).FontSize(10.5).TextColor(p.warn).SingleLine().MinWidth(0)
				}
			})
		})
	})
}

// timeline shows the open session's messages; compact is the narrow form
// used in the context panel.
func (a *app) timeline(c *ui.Context, p *palette, compact bool) {
	ch := a.cur()
	if ch.empty() {
		ui.Column(c).Grow(1).MinHeight(0).FillWidth().Center().Gap(10).Padding(24).Children(func() {
			ui.Text(c, T("Mau kerjain apa?")).FontSize(24).FontWeight(600).TextColor(p.text)
			ui.Text(c, a.runnerOf(ch).Name()+" · "+tildePath(expandHome(ch.dir))).Font(monoFont).FontSize(12).TextColor(p.muted)
			ui.Text(c, T("Agent jalan di folder itu dalam mode non-interaktif. Enter kirim, Shift+Enter baris baru.")).
				FontSize(13).TextColor(p.faint).Wrap().TextAlign(ui.Center).MaxWidth(460)
		})
		return
	}
	ch.list.FollowEnd = true
	ch.list.FollowAnimation = &ui.Smooth
	ch.list.Key = func(i int) any { return ch.msgs[i].id }
	ui.List(c, &ch.list, len(ch.msgs), func(i int) {
		ui.Row(c).FillWidth().Justify(ui.Center).Children(func() {
			ui.Column(c).Grow(1).MaxWidth(780).Children(func() { a.bubble(c, p, ch, ch.msgs[i]) })
		})
	}).Grow(1).MinHeight(0).FillWidth().Padding(pad(compact, 20, 12), pad(compact, 24, 12), 12, pad(compact, 24, 12)).Gap(12).Justify(ui.End)
}

func (a *app) bubble(c *ui.Context, p *palette, ch *chat, m *message) {
	switch m.role {
	case roleUser:
		ui.Column(c).FillWidth().Gap(4).AlignItems(ui.End).Children(func() {
			ui.Text(c, m.text).Wrap().Selectable().FontSize(14).LineHeight(1.45).Padding(10, 14).Radius(14).
				Background(p.raised).Border(1, p.line).TextColor(p.text).MaxWidth(600)
			if len(m.images) > 0 {
				attachmentLines(c, p, c.Services(), m.images)
			}
			if m.queued {
				ui.Text(c, T("antre · terkirim setelah giliran ini")).Font(monoFont).FontSize(10.5).TextColor(p.warn)
			}
		})
	case roleAssistant:
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Text(c, strings.ToUpper(a.runnerOf(ch).Name())).Font(monoFont).FontSize(10.5).TextColor(p.accent)
			// Stream while this message is the one deltas append to; View once
			// it is complete, in the same place, so its parse carries on.
			if ch.busy && ch.streaming == m {
				markdown.Stream(c, m.text, a.chatMarkdown()).FillWidth()
			} else {
				markdown.View(c, m.text, a.chatMarkdown()).FillWidth()
			}
		})
	case roleTool:
		ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(6, 10).Radius(8).Background(p.side).Border(1, p.line).Children(func() {
			ui.Icon(c, icTool).FontSize(12).TextColor(p.muted)
			ui.Text(c, m.tool).Font(monoFont).FontSize(11.5).FontWeight(600).TextColor(p.text)
			ui.Text(c, m.text).Font(monoFont).FontSize(11.5).TextColor(p.muted).SingleLine().Grow(1).MinWidth(0)
		})
	case roleNotice:
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, icAlert).FontSize(12).TextColor(p.warn)
			ui.Text(c, m.text).FontSize(12.5).TextColor(p.warn).Wrap()
		})
	case roleError:
		ui.Column(c).FillWidth().Gap(6).Children(func() {
			ui.Row(c).FillWidth().Gap(8).Padding(8, 12).Radius(8).Border(1, p.danger).Children(func() {
				ui.Icon(c, icAlert).FontSize(13).TextColor(p.danger)
				ui.Text(c, m.text).FontSize(12.5).TextColor(p.danger).Wrap().Selectable().Grow(1).MinWidth(0)
			})
			if a.limitError(ch, m) {
				a.handoffRow(c, p, ch)
			}
		})
	}
}

// composer is the prompt box. The compact form (context panel) leaves out
// the permission picker and usage, which stay in the full Sessions view.
func (a *app) composer(c *ui.Context, p *palette, compact bool) {
	ch := a.cur()
	ui.Row(c).FillWidth().Justify(ui.Center).BorderWidth(1, 0, 0, 0).BorderColor(p.line).Padding(pad(compact, 10, 6), pad(compact, 24, 10), pad(compact, 16, 10), pad(compact, 24, 10)).Children(func() {
		services := c.Services()
		frame := ui.Column(c).Grow(1).MaxWidth(780).Padding(10, 12, 8, 12).Gap(6).Radius(14).Background(p.raised).
			Border(1, p.line)
		// Files dropped anywhere on the composer are attached.
		if files := frame.DroppedFiles(); len(files) > 0 {
			a.attachFiles(ch, files)
		}
		frame.Children(func() {
			a.approvalCard(c, p, ch)
			a.askCard(c, p, ch)
			a.attachmentRow(c, p, ch)
			a.queueBar(c, p, ch)
			a.suggestList(c, p, ch)
			if !compact {
				a.permissionPicker(c, p, ch)
			}
			c.Key("composer")
			box := ui.TextAreaBase(c, &ch.input).Label(T("Pesan")).Placeholder(Tf("Tanya atau suruh %s… (%s, seret, atau klip untuk melampirkan file)", a.runnerOf(ch).Name(), shortcutHint("V"))).
				FontSize(14).TextColor(p.text).Lines(1, 10).Padding(4, 2).Bind(&a.primary).
				Disabled(a.quitting).OnChange(func() { a.refreshSuggestions(ch); a.persistSoon() })
			box.OnPaste(func(string) bool { return a.pasteAttachment(ch, services) }) // text pastes as usual
			box.OnTextKey(func(k ui.TextKey) bool {
				if a.suggestKey(ch, k) {
					return true
				}
				if k.Key != ui.KeyEnter || k.Mods != 0 {
					return false // Shift+Enter breaks the line
				}
				ch.input = k.Text()
				a.send()
				k.SetText(ch.input)
				return true
			})
			if ch.focus {
				n := len([]rune(ch.input))
				box.Focus().SetTextSelection(n, n)
				ch.focus = false
			}
			ui.Row(c).FillWidth().Gap(pad(compact, 10, 6)).AlignItems(ui.Center).Children(func() {
				dot := p.ok
				if ch.busy {
					dot = p.accent
				} else if ch.status == "Gagal" {
					dot = p.danger
				}
				status := statusLabel(ch.status)
				if a.quitting {
					status = T("Menyimpan chat…")
				}
				if status == "" {
					status = T("Siap")
				}
				tone := p.muted
				if l, ok := a.heldBy(ch); ok && !ch.busy {
					status, tone, dot = Tf("Sedang jalan di %s (sampai %s)", l.Device, time.UnixMilli(l.ExpiresMs).Format("15:04")), p.warn, p.warn
				}
				a.modelPill(c, p, ch)
				// The panel is narrow: there the status lives in the Inspector
				// and the session list, not beside the pill.
				if !compact {
					ui.Column(c).Size(7, 7).Radius(4).Background(dot)
					ui.Text(c, status).FontSize(11.5).TextColor(tone).SingleLine().MinWidth(0)
				}
				if line := a.usageLine(ch); line != "" && !compact {
					ui.Text(c, line).Font(monoFont).FontSize(11).TextColor(p.faint).SingleLine().MinWidth(0)
				}
				ui.Spacer(c)
				if a.pickFiles != nil {
					iconButton(c, p, icClip, T("Lampirkan file"), func() { a.pickAttachments(ch) }).Tooltip(T("Lampirkan gambar atau dokumen"))
				}
				if ch.busy {
					tip := T("Kirim · masuk ke giliran yang sedang jalan")
					if ch.followups == nil {
						tip = T("Kirim · antre, terkirim setelah giliran ini")
					}
					roundButton(c, p, icSend, T("Kirim"), a.send, a.canSend()).Tooltip(tip)
					roundButton(c, p, icStop, T("Hentikan"), a.stop, true).Tooltip(T("Hentikan") + " · " + shortcutHint("."))
				} else {
					roundButton(c, p, icSend, T("Kirim"), a.send, a.canSend()).Tooltip(T("Kirim") + " · Enter")
				}
			})
		})
	})
}

func primaryButton(c *ui.Context, p *palette, label string, action func()) ui.Element {
	b := ui.ButtonBase(c).Height(32).Padding(0, 14).Radius(8).Background(p.accent).Label(label)
	b.OnClick(action)
	if b.FocusVisible() {
		b.Border(2, p.text)
	}
	b.Children(func() { ui.Text(c, label).FontSize(13).FontWeight(600).TextColor(p.onAccent) })
	return b
}

func ghostButton(c *ui.Context, p *palette, label string, action func()) ui.Element {
	b := ui.ButtonBase(c).Height(32).Padding(0, 14).Radius(8).Border(1, p.line).Label(label)
	b.OnClick(action)
	if b.Hovered() {
		b.Background(p.hover)
	}
	if b.FocusVisible() {
		b.Border(2, p.accent)
	}
	b.Children(func() { ui.Text(c, label).FontSize(13).TextColor(p.text) })
	return b
}

func iconButton(c *ui.Context, p *palette, ic *ui.SVG, label string, action func()) ui.Element {
	b := ui.ButtonBase(c).Size(iconButtonSize, iconButtonSize).Radius(radius).Center().Label(label)
	b.OnClick(action)
	if b.Hovered() {
		b.Background(p.hover)
	}
	if b.FocusVisible() {
		b.Border(2, p.accent)
	}
	b.Children(func() { ui.Icon(c, ic).FontSize(15).TextColor(p.muted) })
	return b
}

// roundButton is the composer's send/stop control.
func roundButton(c *ui.Context, p *palette, ic *ui.SVG, label string, action func(), enabled bool) ui.Element {
	bg, fg := p.accent, p.onAccent
	if !enabled {
		bg, fg = p.hover, p.faint
	}
	b := ui.ButtonBase(c).Size(30, 30).Radius(15).Center().Background(bg).Label(label).Disabled(!enabled)
	b.OnClick(action)
	if b.FocusVisible() {
		b.Border(2, p.text)
	}
	b.Children(func() { ui.Icon(c, ic).FontSize(15).TextColor(fg) })
	return b
}

func pad(compact bool, full, small float32) float32 {
	if compact {
		return small
	}
	return full
}
