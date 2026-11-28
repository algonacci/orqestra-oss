package main

import (
	"testing"

	"github.com/algonacci/orqestra-oss/agent"
)

// A chat the owner is not looking at notifies when it finishes, fails or
// asks; the chat in front of a focused window does not; a click opens it.
func TestNotifications(t *testing.T) {
	run := askRunner{reqs: make(chan agent.Request, 4), answers: make(chan agent.Approval, 4)}
	a, h := newTestApp(run)
	var got []notice
	a.notify = func(n notice) { got = append(got, n) }
	a.windowFocused = true

	ch := a.cur()
	ch.title = "e2e"
	ch.input = "jalankan e2e"
	a.send()
	<-run.reqs
	for ch.pending == nil {
		h.next(t)
	}
	if len(got) != 0 {
		t.Fatalf("notified about the chat on screen: %+v", got)
	}
	a.answer(ch, true, false)
	<-run.answers
	h.drain(t, ch)
	if len(got) != 0 {
		t.Fatalf("notified while looking: %+v", got)
	}

	// Away from the window: the prompt and the end both notify.
	a.windowFocused = false
	ch.input = "lagi"
	a.send()
	<-run.reqs
	for ch.pending == nil {
		h.next(t)
	}
	if len(got) != 1 || got[0].Title != "Claude Code minta izin · Bash" || got[0].Body != "npm run e2e" || got[0].ID != "chat:"+ch.uid {
		t.Fatalf("prompt notice %+v", got)
	}
	a.answer(ch, true, false)
	<-run.answers
	h.drain(t, ch)
	if len(got) != 2 || got[1].Title != "Claude Code selesai" {
		t.Fatalf("done notice %+v", got)
	}

	// Another chat in front: the click brings this one back.
	a.windowFocused = true
	a.openChat(0, "/")
	if a.cur() == ch {
		t.Fatal("setup")
	}
	a.openFromNotice(got[1].ID)
	if a.cur() != ch {
		t.Fatal("click did not open the chat")
	}

	// Switched off: nothing.
	a.toggleNotifications()
	a.windowFocused = false
	a.notifyChat(ch, "x", "y")
	if len(got) != 2 || a.prefs.notifications() {
		t.Fatal("notification sent while off")
	}
}
