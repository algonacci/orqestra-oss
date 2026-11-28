package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// fakeFollowCLI behaves like Claude 2.1.330 observed on 24 Nov: it reads the
// first message, reports a tool call, reads the follow-up, then answers with
// one result (merged) or two (a further turn), and exits at EOF.
func fakeFollowCLI(t *testing.T, twoResults bool) (bin, dir string) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir = t.TempDir()
	results := `echo '{"type":"result","subtype":"success","session_id":"s-1","total_cost_usd":0.01,"usage":{"input_tokens":10,"output_tokens":5}}'`
	if twoResults {
		results = `echo '{"type":"result","subtype":"success","session_id":"s-1","total_cost_usd":0.01,"usage":{"input_tokens":10,"output_tokens":5}}'
echo '{"type":"result","subtype":"success","session_id":"s-1","total_cost_usd":0.03,"usage":{"input_tokens":20,"output_tokens":7}}'`
	}
	script := `#!/bin/sh
read first
echo '{"type":"system","subtype":"init","session_id":"s-1"}'
echo '{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":"sleep 2"}}]}}'
read second; printf '%s' "$second" > '` + dir + `/second'
echo '{"type":"assistant","message":{"content":[{"type":"text","text":"SELESAI PISANG"}]}}'
` + results + `
while read more; do :; done
echo eof > '` + dir + `/eof'
`
	bin = filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, dir
}

func runWithFollowup(t *testing.T, bin, dir string) ([]Event, bool) {
	t.Helper()
	follow := make(chan Followup, 1)
	delivered := make(chan bool, 1)
	var events []Event
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	sent := false
	Claude{Bin: bin}.Run(ctx, Request{Dir: dir, Prompt: "jalankan", Followups: follow,
		Approve: func(context.Context, ApprovalRequest) Approval { return Approval{Allow: true} }}, func(e Event) {
		events = append(events, e)
		if e.Kind == Tool && !sent {
			sent = true
			follow <- Followup{Text: "sebut PISANG", Delivered: delivered}
		}
	})
	select {
	case ok := <-delivered:
		return events, ok
	case <-time.After(5 * time.Second):
		t.Fatal("follow-up never answered")
	}
	return events, false
}

func TestFollowupMergedIntoTurn(t *testing.T) {
	bin, dir := fakeFollowCLI(t, false)
	events, ok := runWithFollowup(t, bin, dir)
	b, _ := os.ReadFile(filepath.Join(dir, "second"))
	if !ok || !strings.Contains(string(b), "sebut PISANG") {
		t.Fatalf("follow-up not written: %v %q", ok, b)
	}
	last := events[len(events)-1]
	dones := 0
	for _, e := range events {
		if e.Kind == Done || e.Kind == Error {
			dones++
		}
	}
	if dones != 1 || last.Kind != Done || last.Usage.Input != 10 {
		t.Fatalf("terminal events %d, last %+v", dones, last)
	}
}

// The follow-up that becomes a further turn: one Done at process exit, with
// both results' usage and the last (cumulative) cost.
func TestFollowupAsFurtherTurnEndsAtExit(t *testing.T) {
	bin, dir := fakeFollowCLI(t, true)
	events, ok := runWithFollowup(t, bin, dir)
	if !ok {
		t.Fatal("not delivered")
	}
	terminal := 0
	for _, e := range events {
		if e.Kind == Done || e.Kind == Error {
			terminal++
		}
	}
	last := events[len(events)-1]
	if terminal != 1 || last.Kind != Done || last.Usage.Input != 30 || last.Usage.Output != 12 || last.CostUSD != 0.03 || last.SessionID != "s-1" {
		t.Fatalf("terminal %d last %+v", terminal, last)
	}
	if _, err := os.Stat(filepath.Join(dir, "eof")); err != nil {
		t.Fatal("input never closed")
	}
}

// After the run, a follow-up cannot be delivered.
func TestFollowupAfterInputClosed(t *testing.T) {
	bin, dir := askingCLI(t)
	follow := make(chan Followup, 1)
	collect(Claude{Bin: bin}, context.Background(), Request{Dir: dir, Prompt: "x", Followups: follow,
		Approve: func(context.Context, ApprovalRequest) Approval { return Approval{Allow: true} }})
	delivered := make(chan bool, 1)
	follow <- Followup{Text: "terlambat", Delivered: delivered}
	select {
	case ok := <-delivered:
		t.Fatalf("answered after the run: %v", ok)
	case <-time.After(300 * time.Millisecond):
		// nobody reads it any more: the app drains the channel at turn end
	}
}
