package main

import (
	"fmt"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	cmdui "github.com/egoist/mygo/ui/command"
)

// One action catalog drives shortcuts, the native menu, the shortcut list
// and the palette (UI-004). Keep domain commands here instead of making
// independent UI-only handlers.
type command struct {
	id, label, keyName string
	key                ui.Key
	mods               ui.Modifiers
	enabled            bool
	run                func()
	// detail marks a palette-only item (a project, chat or page): its kind,
	// shown beside the name; such items stay out of the menu and help.
	detail string
}

// keys names the Primary+key shortcuts by the menu's accelerator suffix.
var keys = map[string]ui.Key{
	"0": ui.Key0, "1": ui.Key1, "2": ui.Key2, "3": ui.Key3, "B": ui.KeyB, "F": ui.KeyF, "I": ui.KeyI,
	"J": ui.KeyJ, "K": ui.KeyK, "N": ui.KeyN, "O": ui.KeyO, "V": ui.KeyV, "W": ui.KeyW,
	".": ui.KeyPeriod, ",": ui.KeyComma, "/": ui.KeySlash, "[": ui.KeyBracketLeft, "]": ui.KeyBracketRight,
	"Enter": ui.KeyEnter,
}

// shortcutHint names Primary+key as the OS does: "⌘K" on a Mac, "Ctrl+K"
// elsewhere (UI-013).
func shortcutHint(key string) string {
	k, ok := keys[key]
	if !ok {
		return ""
	}
	return ui.ShortcutText(ui.Cmd, k)
}

func (a *app) commands() []command {
	open := !a.closed
	inSession := a.route.view == viewSessions || a.panelTab == tabAgent
	fsMods, fsKey := fullScreenKey()
	cmds := []command{
		{"send", T("Kirim pesan"), "Enter", ui.KeyEnter, ui.Cmd, a.canSend(), a.send, ""},
		{"stop", T("Hentikan agent"), ".", ui.KeyPeriod, ui.Cmd, open && a.cur().busy, a.stop, ""},
		{"new", T("Sesi agent baru"), "N", ui.KeyN, ui.Cmd, open, a.newSession, ""},
		{"folder", T("Pilih folder kerja"), "O", ui.KeyO, ui.Cmd, open && inSession && a.route.view == viewSessions && !a.cur().busy, a.toggleFolders, ""},
		{"go:quick", T("Buka ") + T("Quick Launch"), "0", ui.Key0, ui.Cmd, open, func() { a.navigate(route{view: viewQuick}) }, ""},
		{"go:command", T("Buka ") + T("Command Center"), "1", ui.Key1, ui.Cmd, open, func() { a.navigate(route{view: viewCommand}) }, ""},
		{"go:inbox", T("Buka Inbox"), "2", ui.Key2, ui.Cmd, open, func() { a.navigate(route{view: viewInbox}) }, ""},
		{"go:sessions", T("Buka Sesi agent"), "3", ui.Key3, ui.Cmd, open, a.freshSession, ""},
		{"back", T("Kembali"), "[", ui.KeyBracketLeft, ui.Cmd, open && len(a.back) > 0, a.goBack, ""},
		{"forward", T("Maju"), "]", ui.KeyBracketRight, ui.Cmd, open && len(a.forward) > 0, a.goForward, ""},
		{"sidebar", T("Tampilkan/sembunyikan navigasi"), "B", ui.KeyB, ui.Cmd, open, a.toggleSidebar, ""},
		{"panel", T("Tampilkan/sembunyikan panel konteks"), "I", ui.KeyI, ui.Cmd, open, a.togglePanel, ""},
		{"agent", T("Tanya agent di panel"), "", 0, 0, open && a.route.view != viewSessions, a.askAgent, ""},
		{"theme", T("Ganti tema (sistem/terang/gelap)"), "J", ui.KeyJ, ui.Cmd, open, a.cycleTheme, ""},
		{"notify", notifyLabel(a.prefs), "", 0, 0, open, a.toggleNotifications, ""},
		// No shortcut: Cmd+Backspace already deletes a line in the composer.
		{"delete", T("Hapus sesi ini…"), "", 0, 0, open && a.route.view == viewSessions && !a.cur().busy && !a.cur().empty(), func() { a.askDelete(a.cur().id) }, ""},
		{"settings", T("Buka ") + T("Pengaturan"), ",", ui.KeyComma, ui.Cmd, open, func() { a.navigate(route{view: viewSettings}) }, ""},
		{"fullscreen", T("Masuk/keluar layar penuh"), "", fsKey, fsMods, open, a.toggleFullScreen, ""},
		{"help", T("Pintasan keyboard"), "/", ui.KeySlash, ui.Cmd, open, func() { a.help = true }, ""},
		{"close", T("Tutup jendela"), "W", ui.KeyW, ui.Cmd, open, a.requestQuit, ""},
	}
	for _, pr := range a.ops.projects {
		if !pr.Archived.IsZero() {
			continue
		}
		id := pr.ID
		cmds = append(cmds, command{id: "project:" + id, label: pr.Name, detail: T("Project"), enabled: open,
			run: func() { a.navigate(route{view: viewProject, id: id}) }})
		if pr.ContextDir != "" {
			cmds = append(cmds, command{id: "support:" + id, label: pr.Name, detail: T("Chat support"), enabled: open,
				run: func() { a.openProjectChat(id, false) }})
		}
	}
	for _, e := range a.entityChats() {
		id := e.ID
		cmds = append(cmds, command{id: "chat:" + id, label: entityChatLabel(e), detail: T("Chat"), enabled: open, run: func() { a.openEntityChat(id) }})
	}
	if len(a.chats) > 0 && !a.cur().empty() {
		for _, t := range a.handoffTargets(a.cur()) {
			cmds = append(cmds, command{id: "handoff:" + t.label, label: Tf("Lanjut di %s", t.label), detail: T("Sesi"),
				enabled: open && !a.cur().busy, run: func() { a.handOff(t) }})
		}
	}
	// Every page is reachable from the palette by name.
	for _, sec := range a.navSections() {
		for _, it := range sec.items {
			if it.key != "" {
				continue // already above, with its shortcut
			}
			r := it.r
			cmds = append(cmds, command{id: fmt.Sprintf("go:%d:%s", r.view, r.id), label: it.label, detail: T("Halaman"),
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
	return a.palette.Open || a.help || a.asking.open || a.confirmQuit || a.quitFailed || a.deleting || a.deletingAll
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
	a.palette.Open = true
}

// fullScreenKey is the native role's key: Ctrl+Cmd+F on a Mac, F11 elsewhere.
func fullScreenKey() (ui.Modifiers, ui.Key) {
	if runtime.GOOS == "darwin" {
		return ui.Ctrl | ui.Cmd, ui.KeyF
	}
	return 0, ui.KeyF11
}

func (a *app) toggleFullScreen() {
	if a.fullScreen != nil {
		a.fullScreen()
	}
}

func (a *app) shortcuts(c *ui.Context) {
	c.OnShortcut(ui.Cmd, ui.KeyK, a.openCommands)
	for _, cmd := range a.commands() {
		// On macOS the View menu's role has the full screen key. Elsewhere
		// the view takes F11 before the role would.
		if cmd.key == 0 || cmd.id == "fullscreen" && runtime.GOOS == "darwin" {
			continue
		}
		c.OnShortcut(cmd.mods, cmd.key, func() { a.execute(cmd.id) })
	}
}

// confirmation is a pending question before something is lost (ask).
type confirmation struct {
	open                   bool
	title, message, action string
	run                    func()
}

// ask confirms a destructive action before run (UI-005).
func (a *app) ask(title, message, action string, run func()) {
	a.asking = confirmation{open: true, title: title, message: message, action: action, run: run}
}

func confirmed(c *ui.Context, open *bool, title, message, action string) bool {
	return ui.AlertDialogWith(c, open, title, message,
		ui.AlertButton{Label: T("Batal")}, ui.AlertButton{Label: action, Destructive: true}) == 1
}

func (a *app) dialogPanel(c *ui.Context, backdrop, panel ui.Element, width float32) {
	p := a.pal()
	shade := float32(0.32)
	if a.dark() {
		shade = 0.5
	}
	backdrop.Background(ui.RGBA(0, 0, 0, shade))
	w, _ := c.Size()
	panel.Width(min(width, w-32)).Padding(dialogPad).Gap(12).Radius(dialogRadius).Background(p.raised).Border(1, p.line)
}

func (a *app) commandDialogs(c *ui.Context) {
	p := a.pal()
	a.palette.Label, a.palette.Placeholder, a.palette.EmptyText = T("Cari perintah"), T("Cari perintah…"), T("Tidak ada perintah yang cocok")
	var items []cmdui.Item
	for _, cmd := range a.commands() {
		keywords := ""
		if cmd.detail != "" {
			keywords = T("Buka ") + cmd.detail // "buka finance" still finds the page
		}
		items = append(items, cmdui.Item{ID: cmd.id, Title: cmd.label, Detail: cmd.detail, Keywords: keywords,
			Shortcut: cmdui.Shortcut{Mods: cmd.mods, Key: cmd.key}, Disabled: !cmd.enabled})
	}
	if id, ok := cmdui.Palette(c, &a.palette, items); ok {
		a.dialogShown = true // the command decides where the keyboard goes
		a.execute(id)
	}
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
			if cmd.key != 0 && cmd.detail == "" {
				row(ui.ShortcutText(cmd.mods, cmd.key), cmd.label)
			}
		}
		row("Tab / Shift+Tab", T("Pindah fokus"))
		row("Esc", T("Tutup dialog"))
		primaryButton(c, p, T("Tutup"), func() { a.help = false }).AutoFocus()
	})
	// Confirmations (UI-005): Cancel first, with the focus and Enter; the
	// action in the danger color.
	if confirmed(c, &a.confirmQuit, T("Agent masih bekerja"), T("Keluar akan menghentikannya."), T("Hentikan dan keluar")) {
		a.quit()
	}
	switch ui.AlertDialogWith(c, &a.quitFailed, T("Chat belum tersimpan"),
		a.historyError+"\n\n"+T("Keluar sekarang membuang perubahan sejak penyimpanan terakhir."),
		ui.AlertButton{Label: T("Coba lagi")}, ui.AlertButton{Label: T("Keluar tanpa menyimpan"), Destructive: true}) {
	case 0:
		a.retryQuit()
	case 1:
		a.quitWithoutSaving()
	}
	if confirmed(c, &a.asking.open, a.asking.title, a.asking.message, a.asking.action) && a.asking.run != nil {
		a.asking.run()
	}
	a.deleteDialog(c)
	a.deleteAllDialog(c)
	// Closing any dialog (Escape, Batal) gives the keyboard back to the composer.
	if a.dialogShown && !a.modal() {
		a.primary.Focus()
	}
	a.dialogShown = a.modal()
}

// menu is installed on every OS (UI-011). Its items go through execute, so
// a dialog holds them as it holds shortcuts (NAV-003, NAV-004).
func (a *app) menu() *mygo.Menu { return mygo.NewMenu(a.menuItems()) }

func (a *app) menuItems() []*mygo.MenuItem {
	all := a.commands()
	item := func(cmd command) *mygo.MenuItem {
		m := &mygo.MenuItem{Label: cmd.label, Click: func(*mygo.MenuItem, *mygo.Window) { a.host.Update(func() { a.execute(cmd.id) }) }}
		if cmd.keyName != "" {
			m.Accelerator = "CmdOrCtrl+" + cmd.keyName
		}
		return m
	}
	pick := func(ids ...string) []*mygo.MenuItem {
		var out []*mygo.MenuItem
		for _, id := range ids {
			for _, cmd := range all {
				if cmd.id == id {
					out = append(out, item(cmd))
				}
			}
		}
		return out
	}
	placed := map[string]bool{}
	for _, id := range []string{"new", "folder", "settings", "close", "sidebar", "panel", "fullscreen", "help"} {
		placed[id] = true
	}
	var actions []*mygo.MenuItem
	for _, cmd := range all {
		if cmd.detail == "" && !placed[cmd.id] {
			actions = append(actions, item(cmd))
		}
	}
	commands := &mygo.MenuItem{Label: T("Perintah…"), Accelerator: "CmdOrCtrl+K",
		Click: func(*mygo.MenuItem, *mygo.Window) { a.host.Update(a.openCommands) }}
	view := append([]*mygo.MenuItem{commands}, pick("sidebar", "panel")...)
	view = append(view, &mygo.MenuItem{Role: mygo.RoleToggleFullScreen})
	return []*mygo.MenuItem{
		{Role: mygo.RoleAppMenu},
		{Label: T("Berkas"), Submenu: pick("new", "folder", "settings", "close")},
		{Role: mygo.RoleEditMenu},
		{Label: T("Aksi"), Submenu: actions},
		{Label: T("Tampilan"), Submenu: view},
		{Role: mygo.RoleWindowMenu},
		{Label: T("Bantuan"), Submenu: pick("help")},
	}
}

func notifyLabel(s settings) string {
	if s.notifications() {
		return T("Matikan notifikasi desktop")
	}
	return T("Nyalakan notifikasi desktop")
}
