package main

import (
	"context"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// stepRunner runs a turn that waits for release; with deliver set it reads
// one follow-up and answers it.
type stepRunner struct {
	id      string
	reqs    chan agent.Request
	release chan struct{}
	deliver *bool
}

func (r stepRunner) ID() string   { return r.id }
func (r stepRunner) Name() string { return r.id }
func (r stepRunner) Run(ctx context.Context, req agent.Request, emit func(agent.Event)) {
	r.reqs <- req
	emit(agent.Event{Kind: agent.Session, SessionID: "s-1"})
	emit(agent.Event{Kind: agent.Tool, Tool: "Bash", Text: "sleep"})
	if r.deliver != nil && req.Followups != nil {
		select {
		case f := <-req.Followups:
			f.Delivered <- *r.deliver
		case <-time.After(3 * time.Second):
		}
	}
	select {
	case <-r.release:
	case <-ctx.Done():
		emit(agent.Event{Kind: agent.Error, Text: "stopped"})
		return
	}
	emit(agent.Event{Kind: agent.Done, SessionID: "s-1"})
}

func waitReq(t *testing.T, reqs chan agent.Request) agent.Request {
	t.Helper()
	select {
	case r := <-reqs:
		return r
	case <-time.After(3 * time.Second):
		t.Fatal("no turn started")
	}
	return agent.Request{}
}

// opencode and pi have no input during a turn: the message queues and goes
// out as the next turn once this one ends.
func TestSendDuringTurnQueuesWithoutLiveInput(t *testing.T) {
	r := stepRunner{id: "opencode", reqs: make(chan agent.Request, 2), release: make(chan struct{}, 2)}
	a, h := newTestApp(r)
	a.cur().input = "kerjakan A"
	a.send()
	waitReq(t, r.reqs)
	h.next(t)
	h.next(t)
	ch := a.cur()
	ch.input = "sekalian B"
	if !a.canSend() {
		t.Fatal("cannot send while the agent works")
	}
	a.send()
	if len(ch.queuedMessages()) != 1 {
		t.Fatal("not queued")
	}
	tt := ui.NewTester(a.view, 1440, 860)
	if !tt.HasText("antre · terkirim setelah giliran ini") {
		t.Fatal("queued label missing")
	}
	r.release <- struct{}{}
	h.next(t) // Done: the queue goes out
	next := waitReq(t, r.reqs)
	if next.Prompt != "sekalian B" || len(ch.queuedMessages()) != 0 || !ch.busy {
		t.Fatalf("queue not sent: %+v", next)
	}
	r.release <- struct{}{}
	h.drain(t, ch)
	users := 0
	for _, m := range ch.msgs {
		if m.role == roleUser {
			users++
		}
	}
	if users != 2 {
		t.Fatalf("user messages %d (duplicated?)", users)
	}
}

// Claude takes the message during the turn: nothing queues, nothing is sent
// twice.
func TestSendDuringClaudeTurnGoesLive(t *testing.T) {
	yes := true
	r := stepRunner{id: "claude", reqs: make(chan agent.Request, 2), release: make(chan struct{}, 1), deliver: &yes}
	a, h := newTestApp(r)
	a.cur().input = "kerjakan A"
	a.send()
	req := waitReq(t, r.reqs)
	if req.Followups == nil {
		t.Fatal("no follow-up channel for claude")
	}
	h.next(t)
	h.next(t)
	ch := a.cur()
	ch.input = "tambahan B"
	a.send()
	time.Sleep(100 * time.Millisecond) // the runner answers Delivered
	r.release <- struct{}{}
	h.drain(t, ch)
	select {
	case extra := <-r.reqs:
		t.Fatalf("delivered message sent again: %+v", extra.Prompt)
	case <-time.After(200 * time.Millisecond):
	}
	if len(ch.queuedMessages()) != 0 {
		t.Fatal("delivered message left queued")
	}
}

// A Claude message that arrived after its input closed queues for the next
// turn; a stopped turn keeps the queue for the owner instead of sending it.
func TestUndeliveredAndStoppedQueue(t *testing.T) {
	no := false
	r := stepRunner{id: "claude", reqs: make(chan agent.Request, 2), release: make(chan struct{}, 1), deliver: &no}
	a, h := newTestApp(r)
	a.cur().input = "kerjakan A"
	a.send()
	waitReq(t, r.reqs)
	h.next(t)
	h.next(t)
	ch := a.cur()
	ch.input = "tambahan B"
	a.send()
	time.Sleep(100 * time.Millisecond)
	a.stop()
	if len(ch.queuedMessages()) != 1 {
		t.Fatal("undelivered message not queued")
	}
	select {
	case <-r.reqs:
		t.Fatal("queue sent after stop")
	case <-time.After(200 * time.Millisecond):
	}
	tt := ui.NewTester(a.view, 1440, 860)
	if !tt.HasText("1 pesan antre belum terkirim") {
		t.Fatalf("queue bar missing: %v", tt.Texts())
	}
	// The queue survives a restart, unsent.
	b, _ := newTestApp(r)
	if err := b.restore(a.snapshot()); err != nil {
		t.Fatal(err)
	}
	if len(b.cur().queuedMessages()) != 1 {
		t.Fatal("queue lost on restart")
	}
	if err := tt.Click("Kirim antrean"); err != nil {
		t.Fatal(err)
	}
	if next := waitReq(t, r.reqs); next.Prompt != "tambahan B" {
		t.Fatalf("sent %q", next.Prompt)
	}
	_ = h
}
