package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

func accountApp(t *testing.T) (*app, *fakeHost, chan agent.Request) {
	reqs := make(chan agent.Request, 4)
	a, h := newTestApp(fakeRunner{name: "claude", events: []agent.Event{{Kind: agent.Session, SessionID: "s-1"}, {Kind: agent.Done, SessionID: "s-1"}}, reqs: reqs})
	a.home = "/home/me"
	a.profiles = []agent.ClaudeProfile{{Name: "work", Dir: "/home/me/.claude"}, {Name: "personal", Dir: "/home/me/.claude-personal", Email: "personal@x"}}
	return a, h, reqs
}

func TestAccountPinnedToChat(t *testing.T) {
	a, h, reqs := accountApp(t)
	if got := a.accountLabel(a.cur()); got != "work" {
		t.Fatalf("default account label %q", got)
	}
	a.setAccount("personal") // empty chat: switches in place
	if len(a.chats) != 1 || a.cur().account != "personal" {
		t.Fatal("empty chat should switch account in place")
	}
	ch := a.cur()
	ch.input = "hai"
	a.send()
	if r := <-reqs; r.ConfigDir != "/home/me/.claude-personal" {
		t.Fatalf("config dir %q", r.ConfigDir)
	}
	h.drain(t, ch)
	a.setModel(0, "opus")
	a.copyClaudeSession = func(from, to, session string) error {
		if from != a.profiles[1].Dir || to != a.profiles[0].Dir || session != "s-1" {
			return fmt.Errorf("copy %s from %s to %s", session, from, to)
		}
		return nil
	}
	a.setAccount("work")
	h.next(t)
	if len(a.chats) != 1 || a.cur() != ch || ch.account != "work" || ch.model != "opus" || ch.sessionID != "s-1" {
		t.Fatalf("switch lost the session: chats %d account %q session %q", len(a.chats), ch.account, ch.sessionID)
	}
	ch.input = "continue"
	a.send()
	if r := <-reqs; r.ConfigDir != a.profiles[0].Dir || r.SessionID != "s-1" {
		t.Fatalf("continuation used config %q, session %q", r.ConfigDir, r.SessionID)
	}
	h.drain(t, ch)
	a.newChat()
	if a.cur() == ch || a.cur().account != "work" || a.snapshot().Chats[1].Account != "work" {
		t.Fatal("account did not carry over or persist")
	}

}

func TestMissingAccountFailsVisibly(t *testing.T) {
	a, h, _ := accountApp(t)
	ch := a.cur()
	ch.account = "hilang"
	ch.input = "hai"
	a.send()
	if ch.busy || ch.status != "Gagal" || ch.msgs[len(ch.msgs)-1].role != roleError {
		t.Fatalf("busy %v status %q", ch.busy, ch.status)
	}
	select {
	case <-h.updates:
		t.Fatal("agent ran without an account")
	default:
	}
}

func TestLimitsShownAndRoomiestPicked(t *testing.T) {
	a, _, _ := accountApp(t)
	a.profiles[0].LoggedIn, a.profiles[1].LoggedIn = true, true
	a.limits = map[string]agent.ClaudeLimits{
		"work":     {Session: 5, Week: 90, WeekReset: "Nov 27 at 7am"},
		"personal": {Session: 1, Week: 3},
	}
	a.limitsAt = map[string]time.Time{"work": a.now(), "personal": a.now()}
	a.limitsLoading = map[string]bool{}
	tt := ui.NewTester(a.view, 1120, 760)
	if err := tt.Click("Model: claude · bawaan · work"); err != nil {
		t.Fatalf("%v %v", err, tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("5j 5% · 7h 90%") || !tt.HasText("paling lega: personal") {
		t.Fatalf("limits not shown: %v", tt.Texts())
	}
	if err := tt.Click("Pakai akun paling lega: personal"); err != nil {
		t.Fatal(err)
	}
	if a.cur().account != "personal" || a.modelMenu {
		t.Fatalf("account %q", a.cur().account)
	}
}

// Opening the picker re-asks only accounts whose numbers are stale.
func TestLimitsRefreshOnlyWhenStale(t *testing.T) {
	a, _, _ := accountApp(t)
	now := time.Date(2026, 11, 23, 15, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	a.limits = map[string]agent.ClaudeLimits{}
	a.limitsAt = map[string]time.Time{"work": now.Add(-30 * time.Second), "personal": now.Add(-5 * time.Minute)}
	a.limitsLoading = map[string]bool{}
	a.refreshLimits(false)
	if a.limitsLoading["work"] || !a.limitsLoading["personal"] {
		t.Fatalf("loading %v", a.limitsLoading)
	}
}

// AI Workforce → Agent shows every account's limits without opening the picker,
// warns about a login about to expire, and switches the chat's account.
func TestLimitsPanel(t *testing.T) {
	a, _, _ := accountApp(t)
	a.profiles[0].LoggedIn, a.profiles[1].LoggedIn = true, true
	a.limits = map[string]agent.ClaudeLimits{
		"work":     {Session: 0, Week: 1, SignInEnds: "2026-11-27 – 2026-11-30"},
		"personal": {Session: 5, Week: 90, WeekReset: "Nov 25 at 6pm"},
	}
	a.limitsAt = map[string]time.Time{"work": a.now(), "personal": a.now()}
	a.limitsLoading = map[string]bool{}
	a.route = route{view: viewAgents} // AI Workforce → Agent holds the accounts
	tt := ui.NewTester(a.view, 1120, 760)
	if !tt.HasText("LIMIT CLAUDE") || !tt.HasText("login habis 27–30 Nov") || !tt.HasText("5j 5% · 7h 90%") {
		t.Fatalf("panel: %v", tt.Texts())
	}
	if err := tt.Click("Limit akun personal"); err != nil {
		t.Fatal(err)
	}
	if a.cur().account != "personal" {
		t.Fatalf("account %q", a.cur().account)
	}
	// A finished turn makes that account's numbers stale (loading is held
	// here so no real claude process starts).
	a.limitsLoading["personal"] = true
	a.limitsAfterTurn(a.cur())
	if _, ok := a.limitsAt["personal"]; ok {
		t.Fatal("personal's limits not marked stale after a turn")
	}
	if err := tt.Click("Limit Claude"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.LimitsOpen || tt.HasText("login habis 27–30 Nov") {
		t.Fatal("panel did not collapse")
	}
}

func TestShortDates(t *testing.T) {
	for in, want := range map[string]string{
		"2026-11-27 – 2026-11-30": "27–30 Nov",
		"2026-11-29 – 2026-12-02": "29 Nov–2 Dec",
		"2026-11-27":              "27 Nov",
		"soon":                    "soon",
	} {
		if got := shortDates(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
