package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestPaletteKeyboardAndFocus(t *testing.T) {
	a, h := blockingApp()
	ch := a.cur()
	tt := ui.NewTester(a.view, 800, 560)
	ch.input = "kerjakan"
	tt.Key(ui.Cmd, ui.KeyK)
	if !a.palette || !tt.Focused("Cari perintah") {
		t.Fatal("palette did not take keyboard focus")
	}
	// Global commands must not execute behind a modal, including native menu calls.
	tt.Key(ui.Cmd, ui.KeyEnter)
	a.execute("send")
	if ch.busy {
		t.Fatal("background action ran behind palette")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.palette || !tt.Focused("Pesan") {
		t.Fatal("Escape did not give the keyboard back to the composer")
	}
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("kirim")
	tt.Key(0, ui.KeyEnter)
	if !ch.busy || a.palette {
		t.Fatal("palette did not send")
	}
	tt.Key(ui.Cmd, ui.KeyPeriod)
	h.next(t)
	tt.Frame()
	if ch.busy || ch.status != "Dihentikan" {
		t.Fatalf("stop shortcut failed: busy %v status %q", ch.busy, ch.status)
	}
}

func TestPaletteFilterAndEscapeDoesNotStopAgent(t *testing.T) {
	a, h := blockingApp()
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Type("kerjakan")
	tt.Key(ui.Cmd, ui.KeyEnter)
	defer a.shutdown()
	tt.Key(ui.Cmd, ui.KeyK)
	tt.Type("not an action")
	if !tt.HasText("Tidak ada perintah yang cocok") {
		t.Fatal("missing empty search state")
	}
	tt.Key(0, ui.KeyEnter)
	if !a.palette {
		t.Fatal("empty results executed a command")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.palette || !a.cur().busy || !tt.Focused("Pesan") {
		t.Fatal("Escape stopped the agent or lost focus")
	}
	a.stop()
	h.next(t)
}

func TestNativeMenuUsesGuardedCommands(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	ch := a.cur()
	// Menu callbacks share execute; disabled stop must not touch an idle chat.
	a.execute("stop")
	if ch.status != "Siap" || !ch.empty() {
		t.Fatal("idle stop changed the chat")
	}
	a.execute("send") // empty composer: disabled
	if ch.busy {
		t.Fatal("sent an empty message")
	}
	ch.input = "hai"
	a.help = true
	a.execute("send")
	if ch.busy {
		t.Fatal("menu action bypassed modal guard")
	}
	a.help = false
	a.shutdown()
	a.execute("send")
	if ch.busy {
		t.Fatal("action ran after shutdown")
	}
}
