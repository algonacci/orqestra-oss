package agent

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The fixtures are real `pi -p --mode json` output (pi 1.5.0, 23 Nov) against
// a local OpenAI-compatible mock, trimmed of the system prompt message and
// agent_end's message copies: a turn that reads a file, a resumed session,
// and a provider that is down.
func piFixture(t *testing.T, name string) string {
	b, err := os.ReadFile(filepath.Join("testdata", name+".jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func piParseAll(p *piParser, out string) ([]Event, bool) {
	var got []Event
	done := false
	for _, l := range strings.Split(strings.TrimSpace(out), "\n") {
		ev, d := p.parse([]byte(l))
		got = append(got, ev...)
		done = done || d
	}
	return got, done
}

func TestPiParserToolTurn(t *testing.T) {
	got, done := piParseAll(&piParser{}, piFixture(t, "pi-tool-turn"))
	if !done {
		t.Fatal("agent_settled did not end the turn")
	}
	var text strings.Builder
	var tools []Event
	for _, e := range got {
		switch e.Kind {
		case TextDelta:
			text.WriteString(e.Text)
		case Tool:
			tools = append(tools, e)
		case Text:
			t.Fatalf("streamed text sent again whole: %q", e.Text)
		}
	}
	if got[0].Kind != Session || got[0].SessionID != "01a2087c-eda2-719c-9451-808eb3e25fcc" {
		t.Fatalf("first %+v", got[0])
	}
	if text.String() != "Aku baca dulu.Jawabannya **42**." {
		t.Fatalf("text %q", text.String())
	}
	if len(tools) != 1 || tools[0].Tool != "read" || !strings.Contains(tools[0].Text, "a.txt") {
		t.Fatalf("tools %+v", tools)
	}
	last := got[len(got)-1]
	// Two assistant messages of 120 in / 7 out each: usage is per message.
	if last.Kind != Done || last.SessionID != got[0].SessionID || last.Usage.Input != 240 || last.Usage.Output != 14 || last.CostUSD < 0.00092 {
		t.Fatalf("last %+v", last)
	}
}

func TestPiParserResumeKeepsSession(t *testing.T) {
	got, _ := piParseAll(&piParser{}, piFixture(t, "pi-resume"))
	last := got[len(got)-1]
	if got[0].SessionID != "01a2087c-eda2-719c-9451-808eb3e25fcc" || last.Kind != Done || last.Usage.Output != 7 {
		t.Fatalf("%+v ... %+v", got[0], last)
	}
}

// pi exits 0 after its retries give up; the error is in the messages.
func TestPiParserProviderErrorIsError(t *testing.T) {
	got, done := piParseAll(&piParser{}, piFixture(t, "pi-provider-error"))
	last := got[len(got)-1]
	if !done || last.Kind != Error || last.Text != "Connection error." {
		t.Fatalf("last %+v", last)
	}
	for _, e := range got[:len(got)-1] {
		if e.Kind == Done || e.Kind == Error {
			t.Fatalf("terminal event before the end: %+v", e)
		}
	}
}

func TestPiParserWholeTextWithoutDeltas(t *testing.T) {
	p := &piParser{}
	p.parse([]byte(`{"type":"message_start","message":{"role":"assistant","content":[]}}`))
	ev, _ := p.parse([]byte(`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"utuh"}],"stopReason":"stop"}}`))
	if len(ev) != 1 || ev[0].Kind != Text || ev[0].Text != "utuh" {
		t.Fatalf("%+v", ev)
	}
}

func TestPiModels(t *testing.T) {
	m := piModels([]byte("provider  model   context  max-out  thinking  images\nmock      mock-1  128K     16.4K    no        no\nanthropic claude-x 200K 64K yes yes\n"))
	if len(m) != 3 || m[0].ID != "" || m[1].ID != "mock/mock-1" || m[2].ID != "anthropic/claude-x" {
		t.Fatalf("%+v", m)
	}
	if got := piModels([]byte("No models available. Use /login\n")); len(got) != 1 {
		t.Fatalf("no-login listing gave %+v", got)
	}
}

func TestRunPiEndToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	got := collect(Pi{Bin: fakeCLI(t, piFixture(t, "pi-tool-turn"), 0, false)}, context.Background(), Request{Prompt: "hi", Dir: t.TempDir(), SessionID: "s", Model: "mock/mock-1"})
	if last := got[len(got)-1]; last.Kind != Done || last.Usage.Input != 240 {
		t.Fatalf("last %+v", last)
	}
	n := 0
	for _, e := range got {
		if e.Kind == Done || e.Kind == Error {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d terminal events", n)
	}
}

// omp ends a failed run with agent_end and exit status 1, without
// agent_settled: the provider's error is what the owner sees.
func TestOmpErrorWithoutSettled(t *testing.T) {
	p := &piParser{}
	for _, l := range []string{
		`{"type":"session","id":"s1"}`,
		`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error","errorMessage":"401 API key has been revoked"}}`,
		`{"type":"agent_end"}`,
	} {
		if _, done := p.parse([]byte(l)); done {
			t.Fatalf("%s ended the run", l)
		}
	}
	e := p.finish(p.exited(Event{Kind: Error, Text: "exit status 1"}))
	if e.Kind != Error || e.Text != "401 API key has been revoked" || e.SessionID != "s1" {
		t.Fatalf("%+v", e)
	}
	if e := p.exited(Event{Kind: Error, Text: "stopped"}); e.Text != "stopped" {
		t.Fatalf("stop overridden: %+v", e)
	}
}
