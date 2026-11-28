package main

import (
	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

func validPermissions(id string, p agent.Permissions) bool {
	switch id {
	case "claude":
		if p.OpencodeAuto || (p.ClaudeCommands && p.ClaudeMode != "acceptEdits") {
			return false
		}
		return p.ClaudeMode == "" || p.ClaudeMode == "manual" || p.ClaudeMode == "acceptEdits" || p.ClaudeMode == "auto"
	case "opencode":
		return p.ClaudeMode == "" && !p.ClaudeCommands
	default:
		return p == (agent.Permissions{})
	}
}

func (a *app) setPermissions(ch *chat, p agent.Permissions) {
	if a.closed || a.quitting || ch.busy || !validPermissions(a.runnerOf(ch).ID(), p) {
		return
	}
	ch.permissions = p
	a.persist()
}

// Separate row keeps the selected mode and its scope readable on narrow windows.
// Default means no extra automatic approval, not a sandbox or read-only mode.
func (a *app) permissionPicker(c *ui.Context, p *palette, ch *chat) {
	r := a.runnerOf(ch)
	id := r.ID()
	if _, ok := r.(agent.Pi); ok {
		// pi -p (and its fork omp) has no approval step at all: say so
		// where the prompt is typed.
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("IZIN TOOL")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
			ui.Icon(c, icAlert).FontSize(12).TextColor(p.warn)
			ui.Text(c, Tf("%s menjalankan read, bash, edit, write tanpa minta izin.", r.Name())).FontSize(11).TextColor(p.warn).Wrap().Grow(1).MinWidth(0)
		})
		return
	}
	if _, ok := r.(agent.ACP); ok {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("IZIN TOOL")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
			ui.Text(c, Tf("lewat ACP · tool yang perlu izin menurut aturan %s ditanyakan di sini dulu.", r.Name())).FontSize(11).TextColor(p.muted).Wrap().Grow(1).MinWidth(0)
		})
		return
	}
	if id != "claude" && id != "opencode" {
		return
	}
	type choice struct {
		label string
		value agent.Permissions
	}
	var options []choice
	var detail string
	selected := 0
	if id == "claude" {
		options = []choice{
			{T("Manual"), agent.Permissions{}},
			{T("Edit otomatis"), agent.Permissions{ClaudeMode: "acceptEdits"}},
			{T("Edit + perintah dev"), agent.Permissions{ClaudeMode: "acceptEdits", ClaudeCommands: true}},
			{T("Auto"), agent.Permissions{ClaudeMode: "auto"}},
		}
		detail = T("manual · setiap tool yang perlu izin ditanyakan di sini dulu.")
		switch {
		case ch.permissions.ClaudeMode == "acceptEdits" && ch.permissions.ClaudeCommands:
			selected = 2
			detail = Tf("acceptEdits + %d perintah build/test/lint/git-baca jalan otomatis (settings.json: claude_dev_commands); sisanya ditanyakan.", len(a.prefs.devCommands()))
		case ch.permissions.ClaudeMode == "acceptEdits":
			selected = 1
			detail = T("acceptEdits · edit file jalan otomatis; perintah ditanyakan dulu.")
		case ch.permissions.ClaudeMode == "auto":
			selected = 3
			detail = T("auto · classifier Claude memutuskan; perintah yang kamu minta langsung dijalankan, termasuk push dan deploy.")
		}
	} else {
		options = []choice{{T("Konfigurasi"), agent.Permissions{}}, {T("Auto"), agent.Permissions{OpencodeAuto: true}}}
		detail = T("Tanpa --auto · ikuti aturan izin opencode; bukan mode read-only.")
		if ch.permissions.OpencodeAuto {
			selected = 1
			detail = T("--auto · setujui permintaan izin otomatis, kecuali aturan deny.")
		}
	}
	ui.Column(c).FillWidth().Gap(5).Children(func() {
		ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, T("IZIN TOOL")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
			for i, opt := range options {
				b := ghostButton(c, p, opt.label, func() { a.setPermissions(ch, opt.value) }).Disabled(ch.busy || a.quitting)
				if i == selected {
					b.Background(p.soft).Border(1, p.accent)
				}
			}
		})
		ui.Text(c, detail).FontSize(11).TextColor(p.muted).Wrap()
	})
}
