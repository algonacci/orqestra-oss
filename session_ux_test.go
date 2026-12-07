package main

import (
	"path/filepath"
	"testing"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

func TestComposerCompletesFileAfterUnicodeSpace(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	ch := a.cur()
	ch.dir = t.TempDir()
	ch.input = "inspect\u3000@café"
	a.fileIndex = map[string]*fileIndex{ch.dir: {files: []string{filepath.ToSlash("docs/café.md")}}}
	tt := ui.NewTester(a.view, 1200, 800)
	tt.Frame()
	tt.Key(0, ui.KeyTab)
	if ch.input != "inspect\u3000@docs/café.md " {
		t.Fatalf("completion lost the prefix or file: %q", ch.input)
	}
}

func TestOpenUIChoicePreservesComposer(t *testing.T) {
	requests := make(chan agent.Request, 1)
	a, h := newTestApp(fakeRunner{reqs: requests, events: []agent.Event{{Kind: agent.Done}}})
	ch := a.cur()
	ch.add(roleAssistant, "\x60\x60\x60openui\nroot = Choices(\"Choose a report\", [\"Sales report\"])\n\x60\x60\x60", "")
	ch.input = "unsent draft"
	tt := ui.NewTester(a.view, 1280, 900)
	if err := tt.Click("Sales report"); err != nil {
		t.Fatal(err)
	}
	h.drain(t, ch)
	if ch.input != "unsent draft" || len(requests) != 1 {
		t.Fatalf("draft %q, queued requests %d", ch.input, len(requests))
	}
	if req := <-requests; req.Prompt != "Sales report" || len(req.Images) != 0 {
		t.Fatalf("unexpected OpenUI request: %+v", req)
	}
}
