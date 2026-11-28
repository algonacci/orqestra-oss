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

// A fake claude that speaks the host-prompt protocol: it reads the prompt
// from stdin, asks for one Bash command, records the answer, finishes, and
// records that stdin reached EOF.
func askingCLI(t *testing.T) (bin, dir string) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir = t.TempDir()
	script := `#!/bin/sh
printf '%s\n' "$@" > '` + dir + `/args'
read first; printf '%s' "$first" > '` + dir + `/prompt'
echo '{"type":"system","subtype":"init","session_id":"s-9"}'
echo '{"type":"control_request","request_id":"r1","request":{"subtype":"can_use_tool","tool_name":"Bash","input":{"command":"npm run e2e","description":"run e2e"},"decision_reason":"This command requires approval","permission_suggestions":[{"type":"addRules","rules":[{"toolName":"Bash","ruleContent":"npm run e2e"}],"behavior":"allow","destination":"localSettings"}]}}'
read resp; printf '%s' "$resp" > '` + dir + `/resp'
echo '{"type":"result","subtype":"success","session_id":"s-9","result":"ok","usage":{}}'
if ! read more; then echo eof > '` + dir + `/eof'; fi
`
	bin = filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin, dir
}

func TestClaudeAsksOwner(t *testing.T) {
	bin, dir := askingCLI(t)
	var asked ApprovalRequest
	got := collect(Claude{Bin: bin}, context.Background(), Request{Prompt: "jalankan e2e", Dir: dir, Permissions: &Permissions{},
		Approve: func(_ context.Context, r ApprovalRequest) Approval {
			asked = r
			return Approval{Allow: true, Always: true}
		}})
	if last := got[len(got)-1]; last.Kind != Done || last.SessionID != "s-9" {
		t.Fatalf("last %+v", last)
	}
	if asked.Tool != "Bash" || asked.Summary != "npm run e2e" || asked.Reason == "" || len(asked.Rules) != 1 || asked.Rules[0] != "Bash(npm run e2e)" {
		t.Fatalf("asked %+v", asked)
	}
	read := func(name string) string { b, _ := os.ReadFile(filepath.Join(dir, name)); return string(b) }
	if !strings.Contains(read("prompt"), `"content":"jalankan e2e"`) {
		t.Fatalf("prompt on stdin %q", read("prompt"))
	}
	resp := read("resp")
	if !strings.Contains(resp, `"behavior":"allow"`) || !strings.Contains(resp, `"request_id":"r1"`) ||
		!strings.Contains(resp, `"destination":"session"`) || strings.Contains(resp, "localSettings") {
		t.Fatalf("response %q", resp)
	}
	args := read("args")
	if !strings.Contains(args, "--permission-prompt-tool\nstdio\n") || strings.Contains(args, "jalankan e2e") {
		t.Fatalf("args %q", args)
	}
	if read("eof") == "" {
		t.Fatal("stdin not closed after the result")
	}
}

func TestClaudeDeniedByOwnerOrStop(t *testing.T) {
	bin, dir := askingCLI(t)
	collect(Claude{Bin: bin}, context.Background(), Request{Prompt: "x", Dir: dir, Permissions: &Permissions{},
		Approve: func(context.Context, ApprovalRequest) Approval { return Approval{} }})
	if b, _ := os.ReadFile(filepath.Join(dir, "resp")); !strings.Contains(string(b), `"behavior":"deny"`) {
		t.Fatalf("deny %q", b)
	}
	// Stop while the owner has not answered: the prompt is denied and the run ends.
	bin, dir = askingCLI(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan []Event)
	go func() {
		done <- collect(Claude{Bin: bin}, ctx, Request{Prompt: "x", Dir: dir, Permissions: &Permissions{},
			Approve: func(ctx context.Context, _ ApprovalRequest) Approval {
				cancel()
				<-ctx.Done()
				return Approval{Allow: true}
			}})
	}()
	select {
	case got := <-done:
		if last := got[len(got)-1]; last.Kind != Error {
			t.Fatalf("stopped run ended %+v", last)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("stop while asking hung")
	}
}
