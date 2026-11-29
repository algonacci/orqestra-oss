package agent

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type failedReader struct{}

func (failedReader) Read([]byte) (int, error) { return 0, os.ErrClosed }

func TestScanReturnsReadFailureWithoutTerminalEvent(t *testing.T) {
	var got []Event
	finished, err := scan(failedReader{}, func(e Event) { got = append(got, e) }, (&opencodeParser{}).parse)
	if finished || !errors.Is(err, os.ErrClosed) || len(got) != 0 {
		t.Fatalf("scanner must let runLines resolve cancellation first: %v, %v, %+v", finished, err, got)
	}
}

// Lines below are trimmed copies of real output (claude 2.1.317, opencode
// v2.0.22, 23 Nov 2026), with paths and IDs shortened.
const claudeTurn = `{"type":"system","subtype":"init","cwd":"/tmp/p","session_id":"s-1","tools":["Read"]}
{"type":"stream_event","event":{"type":"message_start"}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"ha"}}}
{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"lo"}}}
{"type":"assistant","message":{"content":[{"type":"text","text":"halo"}]}}
{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Read","input":{"file_path":"/tmp/p/a.txt"}}]}}
{"type":"user","message":{"content":[{"type":"tool_result","content":"1\thello"}]}}
{"type":"rate_limit_event"}
{"type":"result","subtype":"success","is_error":false,"result":"halo","session_id":"s-1","total_cost_usd":0.15,"usage":{"input_tokens":2,"output_tokens":4,"cache_read_input_tokens":24631,"cache_creation_input_tokens":17888},"permission_denials":[{"tool_name":"Bash"}]}
`

const opencodeTurn = `{"type":"step_start","sessionID":"ses_1","part":{"type":"step-start"}}
{"type":"tool_use","sessionID":"ses_1","part":{"type":"tool","tool":"read","state":{"status":"completed","input":{"path":"a.txt"},"output":"1: hello"}}}
{"type":"step_finish","sessionID":"ses_1","part":{"type":"step-finish","cost":0,"tokens":{"input":16718,"output":12,"reasoning":171,"cache":{"read":1416,"write":0}}}}
{"type":"step_start","sessionID":"ses_1","part":{"type":"step-start"}}
{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"The file a.txt contains: hello"}}
`

func parseAll(t *testing.T, input string, parse func([]byte) ([]Event, bool)) []Event {
	t.Helper()
	var got []Event
	scan(strings.NewReader(input), func(e Event) { got = append(got, e) }, parse)
	return got
}

func TestClaudeParser(t *testing.T) {
	got := parseAll(t, claudeTurn, (&claudeParser{}).parse)
	kinds := []Kind{Session, TextDelta, TextDelta, Tool, Denied, Done}
	if len(got) != len(kinds) {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	for i, k := range kinds {
		if got[i].Kind != k {
			t.Fatalf("event %d = %+v, want kind %d", i, got[i], k)
		}
	}
	if got[0].SessionID != "s-1" || got[1].Text+got[2].Text != "halo" {
		t.Fatalf("session/text wrong: %+v", got)
	}
	if got[3].Tool != "Read" || !strings.Contains(got[3].Text, "a.txt") {
		t.Fatalf("tool wrong: %+v", got[3])
	}
	if got[4].Tool != "Bash" {
		t.Fatalf("denial wrong: %+v", got[4])
	}
	d := got[5]
	if d.SessionID != "s-1" || d.Usage.Output != 4 || d.Usage.CacheRead != 24631 || d.CostUSD != 0.15 {
		t.Fatalf("done wrong: %+v", d)
	}
}

// Without --include-partial-messages Claude sends only whole assistant text.
func TestClaudeParserWithoutDeltas(t *testing.T) {
	got := parseAll(t, `{"type":"assistant","message":{"content":[{"type":"text","text":"halo"}]}}`+"\n", (&claudeParser{}).parse)
	if len(got) != 1 || got[0].Kind != Text || got[0].Text != "halo" {
		t.Fatalf("got %+v", got)
	}
}

func TestClaudeParserError(t *testing.T) {
	got := parseAll(t, `{"type":"result","subtype":"error_max_turns","is_error":true,"session_id":"s-2"}`+"\n", (&claudeParser{}).parse)
	if len(got) != 1 || got[0].Kind != Error || got[0].Text != "error_max_turns" || got[0].SessionID != "s-2" {
		t.Fatalf("got %+v", got)
	}
}

func TestOpencodeParser(t *testing.T) {
	p := &opencodeParser{}
	var got []Event
	finished, err := scan(strings.NewReader(opencodeTurn), func(e Event) { got = append(got, p.finish(e)) }, p.parse)
	if err != nil {
		t.Fatal(err)
	}
	if finished {
		t.Fatal("opencode output has no terminal line; the exit ends the turn")
	}
	kinds := []Kind{Session, Tool, Text}
	if len(got) != len(kinds) {
		t.Fatalf("got %+v", got)
	}
	for i, k := range kinds {
		if got[i].Kind != k {
			t.Fatalf("event %d = %+v", i, got[i])
		}
	}
	if got[1].Tool != "read" || got[2].Text != "The file a.txt contains: hello" {
		t.Fatalf("got %+v", got)
	}
	done := p.finish(Event{Kind: Done})
	if done.SessionID != "ses_1" || done.Usage.Input != 16718 || done.Usage.CacheRead != 1416 {
		t.Fatalf("done %+v", done)
	}
}

func TestOpencodeParserError(t *testing.T) {
	got := parseAll(t, `{"type":"error","sessionID":"ses_9","error":{"name":"ProviderAuthError","data":{"message":"no key"}}}`+"\n", (&opencodeParser{}).parse)
	if len(got) != 2 || got[1].Kind != Error || got[1].Text != "no key" {
		t.Fatalf("got %+v", got)
	}
}

func TestOpencodeCurrentErrorFormat(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`{"type":"error","error":{"type":"provider.invalid-request","message":"model unavailable for this account","status":400}}`, "model unavailable for this account"},
		{`{"type":"error","error":{"name":"ProviderAuthError"}}`, "ProviderAuthError"},
		{`{"type":"error","error":{"type":"provider.unavailable"}}`, "provider.unavailable"},
		{`{"type":"error","error":{}}`, "opencode error"},
	} {
		got, done := (&opencodeParser{}).parse([]byte(tc.input))
		if !done || len(got) != 1 || got[0].Kind != Error || got[0].Text != tc.want {
			t.Fatalf("%s: %+v done=%v", tc.input, got, done)
		}
	}
}

// fakeCLI writes a script that prints the given output, so Run is tested
// end to end through a real child process without calling a model.
func fakeCLI(t *testing.T, output string, exit int, sleep bool) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	data := filepath.Join(dir, "out.jsonl")
	if err := os.WriteFile(data, []byte(output), 0o600); err != nil {
		t.Fatal(err)
	}
	body := "#!/bin/sh\ncat '" + data + "'\n"
	if sleep {
		body += "sleep 30\n"
	}
	body += "echo 'boom from stderr' >&2\nexit " + string(rune('0'+exit)) + "\n"
	bin := filepath.Join(dir, "fake")
	if err := os.WriteFile(bin, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

func collect(r Runner, ctx context.Context, req Request) []Event {
	var got []Event
	r.Run(ctx, req, func(e Event) { got = append(got, e) })
	return got
}

func TestRunClaudeEndToEnd(t *testing.T) {
	got := collect(Claude{Bin: fakeCLI(t, claudeTurn, 0, false)}, context.Background(), Request{Prompt: "hi", Dir: t.TempDir()})
	if last := got[len(got)-1]; last.Kind != Done || last.SessionID != "s-1" {
		t.Fatalf("last %+v", last)
	}
}

func TestRunOpencodeCleanExitIsDone(t *testing.T) {
	got := collect(Opencode{Bin: fakeCLI(t, opencodeTurn, 0, false)}, context.Background(), Request{Prompt: "hi", Dir: t.TempDir()})
	last := got[len(got)-1]
	if last.Kind != Done || last.SessionID != "ses_1" || last.Usage.Output != 12 {
		t.Fatalf("last %+v", last)
	}
}

func TestRunFailureUsesStderr(t *testing.T) {
	got := collect(Opencode{Bin: fakeCLI(t, "", 2, false)}, context.Background(), Request{Prompt: "hi", Dir: t.TempDir()})
	if len(got) != 1 || got[0].Kind != Error || got[0].Text != "boom from stderr" {
		t.Fatalf("got %+v", got)
	}
}

func TestRunMissingBinary(t *testing.T) {
	got := collect(Claude{Bin: filepath.Join(t.TempDir(), "nope")}, context.Background(), Request{Prompt: "hi", Dir: t.TempDir()})
	if len(got) != 1 || got[0].Kind != Error {
		t.Fatalf("got %+v", got)
	}
}

func TestRunCancelStopsChild(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	bin := fakeCLI(t, opencodeTurn, 0, true)
	done := make(chan []Event)
	go func() { done <- collect(Opencode{Bin: bin}, ctx, Request{Prompt: "hi", Dir: t.TempDir()}) }()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case got := <-done:
		if last := got[len(got)-1]; last.Kind != Error || last.Text != "stopped" {
			t.Fatalf("last %+v", last)
		}
	case <-time.After(8 * time.Second):
		t.Fatal("cancel did not stop the child process")
	}
}

func TestPerTurnPermissionArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "agent")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+argsFile+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name        string
		runner      Runner
		permissions *Permissions
		flag, value string
	}{
		{"claude runner default", Claude{Bin: bin, PermissionMode: "acceptEdits"}, nil, "--permission-mode", "acceptEdits"},
		{"claude manual overrides", Claude{Bin: bin, PermissionMode: "acceptEdits"}, &Permissions{}, "--permission-mode", "manual"},
		{"claude edit", Claude{Bin: bin}, &Permissions{ClaudeMode: "acceptEdits"}, "--permission-mode", "acceptEdits"},
		{"claude auto", Claude{Bin: bin}, &Permissions{ClaudeMode: "auto"}, "--permission-mode", "auto"},
		{"opencode runner auto", Opencode{Bin: bin, Auto: true}, nil, "--auto", ""},
		{"opencode auto", Opencode{Bin: bin}, &Permissions{OpencodeAuto: true}, "--auto", ""},
		{"opencode no auto overrides", Opencode{Bin: bin, Auto: true}, &Permissions{}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			collect(tc.runner, context.Background(), Request{Dir: dir, Prompt: "hello", SessionID: "s-1", Permissions: tc.permissions})
			b, err := os.ReadFile(argsFile)
			if err != nil {
				t.Fatal(err)
			}
			args := strings.Split(strings.TrimSpace(string(b)), "\n")
			found := false
			for i, arg := range args {
				if arg == tc.flag {
					found = true
					if tc.value != "" && (i+1 == len(args) || args[i+1] != tc.value) {
						t.Fatalf("wrong mode: %q", args)
					}
				}
				if tc.flag == "" && arg == "--auto" {
					t.Fatalf("auto leaked: %q", args)
				}
			}
			if tc.flag != "" && !found {
				t.Fatalf("missing flag: %q", args)
			}
		})
	}
}

func TestClaudeAllowedToolsArgument(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "agent")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+argsFile+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	collect(Claude{Bin: bin}, context.Background(), Request{Dir: dir, Prompt: "x", Permissions: &Permissions{ClaudeMode: "acceptEdits", ClaudeCommands: true},
		AllowedTools: []string{"Bash(go test:*)", "Bash(git diff:*)"}})
	b, _ := os.ReadFile(argsFile)
	if !strings.Contains(string(b), "--allowedTools\nBash(go test:*),Bash(git diff:*)\n") {
		t.Fatalf("args %q", b)
	}
	collect(Claude{Bin: bin}, context.Background(), Request{Dir: dir, Prompt: "x", Permissions: &Permissions{}})
	if b, _ := os.ReadFile(argsFile); strings.Contains(string(b), "--allowedTools") {
		t.Fatalf("allowlist without asking: %q", b)
	}
}

func TestOpencodeModelsRecentFirst(t *testing.T) {
	listing := "\ndeepseek/deepseek-flash\nacme/gpt-large\nacme/acme/glm-flash\nnot a model\nacme/gpt-large\n"
	state := `{"recent":[{"providerID":"acme","modelID":"acme/glm-flash"},{"providerID":"acme","modelID":"gone-model"},{"providerID":"acme","modelID":"gpt-large"}],"favorite":[]}`
	got := opencodeModels([]byte(listing), []byte(state))
	var ids []string
	for _, m := range got {
		ids = append(ids, m.ID)
	}
	want := ",acme/acme/glm-flash,acme/gpt-large,deepseek/deepseek-flash"
	if strings.Join(ids, ",") != want {
		t.Fatalf("ids %q, want %q", strings.Join(ids, ","), want)
	}
	if !got[1].Recent || got[3].Recent || got[0].Label == "" {
		t.Fatalf("flags %+v", got)
	}
	if m := opencodeModels([]byte(listing), nil); len(m) != 4 || m[1].ID != "deepseek/deepseek-flash" {
		t.Fatalf("without state %+v", m)
	}
}

func TestClaudeModelAliases(t *testing.T) {
	m, err := Claude{}.Models(context.Background())
	if err != nil || m[0].ID != "" || m[1].ID != "opus" {
		t.Fatalf("%+v %v", m, err)
	}
}

func TestOpencodeExportUsage(t *testing.T) {
	doc := `{"info":{"id":"ses_1","cost":0.25,"tokens":{"input":16663,"output":2,"reasoning":58,"cache":{"read":1416,"write":7}}},"messages":[]}`
	u, cost, ok := opencodeExportUsage([]byte(doc))
	if !ok || u != (Usage{Input: 16663, Output: 2, CacheRead: 1416, CacheWrite: 7}) || cost != 0.25 {
		t.Fatalf("got %+v %v %v", u, cost, ok)
	}
	for _, bad := range []string{`not json`, `{"info":{}}`, `{"messages":[]}`} {
		if _, _, ok := opencodeExportUsage([]byte(bad)); ok {
			t.Fatalf("%q parsed", bad)
		}
	}
}

// The run prints no step_finish (as opencode often does); the export of the
// session supplies the totals.
func TestRunOpencodeTakesUsageFromExport(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "opencode")
	script := `#!/bin/sh
if [ "$1" = "session" ] && [ "$2" = "export" ] && [ "$3" = "ses_1" ]; then
  echo '{"info":{"cost":0,"tokens":{"input":900,"output":3,"cache":{"read":40,"write":0}}}}'
  exit 0
fi
echo '{"type":"step_start","sessionID":"ses_1","part":{"type":"step-start"}}'
echo '{"type":"text","sessionID":"ses_1","part":{"type":"text","text":"ok"}}'
`
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	got := collect(Opencode{Bin: bin}, context.Background(), Request{Prompt: "hi", Dir: dir})
	last := got[len(got)-1]
	if last.Kind != Done || !last.Cumulative || last.Usage.Input != 900 || last.Usage.CacheRead != 40 {
		t.Fatalf("last %+v", last)
	}
}

// The host's instructions (Orqestra's harness) reach every agent: Claude
// and pi as --append-system-prompt on every turn, opencode before the
// prompt of a new session only (it keeps the session's history itself).
func TestSystemPromptReachesEveryAgent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	argsFile := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "agent")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+argsFile+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	args := func(r Runner, session string) string {
		collect(r, context.Background(), Request{Dir: dir, Prompt: "halo", SessionID: session, System: "PANEL-RULES", Permissions: &Permissions{}})
		b, err := os.ReadFile(argsFile)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	for _, r := range []Runner{Claude{Bin: bin}, Pi{Bin: bin}} {
		for _, session := range []string{"", "s-1"} {
			if got := args(r, session); !strings.Contains(got, "--append-system-prompt\nPANEL-RULES\n") {
				t.Fatalf("%s session %q: %q", r.ID(), session, got)
			}
		}
	}
	if got := args(Opencode{Bin: bin}, ""); !strings.Contains(got, "<host-instructions>\nPANEL-RULES\n</host-instructions>\n\nhalo") {
		t.Fatalf("opencode new session: %q", got)
	}
	if got := args(Opencode{Bin: bin}, "s-1"); strings.Contains(got, "PANEL-RULES") {
		t.Fatalf("opencode repeats the instructions in a resumed session: %q", got)
	}
}
