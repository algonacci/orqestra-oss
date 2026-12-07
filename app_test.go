package main

import (
	"context"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

// Like Window.Update, this host queues callbacks instead of running them
// immediately. Tests must drain the queue to observe agent events.
type fakeHost struct {
	updates chan func()
	closed  bool // Close was called: the window closes, the app quits
}

func (h *fakeHost) Update(fn func()) { h.updates <- fn }
func (h *fakeHost) Close()           { h.closed = true }

func (h *fakeHost) next(t *testing.T) {
	t.Helper()
	select {
	case fn := <-h.updates:
		fn()
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for UI update")
	}
}

// drain applies queued callbacks until ch's turn is no longer busy.
func (h *fakeHost) drain(t *testing.T, ch *chat) {
	t.Helper()
	for ch.busy {
		h.next(t)
	}
}

// fakeRunner replays events; with block it waits for cancel after them.
type fakeRunner struct {
	name   string
	events []agent.Event
	block  bool
	reqs   chan agent.Request
}

func (f fakeRunner) ID() string { return f.name }
func (f fakeRunner) Name() string {
	if f.name == "" {
		return "Fake"
	}
	return f.name
}
func (f fakeRunner) Run(ctx context.Context, req agent.Request, emit func(agent.Event)) {
	if f.reqs != nil {
		f.reqs <- req
	}
	for _, e := range f.events {
		emit(e)
	}
	if f.block {
		<-ctx.Done()
		emit(agent.Event{Kind: agent.Error, Text: "stopped"})
	}
}

func newTestApp(runners ...agent.Runner) (*app, *fakeHost) {
	h := &fakeHost{updates: make(chan func(), 64)}
	a := newApp(h, runners)
	a.cur().dir = "/" // exists everywhere the tests run
	// These tests drive the session UI; the app itself opens on the
	// Command Center (see TestLandsOnCommandCenter).
	a.route = route{view: viewSessions}
	return a, h
}

func turn(text, session string) []agent.Event {
	return []agent.Event{
		{Kind: agent.Session, SessionID: session},
		{Kind: agent.TextDelta, Text: text[:2]},
		{Kind: agent.TextDelta, Text: text[2:]},
		{Kind: agent.Tool, Tool: "Read", Text: `{"file_path":"a.txt"}`},
		{Kind: agent.Text, Text: "selesai"},
		{Kind: agent.Done, SessionID: session, Usage: agent.Usage{Input: 1200, Output: 30}, CostUSD: 0.02},
	}
}

func TestChatStreamsAndContinuesSession(t *testing.T) {
	reqs := make(chan agent.Request, 2)
	a, h := newTestApp(fakeRunner{events: turn("halo dunia", "s-1"), reqs: reqs})
	ch := a.cur()
	tt := ui.NewTester(a.view, 1120, 760)
	tt.Type("pertama")
	tt.Key(0, ui.KeyEnter)
	if !ch.busy || ch.input != "" {
		t.Fatalf("enter did not send: busy %v input %q", ch.busy, ch.input)
	}
	if r := <-reqs; r.Prompt != "pertama" || r.SessionID != "" || r.Dir != "/" {
		t.Fatalf("first request %+v", r)
	}
	h.drain(t, ch)
	tt.Frame()
	if !tt.HasText("halo dunia") || !tt.HasText("Read") || !tt.HasText("selesai") {
		t.Fatalf("transcript missing: %v", tt.Texts())
	}
	if ch.title != "pertama" || !tt.HasText("pertama") {
		t.Fatalf("sidebar title %q", ch.title)
	}
	if ch.sessionID != "s-1" || !strings.Contains(a.usageLine(ch), "in 1.2k") {
		t.Fatalf("session %q usage %q", ch.sessionID, a.usageLine(ch))
	}
	// A tool call splits the assistant text into two messages.
	var assistant []string
	for _, m := range ch.msgs {
		if m.role == roleAssistant {
			assistant = append(assistant, m.text)
		}
	}
	if len(assistant) != 2 || assistant[0] != "halo dunia" || assistant[1] != "selesai" {
		t.Fatalf("assistant messages %q", assistant)
	}
	if !tt.Focused("Pesan") {
		t.Fatal("composer did not get the keyboard back after the turn")
	}
	tt.Type("kedua")
	tt.Key(0, ui.KeyEnter)
	if r := <-reqs; r.SessionID != "s-1" {
		t.Fatalf("second turn did not continue the session: %+v", r)
	}
	h.drain(t, ch)
}

// Two chats run their agents at once; each keeps its own events.
func TestChatsRunInParallel(t *testing.T) {
	a, h := newTestApp(fakeRunner{events: []agent.Event{{Kind: agent.Session, SessionID: "s-a"}}, block: true})
	first := a.cur()
	first.input = "kerjakan A"
	a.send()
	h.next(t)
	a.newChat()
	second := a.cur()
	if second == first || a.active != 0 || len(a.chats) != 2 {
		t.Fatal("new chat did not open on top")
	}
	second.input = "kerjakan B"
	a.send()
	h.next(t)
	if !first.busy || !second.busy || !a.anyBusy() {
		t.Fatal("both turns should run")
	}
	if first.sessionID != "s-a" || second.sessionID != "s-a" {
		t.Fatalf("sessions %q %q", first.sessionID, second.sessionID)
	}
	a.stop() // stops the current chat only
	h.next(t)
	if second.busy || !first.busy {
		t.Fatalf("stop hit the wrong chat: first %v second %v", first.busy, second.busy)
	}
	a.selectChat(1)
	if a.cur() != first {
		t.Fatal("select did not switch")
	}
	a.shutdown()
	h.next(t)
	if first.busy {
		t.Fatal("shutdown left a turn running")
	}
}

func TestStopIgnoresLateEventsAndKeepsSession(t *testing.T) {
	a, h := newTestApp(fakeRunner{events: []agent.Event{{Kind: agent.Session, SessionID: "s-7"}}, block: true})
	ch := a.cur()
	ch.input = "kerjakan"
	a.send()
	h.next(t) // Session applied
	a.stop()
	h.next(t) // the runner's late "stopped" error
	if ch.busy || ch.sessionID != "s-7" {
		t.Fatalf("busy %v session %q", ch.busy, ch.sessionID)
	}
	last := ch.msgs[len(ch.msgs)-1]
	if last.role != roleNotice || last.text != "Dihentikan" {
		t.Fatalf("late event leaked into the chat: %+v", last)
	}
}

func TestErrorEndsTurn(t *testing.T) {
	a, h := newTestApp(fakeRunner{events: []agent.Event{{Kind: agent.Error, Text: "claude not found on PATH"}}})
	ch := a.cur()
	ch.input = "hai"
	a.send()
	h.drain(t, ch)
	if last := ch.msgs[len(ch.msgs)-1]; last.role != roleError || ch.status != "Gagal" {
		t.Fatalf("got %+v status %q", last, ch.status)
	}
}

func TestDeniedToolIsVisible(t *testing.T) {
	a, h := newTestApp(fakeRunner{events: []agent.Event{{Kind: agent.Denied, Tool: "Bash"}, {Kind: agent.Done}}})
	ch := a.cur()
	ch.input = "jalankan tes"
	a.send()
	h.drain(t, ch)
	tt := ui.NewTester(a.view, 1120, 760)
	if !tt.HasText("Izin ditolak: Bash") {
		t.Fatalf("denial not shown: %v", tt.Texts())
	}
}

func TestMissingFolderDoesNotStart(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	ch := a.cur()
	ch.dir = "/nonexistent/orqestra"
	ch.input = "hai"
	a.send()
	if ch.busy || len(ch.msgs) != 1 || ch.msgs[0].role != roleError {
		t.Fatalf("started without a folder: %+v", ch.msgs)
	}
}

func TestSwitchingAgentKeepsHistoryInItsOwnChat(t *testing.T) {
	a, h := newTestApp(fakeRunner{name: "Satu", events: turn("halo dunia", "s-1")}, fakeRunner{name: "Dua"})
	old := a.cur()
	old.input = "hai"
	a.send()
	h.drain(t, old)
	tt := ui.NewTester(a.view, 1120, 760)
	// The agent is chosen in the composer's model popover, not the title bar.
	// Agents are on the left, the chosen agent's models on the right.
	pick := func(name string) {
		t.Helper()
		if err := tt.Click("Model: " + a.runnerOf(a.cur()).Name() + " · bawaan"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click("Agent " + name); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
		if err := tt.Click(name + " · Bawaan agent"); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	pick("Dua")
	ch := a.cur()
	if ch == old || ch.agent != 1 || ch.sessionID != "" || !ch.empty() || ch.dir != "/" {
		t.Fatalf("switch did not open a fresh chat: agent %d session %q", ch.agent, ch.sessionID)
	}
	if old.sessionID != "s-1" || old.agent != 0 || len(a.chats) != 2 {
		t.Fatal("the old chat lost its history")
	}
	// An empty chat just changes agent, no extra chat.
	pick("Satu")
	if len(a.chats) != 2 || a.cur().agent != 0 {
		t.Fatalf("empty chat should switch in place: %d chats", len(a.chats))
	}
}

func TestSidebarAndThemeArePreferences(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	a.cur().add(roleUser, "Existing conversation", "")
	var saved []settings
	var applied []string
	a.saveSettings = func(s settings) { saved = append(saved, s) }
	a.applyTheme = func(s string) { applied = append(applied, s) }
	tt := ui.NewTester(a.view, 1120, 760)
	if !tt.HasText("SESI · 1") {
		t.Fatal("navigation should start open")
	}
	tt.Key(ui.Cmd, ui.KeyB)
	tt.Frame()
	if a.prefs.SidebarOpen || tt.HasText("SESI · 1") {
		t.Fatal("Cmd+B did not hide the sidebar")
	}
	a.systemDark = true
	if a.pal() != &darkPalette {
		t.Fatal("system theme should follow the desktop")
	}
	tt.Key(ui.Cmd, ui.KeyJ) // system → light
	if a.prefs.Theme != "light" || a.pal() != &lightPalette {
		t.Fatalf("theme %q", a.prefs.Theme)
	}
	tt.Key(ui.Cmd, ui.KeyJ) // light → dark
	tt.Key(ui.Cmd, ui.KeyJ) // dark → system
	if a.prefs.Theme != "system" || len(saved) != 4 || saved[0].SidebarOpen || strings.Join(applied, ",") != "system,light,dark,system" {
		t.Fatalf("saved %+v applied %v", saved, applied)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orqestra", "settings.json")
	if got := loadSettings(path); !reflect.DeepEqual(got, defaultSettings) {
		t.Fatalf("missing file should give defaults, got %+v", got)
	}
	want := settings{Theme: "dark", SidebarOpen: false}
	if err := saveSettings(path, want); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(path); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if err := saveSettings(path, settings{Theme: "neon"}); err != nil {
		t.Fatal(err)
	}
	if got := loadSettings(path); got.Theme != "system" {
		t.Fatalf("unknown theme should fall back to system, got %q", got.Theme)
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 11, 23, 12, 0, 0, 0, time.UTC)
	for d, want := range map[time.Duration]string{10 * time.Second: "baru saja", 5 * time.Minute: "5m", 3 * time.Hour: "3j", 72 * time.Hour: "20 Nov"} {
		if got := ago(now, now.Add(-d)); got != want {
			t.Fatalf("%v ago = %q, want %q", d, got, want)
		}
	}
}

func TestUsageCumulativeAndUnreported(t *testing.T) {
	a, h := newTestApp(fakeRunner{events: []agent.Event{{Kind: agent.Done}}})
	ch := a.cur()
	ch.input = "hai"
	a.send()
	h.drain(t, ch)
	if got := a.usageLine(ch); got != "1 giliran · pemakaian tidak dilaporkan agent" {
		t.Fatalf("unreported usage shown as %q", got)
	}
	// Session totals replace, turn figures add.
	a.apply(ch, ch.gen, agent.Event{Kind: agent.Done, Usage: agent.Usage{Input: 900}, Cumulative: true})
	a.apply(ch, ch.gen, agent.Event{Kind: agent.Done, Usage: agent.Usage{Input: 1500}, Cumulative: true})
	if ch.usage.Input != 1500 {
		t.Fatalf("cumulative added up: %d", ch.usage.Input)
	}
	a.apply(ch, ch.gen, agent.Event{Kind: agent.Done, Usage: agent.Usage{Input: 100}})
	if ch.usage.Input != 1600 {
		t.Fatalf("turn usage not added: %d", ch.usage.Input)
	}
}

// A named theme recolors the app, pins the window chrome to its own
// light/dark, survives a restart, and ⌘J leads back to the desktop's.
func TestNamedThemes(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	var applied []string
	a.applyTheme = func(s string) { applied = append(applied, s) }
	a.route = route{view: viewSettings}
	tt := ui.NewTester(a.view, 1280, 900)
	if err := tt.Click("Tema Catppuccin Latte"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	latte, _ := namedTheme("catppuccin-latte")
	if a.prefs.Theme != "catppuccin-latte" || a.pal() != latte.p || a.dark() || applied[len(applied)-1] != "light" {
		t.Fatalf("theme %q applied %v", a.prefs.Theme, applied)
	}
	if a.markdown().Theme.Text != latte.p.text {
		t.Fatal("agent replies kept the previous theme")
	}
	a.changePrefs(func(s *settings) { s.Theme = "tokyo-night" })
	if !a.dark() || applied[len(applied)-1] != "dark" {
		t.Fatalf("tokyo night: dark %v applied %v", a.dark(), applied)
	}
	a.cycleTheme()
	if a.prefs.Theme != "system" {
		t.Fatalf("⌘J from a named theme: %q", a.prefs.Theme)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	for theme, want := range map[string]string{"nord": "nord", "neon-pink": "system"} {
		if err := saveSettings(path, settings{Theme: theme}); err != nil {
			t.Fatal(err)
		}
		if got := loadSettings(path).Theme; got != want {
			t.Fatalf("load %q: %q", theme, got)
		}
	}
	seen := map[string]bool{}
	for _, th := range namedThemes {
		if seen[th.id] || validTheme(th.id) == false || th.p.base == th.p.text {
			t.Fatalf("theme %s", th.id)
		}
		seen[th.id] = true
	}
}

// a session is renamed from its row's context menu; Enter saves, an
// empty name keeps the old one, Escape cancels.
func TestRenameSession(t *testing.T) {
	a, h := newTestApp(fakeRunner{events: turn("halo dunia", "s-1")})
	ch := a.cur()
	ch.input = "tolong cek deploy"
	a.send()
	h.drain(t, ch)
	before := ch.updated
	a.now = func() time.Time { return before.Add(time.Minute) }
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.RightClick("tolong cek deploy"); err != nil {
		t.Fatal(err)
	}
	if err := tt.ChooseMenuItem("Ganti nama…"); err != nil {
		t.Fatalf("%v: %v", err, tt.Menu())
	}
	tt.Frame()
	if a.renaming != ch.id || !tt.HasText("Nama sesi") {
		t.Fatal("rename field not shown")
	}
	tt.Type("Deploy PreLoved") // replaces the selected old title
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if ch.title != "Deploy PreLoved" || a.renaming != 0 || !ch.updated.After(before) {
		t.Fatalf("title %q renaming %d", ch.title, a.renaming)
	}
	if a.snapshot().Chats[0].Title != "Deploy PreLoved" {
		t.Fatal("new title not saved")
	}
	a.startRename(ch.id)
	a.renameText = "  "
	a.renameChat()
	if ch.title != "Deploy PreLoved" {
		t.Fatal("an empty name replaced the title")
	}
	a.startRename(ch.id)
	tt.Frame()
	tt.Type("lain")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if ch.title != "Deploy PreLoved" || a.renaming != 0 {
		t.Fatalf("escape: title %q", ch.title)
	}
}

// askingRunner stops its turn on one question (or plan) and reports the
// answer it got, as Cursor does over ACP.
type askingRunner struct {
	q   agent.Ask
	got chan agent.AskAnswer
}

func (askingRunner) ID() string   { return "cursor" }
func (askingRunner) Name() string { return "Cursor CLI" }
func (r askingRunner) Run(ctx context.Context, req agent.Request, emit func(agent.Event)) {
	ans := req.Ask(ctx, r.q)
	r.got <- ans
	emit(agent.Event{Kind: agent.Text, Text: "lanjut"})
	emit(agent.Event{Kind: agent.Done, SessionID: "c-1"})
}

// A question from the agent shows above the composer; answering every
// question sends the picked options back and the turn goes on.
func TestAgentQuestionCard(t *testing.T) {
	q := agent.Ask{Title: "Need input", Questions: []agent.AskQuestion{
		{ID: "q1", Prompt: "Mode?", Options: []agent.AskOption{{ID: "agent", Label: "Agent"}, {ID: "plan", Label: "Plan"}}},
		{ID: "q2", Prompt: "Files?", Multiple: true, Options: []agent.AskOption{{ID: "a", Label: "A"}, {ID: "b", Label: "B"}}},
	}}
	got := make(chan agent.AskAnswer, 1)
	a, h := newTestApp(askingRunner{q: q, got: got})
	ch := a.cur()
	ch.input = "kerjakan"
	a.send()
	h.next(t) // the question arrives
	tt := ui.NewTester(a.view, 1120, 760)
	if ch.asking == nil || !tt.HasText("Cursor CLI bertanya · Need input") || ch.status != "Menunggu jawaban" {
		t.Fatalf("card: %v", tt.Texts())
	}
	for _, l := range []string{"Mode? · Agent", "Mode? · Plan", "Files? · A", "Files? · B", "Files? · A"} {
		if err := tt.Click(l); err != nil {
			t.Fatal(err)
		}
		tt.Frame()
	}
	if err := tt.Click("Kirim jawaban"); err != nil {
		t.Fatal(err)
	}
	ans := <-got
	if !ans.Answered || len(ans.Selected["q1"]) != 1 || ans.Selected["q1"][0] != "plan" || len(ans.Selected["q2"]) != 1 || ans.Selected["q2"][0] != "b" {
		t.Fatalf("answer %+v", ans)
	}
	h.drain(t, ch)
	if ch.asking != nil || ch.busy {
		t.Fatal("turn did not go on")
	}
}

// A plan is accepted or rejected; stopping the turn cancels an open one.
func TestAgentPlanCard(t *testing.T) {
	plan := agent.Ask{Plan: true, Title: "Refactor", Overview: "Short", Body: "1. Do it", Todos: []string{"Do it"}}
	for _, accept := range []bool{true, false} {
		got := make(chan agent.AskAnswer, 1)
		a, h := newTestApp(askingRunner{q: plan, got: got})
		ch := a.cur()
		ch.input = "kerjakan"
		a.send()
		h.next(t)
		tt := ui.NewTester(a.view, 1120, 760)
		if !tt.HasText("Cursor CLI mengusulkan rencana · Refactor") || !tt.HasText("Do it") {
			t.Fatalf("plan card: %v", tt.Texts())
		}
		label := map[bool]string{true: "Setujui rencana", false: "Tolak rencana"}[accept]
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		if ans := <-got; ans.Answered != accept || ans.Cancelled {
			t.Fatalf("accept=%v answer %+v", accept, ans)
		}
		h.drain(t, ch)
	}
	got := make(chan agent.AskAnswer, 1)
	a, h := newTestApp(askingRunner{q: plan, got: got})
	a.cur().input = "kerjakan"
	a.send()
	h.next(t)
	a.stop()
	if ans := <-got; !ans.Cancelled {
		t.Fatalf("stop: %+v", ans)
	}
	_ = h
}
