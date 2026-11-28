package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// Sistem → Agent & model: the default agent and model a new session starts
// with, set through the page's menus.
func TestAgentModelsPageSetsNewSessionDefaults(t *testing.T) {
	a, _, _ := catalogApp(t)
	var saved []settings
	a.saveSettings = func(s settings) { saved = append(saved, s) }
	a.navigate(route{view: viewAgentModels})
	tt := ui.NewTester(a.view, 1280, 900)
	if !tt.HasText("SESI BARU") || !tt.HasText("Tampil di pemilih") {
		t.Fatalf("page: %v", tt.Texts())
	}
	if err := tt.Click("Ikuti sesi yang sedang dibuka"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	// "opencode" is also the agent card's title: choose the menu's last item
	// by keyboard.
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if a.prefs.DefaultAgent != "opencode" {
		t.Fatalf("default agent %q", a.prefs.DefaultAgent)
	}
	if err := tt.Click("Model bawaan opencode"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("acme/gpt-large"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	tt.Frame()
	if a.prefs.DefaultModels["opencode"] != "acme/gpt-large" || len(saved) != 2 {
		t.Fatalf("default models %v, saves %d", a.prefs.DefaultModels, len(saved))
	}
	// A new session from a chat that is not empty opens on the default
	// agent and model.
	a.cur().input = "hai"
	a.send()
	a.newChat()
	if ch := a.cur(); ch.agent != 1 || ch.model != "acme/gpt-large" || len(a.chats) != 2 {
		t.Fatalf("new session: agent %d model %q chats %d", ch.agent, ch.model, len(a.chats))
	}
	// Switching an empty chat's agent takes that agent's default model.
	a.setAgent(0)
	if a.cur().model != "" || len(a.chats) != 2 {
		t.Fatalf("claude default %q", a.cur().model)
	}
	a.setAgent(1)
	if a.cur().model != "acme/gpt-large" {
		t.Fatalf("opencode default %q", a.cur().model)
	}
}

// A hidden agent leaves the picker (unless the chat is on it), and a star
// in the picker pins a model to the top and onto the page, where it can be
// taken out again.
func TestHiddenAgentsAndFavorites(t *testing.T) {
	a, _, _ := catalogApp(t)
	a.navigate(route{view: viewAgentModels})
	tt := ui.NewTester(a.view, 1280, 900)
	if err := tt.Click("Tampilkan opencode di pemilih"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.agentHidden("opencode") || len(a.pickerAgents(0)) != 1 {
		t.Fatalf("hidden %v picker %v", a.prefs.AgentsHidden, a.pickerAgents(0))
	}
	a.navigate(route{view: viewSessions})
	tt.Frame()
	if err := tt.Click("Model: Claude Code · bawaan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if tt.HasText("Agent opencode") {
		t.Fatal("hidden agent in the picker")
	}
	before := a.prefs.PinnedModels
	if err := tt.Click("Favoritkan Sonnet"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if !a.pinned("Claude Code", "sonnet") || !tt.HasText("FAVORIT") || before != nil {
		t.Fatalf("pins %v", a.prefs.PinnedModels)
	}
	held := a.prefs.PinnedModels // what an earlier save was handed
	a.togglePin("Claude Code", "opus")
	if len(held["Claude Code"]) != 1 {
		t.Fatal("a pin wrote into the map an earlier save holds")
	}
	a.modelMenu = false
	a.navigate(route{view: viewAgentModels})
	tt.Frame()
	if err := tt.Click("Hapus favorit Sonnet"); err != nil {
		t.Fatalf("%v: %v", err, tt.Texts())
	}
	tt.Frame()
	if a.pinned("Claude Code", "sonnet") || !a.pinned("Claude Code", "opus") {
		t.Fatalf("pins %v", a.prefs.PinnedModels)
	}
	if err := tt.Click("Tampilkan opencode di pemilih"); err != nil {
		t.Fatal(err)
	}
	if a.agentHidden("opencode") {
		t.Fatal("not shown again")
	}
}

// The picker's link opens the page.
func TestPickerLinksToAgentModels(t *testing.T) {
	a, _, _ := catalogApp(t)
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Model: Claude Code · bawaan"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if err := tt.Click("Atur agent & model…"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.modelMenu || a.route.view != viewAgentModels || spaceOf(a.route.view) != "system" {
		t.Fatalf("route %+v menu %v", a.route, a.modelMenu)
	}
}
