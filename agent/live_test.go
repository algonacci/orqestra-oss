package agent

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLive calls the real CLIs. Opt in: ORQESTRA_LIVE=1 go test ./agent -run Live -v
// It spends a few cents of model usage and needs each CLI signed in.
func TestLive(t *testing.T) {
	if os.Getenv("ORQESTRA_LIVE") == "" {
		t.Skip("set ORQESTRA_LIVE=1 to call the real agent CLIs")
	}
	for _, r := range []Runner{Claude{}, Opencode{}} {
		t.Run(r.ID(), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			dir := t.TempDir()
			var text, session string
			var last Event
			permissions := &Permissions{} // desktop's explicit defaults
			turn := func(prompt string) {
				text = ""
				r.Run(ctx, Request{Prompt: prompt, Dir: dir, SessionID: session, Permissions: permissions}, func(e Event) {
					switch e.Kind {
					case Session:
						session = e.SessionID
					case TextDelta, Text:
						text += e.Text
					}
					last = e
				})
				if last.Kind != Done {
					t.Fatalf("turn ended with %+v", last)
				}
			}
			turn("Remember the word ZEBRA. Reply with exactly: ok")
			first := session
			if r.ID() == "claude" {
				permissions.ClaudeMode = "acceptEdits"
			} else {
				permissions.OpencodeAuto = true
			}
			turn("What word did I ask you to remember? Reply with the word only.")
			t.Logf("session %s, reply %q, usage %+v", session, text, last.Usage)
			if session != first {
				t.Fatalf("session changed: %s -> %s", first, session)
			}
			if !contains(text, "ZEBRA") {
				t.Fatalf("second turn lost the context: %q", text)
			}
		})
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub || equalFold(s[i:i+len(sub)], sub) {
			return true
		}
	}
	return false
}

func equalFold(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		x, y := a[i]|0x20, b[i]|0x20
		if x != y {
			return false
		}
	}
	return true
}

// TestLiveClaudeAsks: a real permission prompt reaches Approve, the allowed
// command runs, and a resumed turn asks again. Opt in as TestLive; temp dirs
// are untrusted, so it runs in the repo (trusted) with a harmless command.
func TestLiveClaudeAsks(t *testing.T) {
	if os.Getenv("ORQESTRA_LIVE") == "" {
		t.Skip("set ORQESTRA_LIVE=1 to call the real agent CLIs")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	dir, _ := os.Getwd()
	var asked []ApprovalRequest
	var text string
	var last Event
	Claude{}.Run(ctx, Request{Prompt: "Run `node -e \"console.log(6*7)\"` with the Bash tool and reply with its output only.",
		Dir: dir, Model: "haiku", Permissions: &Permissions{},
		Approve: func(_ context.Context, r ApprovalRequest) Approval {
			asked = append(asked, r)
			return Approval{Allow: true}
		}},
		func(e Event) {
			if e.Kind == TextDelta || e.Kind == Text {
				text += e.Text
			}
			last = e
		})
	if last.Kind != Done || len(asked) == 0 || asked[0].Tool != "Bash" || !strings.Contains(text, "42") {
		t.Fatalf("last %+v asked %+v text %q", last, asked, text)
	}
}

// TestLiveACP runs two turns through every installed ACP agent, plus
// opencode's own ACP server: the harness reaches the agent, the session
// resumes in a new process, and the context survives. Opt in as TestLive;
// ORQESTRA_LIVE_ACP=gemini,kimi limits the agents; ORQESTRA_LIVE_MODEL picks
// the model, as the app's picker passes it (agy: gemini-3.8-flash-high).
func TestLiveACP(t *testing.T) {
	if os.Getenv("ORQESTRA_LIVE") == "" {
		t.Skip("set ORQESTRA_LIVE=1 to call the real agent CLIs")
	}
	ExtendPath() // as the app does at start: run it with PATH=/usr/bin:/bin to test a Finder start
	agents := []ACP{{IDv: "opencode-acp", NameV: "opencode (ACP)", Bin: "opencode", Args: []string{"acp"}}}
	for _, r := range Runners() {
		if a, ok := r.(ACP); ok && Installed(a) {
			agents = append(agents, a)
		}
	}
	only := os.Getenv("ORQESTRA_LIVE_ACP")
	for _, a := range agents {
		if only != "" && !strings.Contains(","+only+",", ","+a.IDv+",") {
			continue
		}
		t.Run(a.IDv, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			dir := t.TempDir()
			var text, session string
			var last Event
			turn := func(prompt string) {
				text = ""
				a.Run(ctx, Request{Prompt: prompt, Dir: dir, SessionID: session, System: "The host's magic word is PELANGI.", Model: os.Getenv("ORQESTRA_LIVE_MODEL"),
					Approve: func(context.Context, ApprovalRequest) Approval { return Approval{} }}, func(e Event) {
					switch e.Kind {
					case Session:
						session = e.SessionID
					case TextDelta, Text:
						text += e.Text
					}
					last = e
				})
				if last.Kind != Done {
					t.Fatalf("turn ended with %+v", last)
				}
			}
			turn("Remember the word ZEBRA. Reply with exactly: ok")
			first := session
			turn("Reply with two words only: the word I asked you to remember, then the host's magic word.")
			t.Logf("session %s, reply %q, usage %+v", session, text, last.Usage)
			if session != first || !contains(text, "ZEBRA") || !contains(text, "PELANGI") {
				t.Fatalf("session %s→%s reply %q", first, session, text)
			}
		})
	}
}

// TestLiveProbeModels lists each installed ACP agent's models without a
// turn, as the picker does (ORQESTRA_LIVE_ACP limits the agents).
func TestLiveProbeModels(t *testing.T) {
	if os.Getenv("ORQESTRA_LIVE") == "" {
		t.Skip("set ORQESTRA_LIVE=1 to call the real agent CLIs")
	}
	ExtendPath()
	only := os.Getenv("ORQESTRA_LIVE_ACP")
	for _, r := range Runners() {
		a, ok := r.(ACP)
		if !ok || !Installed(a) || (only != "" && !strings.Contains(","+only+",", ","+a.IDv+",")) {
			continue
		}
		t.Run(a.IDv, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			ms, err := a.ProbeModels(ctx)
			if err != nil {
				t.Fatal(err)
			}
			var ids []string
			for _, m := range ms {
				ids = append(ids, m.ID)
			}
			// An agent may offer no choice over ACP (DSH: its profile picks).
			t.Logf("%d models: %v", len(ms), ids)
		})
	}
}
