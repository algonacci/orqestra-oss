package main

import (
	"context"
	"testing"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// listingRunner is a fake runner with a model catalog.
type listingRunner struct {
	fakeRunner
	models []agent.Model
}

func (l listingRunner) Models(context.Context) ([]agent.Model, error) { return l.models, nil }

func catalogApp(t *testing.T) (*app, *fakeHost, chan agent.Request) {
	reqs := make(chan agent.Request, 4)
	claude := listingRunner{fakeRunner{name: "Claude Code", events: []agent.Event{{Kind: agent.Done}}, reqs: reqs},
		[]agent.Model{{ID: "", Label: "Bawaan (konfigurasi Claude)"}, {ID: "opus", Label: "Opus"}, {ID: "sonnet", Label: "Sonnet"}}}
	many := []agent.Model{{ID: "", Label: "Bawaan (konfigurasi opencode)"}, {ID: "acme/gpt-large", Label: "acme/gpt-large", Recent: true}}
	for _, id := range []string{"a/m1", "a/m2", "a/m3", "a/m4", "a/m5", "a/m6", "a/m7", "deepseek/deepseek-flash"} {
		many = append(many, agent.Model{ID: id, Label: id})
	}
	oc := listingRunner{fakeRunner{name: "opencode", events: []agent.Event{{Kind: agent.Done}}, reqs: reqs}, many}
	a, h := newTestApp(claude, oc)
	a.loadModels()
	h.next(t)
	h.next(t)
	return a, h, reqs
}

func TestModelPopoverChoosesModelAndAgent(t *testing.T) {
	a, h, reqs := catalogApp(t)
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Model: Claude Code · bawaan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The right column shows the chat's agent; another agent's models
	// wait until it is chosen on the left.
	if !tt.HasText("Opus") || tt.HasText("acme/gpt-large") || !tt.HasText("Agent opencode") {
		t.Fatalf("unexpected list: %v", tt.Texts())
	}
	if err := tt.Click("Agent opencode"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// The long opencode catalog shows only recent + default until searched.
	if tt.HasText("Opus") || !tt.HasText("acme/gpt-large") || tt.HasText("deepseek/deepseek-flash") {
		t.Fatalf("unexpected opencode list: %v", tt.Texts())
	}
	if err := tt.Click("Agent Claude Code"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Claude Code · Opus"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.modelMenu || a.cur().model != "opus" || !tt.HasText("Opus") {
		t.Fatalf("model not chosen: %q", a.cur().model)
	}
	a.cur().input = "hai"
	a.send()
	if r := <-reqs; r.Model != "opus" {
		t.Fatalf("request model %q", r.Model)
	}
	h.drain(t, a.cur())
	if a.snapshot().Chats[0].Model != "opus" {
		t.Fatal("model not saved")
	}
	// Searching reaches the whole catalog; another agent opens a new chat.
	if err := tt.Click("Model: Claude Code · Opus"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Agent opencode"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	tt.Type("deepseek")
	tt.Frame()
	if err := tt.Click("opencode · deepseek/deepseek-flash"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	ch := a.cur()
	if len(a.chats) != 2 || ch.agent != 1 || ch.model != "deepseek/deepseek-flash" || ch.sessionID != "" {
		t.Fatalf("agent switch: chats %d agent %d model %q", len(a.chats), ch.agent, ch.model)
	}
}

func TestModelSurvivesRestore(t *testing.T) {
	a, _, _ := catalogApp(t)
	a.setModel(0, "sonnet")
	h := a.snapshot()
	b, _, _ := catalogApp(t)
	if err := b.restore(h); err != nil || b.cur().model != "sonnet" {
		t.Fatalf("restore: %v model %q", err, b.cur().model)
	}
}

// An empty first answer (the CLI's service still starting) is asked again
// when the picker opens; a full list is not.
func TestModelListRetriedWhenEmpty(t *testing.T) {
	calls := 0
	r := &countingLister{listingRunner: listingRunner{fakeRunner{name: "opencode"}, nil}, calls: &calls}
	a, h := newTestApp(r)
	a.loadModels()
	h.next(t)
	if calls != 1 || len(a.modelsOf(r)) != 1 {
		t.Fatalf("calls %d", calls)
	}
	r.models = []agent.Model{{ID: ""}, {ID: "a/b", Label: "a/b"}}
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Model: opencode · bawaan"); err != nil {
		t.Fatal(err)
	}
	h.next(t)
	tt.Frame()
	if calls != 2 || !tt.HasText("a/b") {
		t.Fatalf("not retried: calls %d", calls)
	}
	a.modelMenu = false
	a.loadModels()
	if calls != 2 {
		t.Fatal("a full list was fetched again")
	}
}

type countingLister struct {
	listingRunner
	calls *int
}

func (c *countingLister) Models(ctx context.Context) ([]agent.Model, error) {
	*c.calls++
	return c.listingRunner.models, nil
}

// Choosing an agent on the left switches the chat to it at once, on its
// default model, and keeps the picker open for a model.
func TestPickerAgentSwitchesAtOnce(t *testing.T) {
	a, _, _ := catalogApp(t)
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Model: Claude Code · bawaan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Agent opencode"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.cur().agent != 1 || !a.modelMenu || !tt.HasText("Model: opencode · bawaan") {
		t.Fatalf("agent %d menu %v: %v", a.cur().agent, a.modelMenu, tt.Texts())
	}
	if err := tt.Click("opencode · acme/gpt-large"); err != nil {
		t.Fatal(err)
	}
	if a.cur().agent != 1 || a.cur().model != "acme/gpt-large" || a.modelMenu || len(a.chats) != 1 {
		t.Fatalf("agent %d model %q chats %d", a.cur().agent, a.cur().model, len(a.chats))
	}
}
