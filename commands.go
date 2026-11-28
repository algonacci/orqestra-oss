package main

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// One action catalog drives shortcuts, menus, help and palette availability.
// Keep domain commands here instead of making independent UI-only handlers.
type command struct {
	id, label, keyName string
	key                ui.Key
	mods               ui.Modifiers
	enabled            bool
	run                func()
}

func shortcutHint(key string) string {
	if key == "" {
		return ""
	}
	if runtime.GOOS == "darwin" {
		return "⌘" + key
	}
	return "Ctrl+" + key
}

func (a *app) commands() []command {
	open := !a.closed
	inSession := a.route.view == viewSessions || a.panelTab == tabAgent
	cmds := []command{
		{"send", T("Kirim pesan"), "Enter", ui.KeyEnter, ui.Cmd, a.canSend(), a.send},
		{"stop", T("Hentikan agent"), ".", ui.KeyPeriod, ui.Cmd, open && a.cur().busy, a.stop},
		{"new", T("Sesi agent baru"), "N", ui.KeyN, ui.Cmd, open, a.newSession},
		{"folder", T("Pilih folder kerja"), "O", ui.KeyO, ui.Cmd, open && inSession && a.route.view == viewSessions && !a.cur().busy, a.toggleFolders},
		{"go:quick", T("Buka ") + T("Quick Launch"), "0", ui.Key0, ui.Cmd, open, func() { a.navigate(route{view: viewQuick}) }},
		{"go:command", T("Buka ") + T("Command Center"), "1", ui.Key1, ui.Cmd, open, func() { a.navigate(route{view: viewCommand}) }},
		{"go:inbox", T("Buka Inbox"), "2", ui.Key2, ui.Cmd, open, func() { a.navigate(route{view: viewInbox}) }},
		{"go:sessions", T("Buka Sesi agent"), "3", ui.Key3, ui.Cmd, open, func() { a.navigate(route{view: viewSessions}) }},
		{"back", T("Kembali"), "[", ui.KeyBracketLeft, ui.Cmd, open && len(a.back) > 0, a.goBack},
		{"forward", T("Maju"), "]", ui.KeyBracketRight, ui.Cmd, open && len(a.forward) > 0, a.goForward},
		{"sidebar", T("Tampilkan/sembunyikan navigasi"), "B", ui.KeyB, ui.Cmd, open, a.toggleSidebar},
		{"panel", T("Tampilkan/sembunyikan panel konteks"), "I", ui.KeyI, ui.Cmd, open, a.togglePanel},
		{"agent", T("Tanya agent di panel"), "", 0, 0, open && a.route.view != viewSessions, a.askAgent},
		{"theme", T("Ganti tema (sistem/terang/gelap)"), "J", ui.KeyJ, ui.Cmd, open, a.cycleTheme},
		{"notify", notifyLabel(a.prefs), "", 0, 0, open, a.toggleNotifications},
		// No shortcut: Cmd+Backspace already deletes a line in the composer.
		{"delete", T("Hapus sesi ini…"), "", 0, 0, open && a.route.view == viewSessions && !a.cur().busy && !a.cur().empty(), func() { a.askDelete(a.cur().id) }},
		{"help", T("Pintasan keyboard"), "/", ui.KeySlash, ui.Cmd, open, func() { a.help = true }},
		{"close", T("Tutup jendela"), "W", ui.KeyW, ui.Cmd, open, a.requestQuit},
	}
	for _, pr := range a.ops.projects {
		if !pr.Archived.IsZero() {
			continue
		}
		id := pr.ID
		cmds = append(cmds, command{id: "project:" + id, label: T("Buka project ") + pr.Name, enabled: open,
			run: func() { a.navigate(route{view: viewProject, id: id}) }})
		if pr.ContextDir != "" {
			cmds = append(cmds, command{id: "support:" + id, label: T("Chat support ") + pr.Name, enabled: open,
				run: func() { a.openProjectChat(id, false) }})
		}
	}
	for _, e := range a.entityChats() {
		id := e.ID
		cmds = append(cmds, command{id: "chat:" + id, label: entityChatLabel(e), enabled: open, run: func() { a.openEntityChat(id) }})
	}
	// Every page is reachable from the palette by name.
	for _, sec := range a.navSections() {
		for _, it := range sec.items {
			if it.key != "" {
				continue // already above, with its shortcut
			}
			r := it.r
			cmds = append(cmds, command{id: fmt.Sprintf("go:%d:%s", r.view, r.id), label: T("Buka ") + it.label,
				enabled: open, run: func() { a.navigate(r) }})
		}
	}
	return cmds
}

// newSession opens a fresh session in Agent → Sesi.
func (a *app) newSession() {
	if a.closed || a.quitting {
		return
	}
	if a.route.view != viewSessions && a.panelTab != tabAgent {
		a.navigate(route{view: viewSessions})
	}
	a.newChat()
}

// modal reports whether a dialog is open: commands wait until it closes.
func (a *app) modal() bool {
	return a.palette || a.help || a.confirmQuit || a.quitFailed || a.deleting
}

func (a *app) execute(id string) {
	if a.modal() {
		return
	}
	for _, cmd := range a.commands() {
		if cmd.id == id && cmd.enabled {
			cmd.run()
			return
		}
	}
}

func (a *app) openCommands() {
	if a.closed || a.modal() {
		return
	}
	a.query, a.selected, a.palette = "", 0, true
}

func (a *app) matchingCommands() []command {
	var result []command
	for _, cmd := range a.commands() {
		if cmd.enabled && strings.Contains(strings.ToLower(cmd.label), strings.ToLower(strings.TrimSpace(a.query))) {
			result = append(result, cmd)
		}
	}
	return result
}

func (a *app) shortcuts(c *ui.Context) {
	c.OnShortcut(ui.Cmd, ui.KeyK, a.openCommands)
	for _, cmd := range a.commands() {
		if cmd.keyName != "" {
			c.OnShortcut(cmd.mods, cmd.key, func() { a.execute(cmd.id) })
		}
	}
}

func (a *app) dialogPanel(c *ui.Context, backdrop, panel ui.Element, width float32) {
	p := a.pal()
	backdrop.Background(ui.RGBA(0, 0, 0, 0.45))
	w, _ := c.Size()
	panel.Width(min(width, w-32)).Padding(16).Gap(10).Radius(12).Background(p.raised).Border(1, p.line)
}

func (a *app) commandDialogs(c *ui.Context) {
	p := a.pal()
	ui.DialogBase(c, &a.palette, func(backdrop, panel ui.Element) {
		a.dialogPanel(c, backdrop, panel, 520)
		input := ui.TextInputBase(c, &a.query).Label(T("Cari perintah")).Placeholder(T("Cari perintah…")).
			FillWidth().Height(36).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).AutoFocus()
		if input.Changed() {
			a.selected = 0
		}
		matches := a.matchingCommands()
		a.selected = min(a.selected, max(0, len(matches)-1))
		choose := func(id string) { a.palette = false; a.execute(id) }
		input.OnTextKey(func(k ui.TextKey) bool {
			if k.Mods != 0 {
				return false
			}
			switch k.Key {
			case ui.KeyDown:
				a.selected = min(a.selected+1, max(0, len(matches)-1))
			case ui.KeyUp:
				a.selected = max(0, a.selected-1)
			case ui.KeyEnter:
				if len(matches) > 0 {
					choose(matches[a.selected].id)
				}
			default:
				return false
			}
			return true
		})
		for i, cmd := range matches {
			c.Key(cmd.id)
			row := ui.ButtonBase(c).FillWidth().Height(34).Padding(0, 10).Radius(8).Label(cmd.label)
			row.OnClick(func() { choose(cmd.id) })
			if i == a.selected || row.Hovered() {
				row.Background(p.soft)
			}
			row.Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
					ui.Text(c, cmd.label).FontSize(13).TextColor(p.text)
					ui.Spacer(c)
					ui.Text(c, shortcutHint(cmd.keyName)).Font(monoFont).FontSize(11).TextColor(p.faint)
				})
			})
		}
		if len(matches) == 0 {
			ui.Text(c, T("Tidak ada perintah yang cocok")).FontSize(13).TextColor(p.muted)
		}
		ui.Text(c, T("↑↓ pilih · Enter jalankan · Esc tutup")).Font(monoFont).FontSize(11).TextColor(p.faint)
	})
	ui.DialogBase(c, &a.help, func(backdrop, panel ui.Element) {
		a.dialogPanel(c, backdrop, panel, 460)
		ui.Text(c, T("Pintasan keyboard")).FontWeight(700).TextColor(p.text)
		row := func(key, label string) {
			ui.Row(c).FillWidth().Children(func() {
				ui.Text(c, label).FontSize(13).TextColor(p.text)
				ui.Spacer(c)
				ui.Text(c, key).Font(monoFont).FontSize(12).TextColor(p.muted)
			})
		}
		row(shortcutHint("K"), T("Perintah"))
		row("Enter", T("Kirim (Shift+Enter baris baru)"))
		for _, cmd := range a.commands() {
			if cmd.keyName != "" {
				row(shortcutHint(cmd.keyName), cmd.label)
			}
		}
		row("Tab / Shift+Tab", T("Pindah fokus"))
		row("Esc", T("Tutup dialog"))
		primaryButton(c, p, T("Tutup"), func() { a.help = false }).AutoFocus()
	})
	ui.DialogBase(c, &a.confirmQuit, func(backdrop, panel ui.Element) {
		a.dialogPanel(c, backdrop, panel, 420)
		ui.Text(c, T("Agent masih bekerja")).FontWeight(700).TextColor(p.text)
		ui.Text(c, T("Keluar akan menghentikannya.")).FontSize(13).TextColor(p.muted)
		ui.Row(c).Gap(8).Justify(ui.End).FillWidth().Children(func() {
			ghostButton(c, p, T("Batal"), func() { a.confirmQuit = false }).AutoFocus()
			primaryButton(c, p, T("Hentikan dan keluar"), a.quit)
		})
	})
	ui.DialogBase(c, &a.quitFailed, func(backdrop, panel ui.Element) {
		a.dialogPanel(c, backdrop, panel, 440)
		ui.Text(c, T("Chat belum tersimpan")).FontWeight(700).TextColor(p.text)
		ui.Text(c, a.historyError).FontSize(13).TextColor(p.muted).Wrap().Selectable()
		ui.Text(c, T("Keluar sekarang membuang perubahan sejak penyimpanan terakhir.")).FontSize(13).TextColor(p.muted).Wrap()
		ui.Row(c).Gap(8).Justify(ui.End).FillWidth().Children(func() {
			ghostButton(c, p, T("Coba lagi"), a.retryQuit).AutoFocus()
			primaryButton(c, p, T("Keluar tanpa menyimpan"), a.quitWithoutSaving)
		})
	})
	a.deleteDialog(c, p)
	// Closing any dialog (Escape, Batal) gives the keyboard back to the composer.
	if a.dialogShown && !a.modal() {
		a.primary.Focus()
	}
	a.dialogShown = a.modal()
}

func (a *app) menu() *mygo.Menu {
	items := []*mygo.MenuItem{{Label: T("Perintah…"), Accelerator: "CmdOrCtrl+K", Click: func(*mygo.MenuItem, *mygo.Window) { a.host.Update(a.openCommands) }}}
	for _, cmd := range a.commands() {
		if strings.Count(cmd.id, ":") > 1 {
			continue // per-page navigation lives in the palette, not the menu
		}
		accel := ""
		if cmd.keyName != "" {
			accel = "CmdOrCtrl+" + cmd.keyName
		}
		items = append(items, &mygo.MenuItem{Label: cmd.label, Accelerator: accel,
			Click: func(*mygo.MenuItem, *mygo.Window) { a.host.Update(func() { a.execute(cmd.id) }) }})
	}
	return mygo.NewMenu([]*mygo.MenuItem{
		{Role: mygo.RoleAppMenu}, {Label: T("Aksi"), Submenu: items},
		{Role: mygo.RoleEditMenu}, {Role: mygo.RoleViewMenu}, {Role: mygo.RoleWindowMenu},
	})
}

func notifyLabel(s settings) string {
	if s.notifications() {
		return T("Matikan notifikasi desktop")
	}
	return T("Nyalakan notifikasi desktop")
}
