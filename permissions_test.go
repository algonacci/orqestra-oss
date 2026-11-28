package main

import (
	"testing"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

func TestPermissionsStayPerChatAndSurviveRestart(t *testing.T) {
	reqs := make(chan agent.Request, 2)
	a, h := newTestApp(fakeRunner{name: "claude", reqs: reqs, events: turn("hello", "session")}, fakeRunner{name: "opencode"})
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Edit otomatis"); err != nil {
		t.Fatal(err)
	}
	first := a.cur()
	first.input = "work"
	a.send()
	// Cannot change a running turn, even by calling the action directly.
	a.setPermissions(first, agent.Permissions{})
	if first.permissions.ClaudeMode != "acceptEdits" {
		t.Fatal("running chat's permissions changed")
	}
	if req := <-reqs; req.Permissions == nil || req.Permissions.ClaudeMode != "acceptEdits" {
		t.Fatalf("permission not sent to runner: %+v", req)
	}
	h.drain(t, first)
	a.newChat()
	if a.cur().permissions != (agent.Permissions{}) {
		t.Fatal("new chat inherited elevated permissions")
	}
	a.setAgent(1)
	tt.Frame()
	if err := tt.Click("Auto"); err != nil {
		t.Fatal(err)
	}
	if !a.cur().permissions.OpencodeAuto || first.permissions.OpencodeAuto {
		t.Fatal("permissions leaked between chats")
	}
	b, _ := newTestApp(fakeRunner{name: "claude"}, fakeRunner{name: "opencode"})
	if err := b.restore(a.snapshot()); err != nil {
		t.Fatal(err)
	}
	if !b.cur().permissions.OpencodeAuto || b.chats[1].permissions.ClaudeMode != "acceptEdits" {
		t.Fatal("restart lost per-chat permissions")
	}
	b.setAgent(0) // empty chat switches in place, dropping other agent's mode
	if b.cur().permissions != (agent.Permissions{}) {
		t.Fatal("agent switch carried over permissions")
	}
	a.selectChat(1)
	a.setPermissions(first, agent.Permissions{})
	first.input = "manual again"
	a.send()
	if req := <-reqs; req.SessionID != "session" || req.Permissions.ClaudeMode != "" {
		t.Fatal("mode change failed to preserve session or reset permission")
	}
	h.drain(t, first)
}

func TestHistoryRejectsUnknownPermissionModes(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	s := a.snapshot()
	s.Chats[0].Permissions.ClaudeMode = "unexpected-mode"
	if err := a.restore(s); err == nil {
		t.Fatal("unknown mode silently enabled")
	}
	s.Chats[0].Permissions = agent.Permissions{}
	if err := a.restore(s); err != nil {
		t.Fatal("old archive without permissions must load with defaults:", err)
	}
}

// "Edit + perintah dev" sends the allowlist (the settings' own, when set) and
// only for that mode; the flag cannot ride on another mode.
func TestDevCommandsAllowlistPerTurn(t *testing.T) {
	reqs := make(chan agent.Request, 2)
	a, h := newTestApp(fakeRunner{name: "claude", events: []agent.Event{{Kind: agent.Done}}, reqs: reqs})
	ch := a.cur()
	a.setPermissions(ch, agent.Permissions{ClaudeMode: "acceptEdits", ClaudeCommands: true})
	a.prefs.ClaudeDevCommands = []string{"Bash(make test:*)"}
	ch.input = "tes"
	a.send()
	if r := <-reqs; len(r.AllowedTools) != 1 || r.AllowedTools[0] != "Bash(make test:*)" {
		t.Fatalf("allowlist %q", r.AllowedTools)
	}
	h.drain(t, ch)
	a.setPermissions(ch, agent.Permissions{ClaudeMode: "acceptEdits"})
	ch.input = "lagi"
	a.send()
	if r := <-reqs; r.AllowedTools != nil {
		t.Fatalf("allowlist without the mode: %q", r.AllowedTools)
	}
	h.drain(t, ch)
	if validPermissions("claude", agent.Permissions{ClaudeCommands: true}) || validPermissions("opencode", agent.Permissions{ClaudeCommands: true}) {
		t.Fatal("dev commands accepted without acceptEdits")
	}
	if !validPermissions("claude", agent.Permissions{ClaudeMode: "auto"}) {
		t.Fatal("auto rejected")
	}
}
