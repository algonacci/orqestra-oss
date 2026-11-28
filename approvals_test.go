package main

import (
	"context"
	"testing"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// askRunner asks for one command per turn and reports the answer.
type askRunner struct {
	reqs    chan agent.Request
	answers chan agent.Approval
}

func (askRunner) ID() string   { return "claude" }
func (askRunner) Name() string { return "Claude Code" }
func (r askRunner) Run(ctx context.Context, req agent.Request, emit func(agent.Event)) {
	r.reqs <- req
	ans := req.Approve(ctx, agent.ApprovalRequest{Tool: "Bash", Summary: "npm run e2e", Rules: []string{"Bash(npm run e2e)"}})
	r.answers <- ans
	if ctx.Err() != nil {
		emit(agent.Event{Kind: agent.Error, Text: "stopped"})
		return
	}
	emit(agent.Event{Kind: agent.Done, SessionID: "s-1"})
}

func TestApprovalAskedInChat(t *testing.T) {
	run := askRunner{reqs: make(chan agent.Request, 4), answers: make(chan agent.Approval, 4)}
	a, h := newTestApp(run)
	ch := a.cur()
	ch.input = "jalankan e2e"
	a.send()
	if r := <-run.reqs; r.Approve == nil {
		t.Fatal("claude turn without an approver")
	}
	for ch.pending == nil {
		h.next(t)
	}
	tt := ui.NewTester(a.view, 1120, 760)
	if !tt.HasText("Claude Code minta izin · Bash") || !tt.HasText("npm run e2e") || ch.status != "Menunggu izin: Bash" {
		t.Fatalf("card: %v", tt.Texts())
	}
	if err := tt.Click("Izinkan terus di chat ini"); err != nil {
		t.Fatal(err)
	}
	if ans := <-run.answers; !ans.Allow || !ans.Always {
		t.Fatalf("answer %+v", ans)
	}
	h.drain(t, ch)
	if len(ch.allowRules) != 1 || a.savedOf(ch).AllowRules[0] != "Bash(npm run e2e)" {
		t.Fatalf("rule not kept: %v", ch.allowRules)
	}

	// The next turn runs with the kept rule; Stop denies the open prompt.
	ch.input = "lagi"
	a.send()
	if r := <-run.reqs; len(r.AllowedTools) != 1 || r.AllowedTools[0] != "Bash(npm run e2e)" {
		t.Fatalf("allowed %v", r.AllowedTools)
	}
	for ch.pending == nil {
		h.next(t)
	}
	a.stop()
	if ans := <-run.answers; ans.Allow {
		t.Fatal("stop allowed the pending prompt")
	}
	if ch.pending != nil || ch.busy {
		t.Fatal("pending prompt left after stop")
	}
}
