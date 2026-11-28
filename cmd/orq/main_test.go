package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/algonacci/orqestra-oss/agent"
)

type fake struct {
	events []agent.Event
	got    *agent.Request
}

func (fake) ID() string   { return "fake" }
func (fake) Name() string { return "Fake" }
func (f fake) Run(ctx context.Context, req agent.Request, emit func(agent.Event)) {
	*f.got = req
	for _, e := range f.events {
		emit(e)
	}
}

func factoryWith(f fake) func(string, runnerOptions) (agent.Runner, bool) {
	return func(id string, _ runnerOptions) (agent.Runner, bool) { return f, id == "fake" }
}

var okTurn = []agent.Event{
	{Kind: agent.Session, SessionID: "s-1"},
	{Kind: agent.TextDelta, Text: "ha"},
	{Kind: agent.TextDelta, Text: "lo"},
	{Kind: agent.Tool, Tool: "Read", Text: `{"file_path":"<a>.txt"}`},
	{Kind: agent.Done, SessionID: "s-1", Usage: agent.Usage{Input: 2, Output: 4, CacheRead: 9}, CostUSD: 0.1},
}

func TestRunJSONLIsAStableContract(t *testing.T) {
	var req agent.Request
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"run", "--agent", "fake", "--dir", t.TempDir(), "--session", "s-0", "say", "hi"},
		strings.NewReader(""), &out, &errb, factoryWith(fake{events: okTurn, got: &req}))
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if req.Prompt != "say hi" || req.SessionID != "s-0" {
		t.Fatalf("request %+v", req)
	}
	raw := out.String()
	var kinds []string
	var wires []agent.Wire
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		var w agent.Wire
		if err := json.Unmarshal(sc.Bytes(), &w); err != nil {
			t.Fatalf("not JSON: %q", sc.Text())
		}
		if w.V != agent.WireVersion || w.Agent != "fake" {
			t.Fatalf("envelope %+v", w)
		}
		kinds = append(kinds, w.Kind)
		wires = append(wires, w)
	}
	if got := strings.Join(kinds, ","); got != "session,text_delta,text_delta,tool,done" {
		t.Fatalf("kinds %s", got)
	}
	if !strings.Contains(raw, `"usage":{"input":2,"output":4,"cache_read":9,"cache_write":0}`) {
		t.Fatalf("usage keys changed: %s", raw)
	}
	if !strings.Contains(raw, `<a>.txt`) {
		t.Fatal("HTML escaping mangles tool input")
	}
	if wires[1].Usage != nil {
		t.Fatal("empty usage must be omitted")
	}
}

func TestRunPromptFromStdinAndTextFormat(t *testing.T) {
	var req agent.Request
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"run", "--agent", "fake", "--dir", t.TempDir(), "--format", "text"},
		strings.NewReader("  dari stdin \n"), &out, &errb, factoryWith(fake{events: okTurn, got: &req}))
	if code != 0 || req.Prompt != "dari stdin" {
		t.Fatalf("exit %d prompt %q", code, req.Prompt)
	}
	if out.String() != "halo\n" {
		t.Fatalf("stdout must be the reply only, got %q", out.String())
	}
	if !strings.Contains(errb.String(), "· Read") || !strings.Contains(errb.String(), "session=s-1") {
		t.Fatalf("stderr %q", errb.String())
	}
}

func TestRunAgentErrorExitsOne(t *testing.T) {
	var req agent.Request
	var out, errb bytes.Buffer
	code := run(context.Background(), []string{"run", "--agent", "fake", "--dir", t.TempDir(), "x"},
		strings.NewReader(""), &out, &errb, factoryWith(fake{events: []agent.Event{{Kind: agent.Error, Text: "boom"}}, got: &req}))
	if code != 1 || !strings.Contains(out.String(), `"kind":"error","agent":"fake","text":"boom"`) {
		t.Fatalf("exit %d out %s", code, out.String())
	}
}

func TestRunUsageErrors(t *testing.T) {
	var req agent.Request
	f := factoryWith(fake{got: &req})
	cases := [][]string{
		{},
		{"nope"},
		{"run", "--agent", "missing", "x"},
		{"run", "--agent", "fake", "--format", "xml", "x"},
		{"run", "--agent", "fake", "--dir", "/nonexistent/orq", "x"},
		{"run", "--agent", "fake", "--dir", "."}, // empty stdin, no prompt
	}
	for _, args := range cases {
		var out, errb bytes.Buffer
		if code := run(context.Background(), args, strings.NewReader(""), &out, &errb, f); code != 2 {
			t.Fatalf("%v: exit %d, want 2 (%s)", args, code, errb.String())
		}
	}
}

func TestKindNamesRoundTrip(t *testing.T) {
	for k := agent.Session; k <= agent.Error; k++ {
		back, ok := agent.ParseKind(k.String())
		if !ok || back != k {
			t.Fatalf("%v does not round-trip", k)
		}
	}
}
