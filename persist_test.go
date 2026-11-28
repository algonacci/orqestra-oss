package main

import (
	"errors"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// countingSaves records saves and lets the test fire scheduled timers.
type countingSaves struct {
	saves  int
	timers []func()
	err    error
}

func (s *countingSaves) install(a *app) {
	a.saveHistory = func(_ history, done func(error)) {
		s.saves++
		err := s.err
		go done(err)
	}
	a.after = func(_ time.Duration, fn func()) { s.timers = append(s.timers, fn) }
}

func (s *countingSaves) fire() {
	timers := s.timers
	s.timers = nil
	for _, fn := range timers {
		fn()
	}
}

// A streamed reply saves when it starts and ends, not once per token.
func TestStreamingSavesAreCoalesced(t *testing.T) {
	events := []agent.Event{{Kind: agent.Session, SessionID: "s-1"}}
	for i := 0; i < 100; i++ {
		events = append(events, agent.Event{Kind: agent.TextDelta, Text: "x"})
	}
	events = append(events, agent.Event{Kind: agent.Done, SessionID: "s-1"})
	a, h := newTestApp(fakeRunner{events: events})
	s := &countingSaves{}
	s.install(a)
	ch := a.cur()
	ch.input = "tulis panjang"
	a.send()
	sentSaves := s.saves
	for ch.busy {
		h.next(t)
	}
	// send + Session + Done save at once; 100 deltas only schedule one timer.
	if got := s.saves - sentSaves; got != 2 {
		t.Fatalf("turn caused %d immediate saves, want 2 (Session, Done)", got)
	}
	if len(s.timers) != 1 {
		t.Fatalf("100 deltas scheduled %d timers, want 1", len(s.timers))
	}
	s.fire()
	h.next(t)
	if !a.persistPending && s.saves-sentSaves != 3 {
		t.Fatalf("debounced save did not run: %d", s.saves-sentSaves)
	}
	if len(ch.msgs[len(ch.msgs)-1].text) != 100 {
		t.Fatal("streamed text incomplete")
	}
}

func TestTypingSavesAreCoalesced(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	s := &countingSaves{}
	s.install(a)
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Type("ketikan panjang sekali")
	if s.saves != 0 || len(s.timers) != 1 {
		t.Fatalf("typing: %d saves, %d timers; want 0 and 1", s.saves, len(s.timers))
	}
}

// If the final save keeps failing, the user can still leave.
func TestQuitWhenSaveFails(t *testing.T) {
	a, h := newTestApp(fakeRunner{})
	s := &countingSaves{err: errors.New("disk penuh")}
	s.install(a)
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Key(ui.Cmd, ui.KeyW)
	h.next(t)
	tt.Frame()
	if h.closed || !a.quitFailed || !tt.HasText("Chat belum tersimpan") || !tt.HasText("Chat belum tersimpan: disk penuh") {
		t.Fatalf("no failure dialog: closed %v texts %v", h.closed, tt.Texts())
	}
	tt.Key(ui.Cmd, ui.KeyW) // a dialog is open: ignored
	if h.closed {
		t.Fatal("closed behind the dialog")
	}
	if err := tt.Click("Coba lagi"); err != nil {
		t.Fatal(err)
	}
	h.next(t)
	tt.Frame()
	if h.closed || !a.quitFailed || s.saves != 2 {
		t.Fatalf("retry: closed %v asking %v saves %d", h.closed, a.quitFailed, s.saves)
	}
	if err := tt.Click("Keluar tanpa menyimpan"); err != nil {
		t.Fatal(err)
	}
	if !h.closed || !a.allowClose {
		t.Fatal("could not quit without saving")
	}
}

// A save that fails later recovers on retry and then closes.
func TestQuitRetrySucceeds(t *testing.T) {
	a, h := newTestApp(fakeRunner{})
	s := &countingSaves{err: errors.New("sementara")}
	s.install(a)
	a.requestQuit()
	h.next(t)
	if !a.quitFailed {
		t.Fatal("expected the failure dialog")
	}
	s.err = nil
	a.retryQuit()
	h.next(t)
	if !h.closed || a.quitFailed {
		t.Fatalf("retry did not close: closed %v", h.closed)
	}
}
