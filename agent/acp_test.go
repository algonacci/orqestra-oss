package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// The test binary is the fake ACP agent when ORQ_FAKE_ACP names a
// scenario: it answers on stdin/stdout like `kimi acp`, with the message
// shapes recorded from opencode 2.0.22 on 28 Nov.
func TestACPHelperAgent(t *testing.T) {
	scenario := os.Getenv("ORQ_FAKE_ACP")
	if scenario == "" {
		t.Skip("helper process")
	}
	fakeACPAgent(scenario)
	os.Exit(0)
}

func fakeACPAgent(scenario string) {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 1<<20), 16<<20)
	out := json.NewEncoder(os.Stdout)
	send := func(v map[string]any) { v["jsonrpc"] = "2.0"; _ = out.Encode(v) }
	update := func(u map[string]any) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1", "update": u}})
	}
	chunk := func(s string) {
		update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]any{"type": "text", "text": s}})
	}
	next := func() map[string]any {
		if !in.Scan() {
			os.Exit(0)
		}
		var m map[string]any
		_ = json.Unmarshal(in.Bytes(), &m)
		return m
	}
	model, authed := "", ""
	for {
		m := next()
		id, method := m["id"], m["method"]
		params, _ := m["params"].(map[string]any)
		switch method {
		case "initialize":
			send(map[string]any{"id": id, "result": map[string]any{"protocolVersion": 1,
				"agentCapabilities": map[string]any{"loadSession": scenario != "noload" && scenario != "resume", "promptCapabilities": map[string]any{"image": true},
					"sessionCapabilities": map[string]any{"resume": resumeCap(scenario)}},
				"authMethods": []any{map[string]any{"id": "login", "name": "Login"}}}})
		case "authenticate":
			authed = params["methodId"].(string)
			send(map[string]any{"id": id, "result": map[string]any{}})
		case "session/new":
			if scenario == "needauth" && authed != "fake_login" {
				send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "Authentication required"}})
				continue
			}
			if scenario == "noauth" {
				send(map[string]any{"id": id, "error": map[string]any{"code": -32000, "message": "API key is missing or not configured."}})
				continue
			}
			send(map[string]any{"id": id, "result": map[string]any{"sessionId": "s1",
				"models": map[string]any{"availableModels": []any{map[string]any{"modelId": "fast", "name": "Fast"}}, "currentModelId": "fast"}}})
		case "session/resume": // continues without replaying, unlike session/load
			if scenario != "resume" {
				send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "unexpected session/resume"}})
				continue
			}
			send(map[string]any{"id": id, "result": map[string]any{}})
		case "session/load":
			chunk("OLD HISTORY")
			send(map[string]any{"id": id, "result": map[string]any{}})
		case "session/set_model":
			model = params["modelId"].(string)
			send(map[string]any{"id": id, "result": map[string]any{}})
		case "session/prompt":
			blocks := params["prompt"].([]any)
			text := blocks[0].(map[string]any)["text"].(string)
			switch scenario {
			case "empty":
				send(map[string]any{"id": id, "result": map[string]any{"stopReason": "end_turn"}})
				continue
			case "titled":
				chunk("All set.")
				send(map[string]any{"id": id, "result": map[string]any{"stopReason": "end_turn"}})
				time.Sleep(50 * time.Millisecond)
				update(map[string]any{"sessionUpdate": "session_info_update", "title": "  Rapikan absensi  "})
				continue
			case "extension", "ask", "plan": // blocking requests: unknown, Cursor's question, Cursor's plan
				method, params := "vendor/blocking_thing", map[string]any{}
				switch scenario {
				case "ask":
					method, params = "cursor/ask_question", map[string]any{"toolCallId": "c9", "title": "Need input", "questions": []any{
						map[string]any{"id": "q1", "prompt": "Mode?", "options": []any{map[string]any{"id": "agent", "label": "Agent"}, map[string]any{"id": "plan", "label": "Plan"}}},
						map[string]any{"id": "q2", "prompt": "Files?", "allowMultiple": true, "options": []any{map[string]any{"id": "a", "label": "A"}, map[string]any{"id": "b", "label": "B"}}}}}
				case "plan":
					method, params = "cursor/create_plan", map[string]any{"toolCallId": "c9", "name": "Refactor", "overview": "Short", "plan": "1. Do it",
						"todos": []any{map[string]any{"id": "t1", "content": "Do it", "status": "pending"}}}
				}
				send(map[string]any{"id": 901, "method": method, "params": params})
				var reply map[string]any
				for reply == nil {
					if r := next(); r["method"] == nil && fmt.Sprint(r["id"]) == "901" {
						reply = r
					}
				}
				b, _ := json.Marshal(reply["result"])
				chunk(fmt.Sprintf("reply-error=%v result=%s", reply["error"] != nil, b))
				send(map[string]any{"id": id, "result": map[string]any{"stopReason": "end_turn"}})
				continue
			case "cancel":
				chunk("working")
				for next()["method"] != "session/cancel" {
				}
				send(map[string]any{"id": id, "result": map[string]any{"stopReason": "cancelled"}})
				continue
			}
			chunk(fmt.Sprintf("host=%v model=%s images=%d ", strings.HasPrefix(text, "<host-instructions>"), model, len(blocks)-1))
			update(map[string]any{"sessionUpdate": "tool_call", "toolCallId": "c1", "title": "shell", "kind": "execute", "status": "pending", "rawInput": map[string]any{}})
			send(map[string]any{"id": 900, "method": "session/request_permission", "params": map[string]any{"sessionId": "s1",
				"toolCall": map[string]any{"toolCallId": "c1", "title": "rm -rf build", "rawInput": map[string]any{"command": "rm -rf build"}},
				"options": []any{
					map[string]any{"optionId": "yes", "kind": "allow_once", "name": "Allow"},
					map[string]any{"optionId": "always", "kind": "allow_always", "name": "Always"},
					map[string]any{"optionId": "no", "kind": "reject_once", "name": "Reject"},
				}}})
			var answer map[string]any
			for answer == nil {
				r := next()
				if r["method"] == nil && fmt.Sprint(r["id"]) == "900" {
					answer = r
				}
			}
			opt := answer["result"].(map[string]any)["outcome"].(map[string]any)["optionId"]
			update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "in_progress", "title": "rm -rf build", "rawInput": map[string]any{"command": "rm -rf build"}})
			update(map[string]any{"sessionUpdate": "tool_call_update", "toolCallId": "c1", "status": "failed", "content": []any{map[string]any{"type": "content", "content": map[string]any{"type": "text", "text": "denied"}}}})
			chunk(fmt.Sprintf("perm=%v", opt))
			send(map[string]any{"id": id, "result": map[string]any{"stopReason": "end_turn",
				"usage": map[string]any{"inputTokens": 100, "outputTokens": 7, "cachedReadTokens": 50}}})
		case "session/cancel":
		default:
			if id != nil {
				send(map[string]any{"id": id, "error": map[string]any{"code": -32601, "message": "nope"}})
			}
		}
	}
}

func fakeACP(t *testing.T, scenario string) ACP {
	t.Helper()
	t.Setenv("ORQ_FAKE_ACP", scenario)
	return ACP{IDv: "fake", NameV: "Fake", Bin: os.Args[0], Args: []string{"-test.run=^TestACPHelperAgent$"}, Login: "fake login"}
}

func runACP(t *testing.T, a ACP, ctx context.Context, req Request) ([]Event, string) {
	t.Helper()
	if req.Dir == "" {
		req.Dir = t.TempDir()
	}
	var events []Event
	a.Run(ctx, req, func(e Event) { events = append(events, e) })
	var text strings.Builder
	for _, e := range events {
		if e.Kind == TextDelta {
			text.WriteString(e.Text)
		}
	}
	return events, text.String()
}

func TestACPTurnWithApproval(t *testing.T) {
	a := fakeACP(t, "ok")
	var asked ApprovalRequest
	events, text := runACP(t, a, context.Background(), Request{Prompt: "hapus build", System: "HARNESS", Model: "fast",
		Approve: func(_ context.Context, r ApprovalRequest) Approval {
			asked = r
			return Approval{Allow: true, Always: true}
		}})
	if events[0].Kind != Session || events[0].SessionID != "s1" {
		t.Fatalf("first event %+v", events[0])
	}
	if text != "host=true model=fast images=0 perm=always" {
		t.Fatalf("text %q", text)
	}
	if asked.Tool != "Bash" || asked.Summary != "rm -rf build" {
		t.Fatalf("approval %+v", asked)
	}
	var tools []string
	for _, e := range events {
		if e.Kind == Tool {
			tools = append(tools, e.Tool+": "+e.Text)
		}
	}
	if strings.Join(tools, " | ") != "Bash: rm -rf build | Bash: error: denied" {
		t.Fatalf("tools %q", tools)
	}
	last := events[len(events)-1]
	if last.Kind != Done || last.SessionID != "s1" || last.Usage != (Usage{Input: 100, Output: 7, CacheRead: 50}) {
		t.Fatalf("last %+v", last)
	}
	if m, _ := a.Models(context.Background()); len(m) != 2 || m[1].ID != "fast" {
		t.Fatalf("models after a turn %+v", m)
	}
}

// Without an approver the prompt is refused and reported as Denied.
func TestACPHeadlessDenies(t *testing.T) {
	events, text := runACP(t, fakeACP(t, "ok"), context.Background(), Request{Prompt: "x"})
	if !strings.HasSuffix(text, "perm=no") {
		t.Fatalf("text %q", text)
	}
	denied := false
	for _, e := range events {
		denied = denied || (e.Kind == Denied && e.Text == "rm -rf build")
	}
	if !denied {
		t.Fatalf("no Denied event: %+v", events)
	}
}

// A resumed session drops the replayed history and gets no harness again.
func TestACPResumeDropsReplay(t *testing.T) {
	events, text := runACP(t, fakeACP(t, "ok"), context.Background(), Request{Prompt: "lanjut", SessionID: "s1", System: "HARNESS"})
	if strings.Contains(text, "OLD HISTORY") || !strings.HasPrefix(text, "host=false") {
		t.Fatalf("text %q", text)
	}
	if events[0].Kind == Session {
		t.Fatal("a resumed session announced itself as new")
	}
	// Without loadSession, session/resume continues the session (DSH).
	ev, text := runACP(t, fakeACP(t, "resume"), context.Background(), Request{Prompt: "lanjut", SessionID: "s1", System: "HARNESS"})
	if last := ev[len(ev)-1]; last.Kind != Done || !strings.HasPrefix(text, "host=false") {
		t.Fatalf("resume %+v text %q", last, text)
	}
	ev, _ = runACP(t, fakeACP(t, "noload"), context.Background(), Request{Prompt: "x", SessionID: "s1"})
	if last := ev[len(ev)-1]; last.Kind != Error || !strings.Contains(last.Text, "cannot resume sessions") {
		t.Fatalf("noload %+v", last)
	}
}

func TestACPFailures(t *testing.T) {
	ev, _ := runACP(t, fakeACP(t, "noauth"), context.Background(), Request{Prompt: "x"})
	if last := ev[len(ev)-1]; last.Kind != Error || !strings.Contains(last.Text, "not signed in") || !strings.Contains(last.Text, "fake login") {
		t.Fatalf("noauth %+v", last)
	}
	ev, _ = runACP(t, fakeACP(t, "empty"), context.Background(), Request{Prompt: "x"})
	if last := ev[len(ev)-1]; last.Kind != Error || !strings.Contains(last.Text, "without an answer") {
		t.Fatalf("empty %+v", last)
	}
	missing := ACP{IDv: "x", NameV: "X", Bin: "orq-no-such-agent"}
	ev, _ = runACP(t, missing, context.Background(), Request{Prompt: "x"})
	if len(ev) != 1 || ev[0].Kind != Error {
		t.Fatalf("missing %+v", ev)
	}
	if Installed(missing) {
		t.Fatal("missing agent reported installed")
	}
}

// Stop sends session/cancel and the turn ends as stopped, not as an error
// from a killed process.
func TestACPCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	a := fakeACP(t, "cancel")
	done := make(chan []Event)
	go func() {
		var events []Event
		a.Run(ctx, Request{Prompt: "x", Dir: t.TempDir()}, func(e Event) {
			events = append(events, e)
			if e.Kind == TextDelta {
				cancel()
			}
		})
		done <- events
	}()
	select {
	case ev := <-done:
		if last := ev[len(ev)-1]; last.Kind != Error || last.Text != "stopped" {
			t.Fatalf("last %+v", last)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("cancel did not end the turn")
	}
}

func TestRunnersHaveUniqueIDs(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Runners() {
		if seen[r.ID()] {
			t.Fatalf("duplicate %s", r.ID())
		}
		seen[r.ID()] = true
	}
	if r, ok := ByID(Runners(), "omp"); !ok || r.Name() != "oh-my-pi" {
		t.Fatalf("omp %v %v", r, ok)
	}
}

// resumeCap advertises session/resume only in the "resume" scenario.
func resumeCap(scenario string) any {
	if scenario == "resume" {
		return map[string]any{}
	}
	return nil
}

// An agent installed under another name (Cursor: agent rather than
// cursor-agent) is found by that name.
func TestACPAltBinary(t *testing.T) {
	dir := t.TempDir()
	name := "orq-alt-agent"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	alt := filepath.Join(dir, name)
	if err := os.WriteFile(alt, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	a := ACP{IDv: "x", NameV: "X", Bin: "orq-no-such-agent", AltBins: []string{"orq-alt-agent"}}
	if a.Binary() != "orq-alt-agent" || !Installed(a) || BinaryPath(a) != alt {
		t.Fatalf("binary %q installed %v path %q", a.Binary(), Installed(a), BinaryPath(a))
	}
	if b := (ACP{Bin: "orq-no-such-agent"}).Binary(); b != "orq-no-such-agent" {
		t.Fatalf("missing binary %q", b)
	}
}

// A blocking extension request the client does not know is answered with
// an error, so the agent goes on instead of waiting forever.
func TestACPUnknownRequestAnswered(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ev, text := runACP(t, fakeACP(t, "extension"), ctx, Request{Prompt: "x"})
	if last := ev[len(ev)-1]; last.Kind != Done || !strings.HasPrefix(text, "reply-error=true") {
		t.Fatalf("last %+v text %q", last, text)
	}
}

// A model chosen on a resumed session reaches the agent: session/load's
// answer is read like session/new's (agy failed here on its second turn).
func TestACPModelOnResumedSession(t *testing.T) {
	_, text := runACP(t, fakeACP(t, "ok"), context.Background(), Request{Prompt: "lanjut", SessionID: "s1", Model: "fast"})
	if !strings.Contains(text, "model=fast") {
		t.Fatalf("text %q", text)
	}
}

// Cursor's cursor/ask_question reaches Request.Ask and its answer goes back
// in the documented shape (cursor.com/docs/cli/acp); headless, it is
// skipped rather than left unanswered.
func TestACPCursorQuestion(t *testing.T) {
	var got Ask
	req := Request{Prompt: "x", Ask: func(_ context.Context, q Ask) AskAnswer {
		got = q
		return AskAnswer{Answered: true, Selected: map[string][]string{"q1": {"plan"}, "q2": {"a", "b"}}}
	}}
	_, text := runACP(t, fakeACP(t, "ask"), context.Background(), req)
	if got.Plan || got.Title != "Need input" || len(got.Questions) != 2 || !got.Questions[1].Multiple || got.Questions[0].Options[1].Label != "Plan" {
		t.Fatalf("question %+v", got)
	}
	want := `{"outcome":{"answers":[{"questionId":"q1","selectedOptionIds":["plan"]},{"questionId":"q2","selectedOptionIds":["a","b"]}],"outcome":"answered"}}`
	if !strings.Contains(text, "reply-error=false result="+want) {
		t.Fatalf("reply %q", text)
	}
	_, text = runACP(t, fakeACP(t, "ask"), context.Background(), Request{Prompt: "x"})
	if !strings.Contains(text, `"outcome":"skipped"`) {
		t.Fatalf("headless %q", text)
	}
}

// Cursor's cursor/create_plan: accepted or rejected with a reason.
func TestACPCursorPlan(t *testing.T) {
	var got Ask
	answer := AskAnswer{Answered: true}
	req := Request{Prompt: "x", Ask: func(_ context.Context, q Ask) AskAnswer { got = q; return answer }}
	_, text := runACP(t, fakeACP(t, "plan"), context.Background(), req)
	if !got.Plan || got.Title != "Refactor" || got.Body != "1. Do it" || len(got.Todos) != 1 || !strings.Contains(text, `{"outcome":{"outcome":"accepted"}}`) {
		t.Fatalf("plan %+v reply %q", got, text)
	}
	answer = AskAnswer{Reason: "too big"}
	_, text = runACP(t, fakeACP(t, "plan"), context.Background(), req)
	if !strings.Contains(text, `{"outcome":{"outcome":"rejected","reason":"too big"}}`) {
		t.Fatalf("reject %q", text)
	}
}

// An agent that wants authenticate after initialize (Cursor: cursor_login)
// gets it before session/new.
func TestACPAuthenticate(t *testing.T) {
	a := fakeACP(t, "needauth")
	if ev, _ := runACP(t, a, context.Background(), Request{Prompt: "x"}); ev[len(ev)-1].Kind != Error {
		t.Fatal("the fake accepted a session without authenticate")
	}
	a.AuthMethod = "fake_login"
	if ev, _ := runACP(t, a, context.Background(), Request{Prompt: "x"}); ev[len(ev)-1].Kind != Done {
		t.Fatalf("authenticated: %+v", ev[len(ev)-1])
	}
}

// Bin folders that exist go to the end of PATH, once; the shell's own
// order stays in front.
func TestExtendedPath(t *testing.T) {
	exists := func(d string) bool { return d != "/nix/var/nix/profiles/default/bin" }
	got := extendedPath(strings.Join([]string{"/usr/bin", "/opt/homebrew/bin"}, string(os.PathListSeparator)), "/home/u", "u", exists)
	parts := filepath.SplitList(got)
	if parts[0] != "/usr/bin" || parts[1] != "/opt/homebrew/bin" || strings.Count(got, "/opt/homebrew/bin") != 1 || strings.Contains(got, "/nix/var") {
		t.Fatalf("path %s", got)
	}
	if !strings.Contains(got, filepath.Join("/home/u", ".local/bin")) || !strings.Contains(got, "/etc/profiles/per-user/u/bin") {
		t.Fatalf("missing per-user dirs: %s", got)
	}
}

// ProbeModels reads an agent's models from a session opened only for that,
// before any turn, and Models remembers them.
func TestACPProbeModels(t *testing.T) {
	a := fakeACP(t, "ok")
	a.IDv = "probe-fake"
	if ms, _ := a.Models(context.Background()); len(ms) != 1 {
		t.Fatalf("before probing: %v", ms)
	}
	ms, err := a.ProbeModels(context.Background())
	if err != nil || len(ms) != 2 || ms[1].ID != "fast" {
		t.Fatalf("probe: %v %v", ms, err)
	}
	if again, _ := a.Models(context.Background()); len(again) != 2 {
		t.Fatalf("not remembered: %v", again)
	}
}

func TestACPSessionTitleBeforeDone(t *testing.T) {
	runner := fakeACP(t, "titled")
	runner.Titles = true
	events, _ := runACP(t, runner, context.Background(), Request{Prompt: "check attendance"})
	if len(events) < 2 || events[len(events)-2].Kind != Title ||
		events[len(events)-2].Text != "Rapikan absensi" || events[len(events)-1].Kind != Done {
		t.Fatalf("expected background title before terminal event, got %+v", events)
	}
}
