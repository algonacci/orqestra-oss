package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"
)

// TestMain keeps tests away from the user's real config.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "orqestra-test-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", dir)
	os.Setenv("USERPROFILE", dir)
	os.Setenv("APPDATA", filepath.Join(dir, "AppData", "Roaming"))
	os.Setenv("LOCALAPPDATA", filepath.Join(dir, "AppData", "Local"))
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, ".config"))
	defaultLang = langID // tests look for the Indonesian source text
	setLang("")
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func blockingApp() (*app, *fakeHost) {
	return newTestApp(fakeRunner{block: true})
}

// Nothing would be lost while idle: Primary+W closes the window at once.
func TestCloseIdleQuitsWithoutAsking(t *testing.T) {
	a, h := blockingApp()
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Key(ui.Cmd, ui.KeyW)
	if !h.closed || !a.allowClose || a.confirmQuit {
		t.Fatalf("closed %v, asked %v", h.closed, a.confirmQuit)
	}
}

// While a turn runs in any chat, closing asks; Batal keeps it and gives the
// keyboard back to the composer; Hentikan dan keluar closes the window, and
// OnClosed (shutdown) stops the agent.
func TestCloseWhileRunningAsks(t *testing.T) {
	a, h := blockingApp()
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Type("kerjakan")
	tt.Key(ui.Cmd, ui.KeyEnter)
	tt.Frame()
	if !a.anyBusy() {
		t.Fatal("Cmd+Enter did not send")
	}
	a.newChat() // the running chat is no longer the one shown
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyW)
	tt.Frame()
	if h.closed || !a.confirmQuit || !tt.HasText("Agent masih bekerja") {
		t.Fatalf("closed without asking: %v", tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyW) // ignored while the question shows
	if h.closed {
		t.Fatal("Primary+W closed behind the dialog")
	}
	tt.Key(0, ui.KeyEnter) // Batal has the focus: the safe default
	tt.Frame()
	if a.confirmQuit || h.closed || !a.anyBusy() || !tt.Focused("Pesan") {
		t.Fatalf("Batal: asking %v, closed %v, busy %v", a.confirmQuit, h.closed, a.anyBusy())
	}

	a.requestQuit() // the window's close button, Cmd+Q, the window manager
	tt.Frame()
	if err := tt.Click("Hentikan dan keluar"); err != nil {
		t.Fatal(err)
	}
	if !h.closed || !a.allowClose {
		t.Fatalf("confirm: closed %v", h.closed)
	}
	a.shutdown() // OnClosed
	h.next(t)    // the cancelled turn's late event is ignored
	if a.anyBusy() || !a.closed {
		t.Fatal("shutdown did not stop the agent")
	}
}

// Primary+W, and the menu's Close window, do nothing behind a dialog.
func TestCloseIgnoredBehindDialog(t *testing.T) {
	a, h := blockingApp()
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Key(ui.Cmd, ui.KeySlash)
	tt.Frame()
	tt.Key(ui.Cmd, ui.KeyW)
	a.execute("close") // the native menu item
	if h.closed || !a.help {
		t.Fatal("closed behind the shortcuts dialog")
	}
}

// SIGTERM while an agent works quits without asking, stopping the
// turn, also when the question already shows.
func TestTerminateWhileRunningDoesNotAsk(t *testing.T) {
	for _, asked := range []bool{false, true} {
		a, h := blockingApp()
		a.cur().input = "kerjakan"
		a.send()
		if !a.anyBusy() {
			t.Fatal("not running")
		}
		if asked {
			a.requestQuit()
			if !a.confirmQuit {
				t.Fatal("Cmd+Q did not ask")
			}
		}
		a.terminate()
		if !h.closed || !a.allowClose || a.confirmQuit {
			t.Fatalf("asked=%v: closed %v allow %v dialog %v", asked, h.closed, a.allowClose, a.confirmQuit)
		}
		a.shutdown()
		h.next(t)
		if a.anyBusy() {
			t.Fatal("turn not stopped")
		}
	}
}
