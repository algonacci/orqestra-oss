package agent

import "testing"

func TestParseClaudeUsage(t *testing.T) {
	out := "You are currently using your subscription to power your Claude Code usage\n\n" +
		"Current session: 5% used · resets Nov 23 at 4:40pm (Asia/Jakarta)\n" +
		"Current week (all models): 63% used · resets Nov 25 at 6pm (Asia/Jakarta)\n" +
		"Current week (Opus): 80% used · resets Nov 25 at 6pm (Asia/Jakarta)\n"
	l := parseClaudeUsage(out)
	if l.Session != 5 || l.Week != 63 || l.SessionReset != "Nov 23 at 4:40pm (Asia/Jakarta)" || l.WeekReset != "Nov 25 at 6pm (Asia/Jakarta)" {
		t.Fatalf("%+v", l)
	}
	// work on 23 Nov: an expiry warning, and a session line without a reset.
	work := parseClaudeUsage("Warning: this sign-in ends between 2026-11-27 and 2026-11-30 (in 4 days at the earliest). Renewing it does not move those dates.\n" +
		"Current session: 0% used\nCurrent week (all models): 1% used · resets Nov 27 at 7am (Asia/Jakarta)\n")
	if work.Session != 0 || work.Week != 1 || work.SessionReset != "" || work.SignInEnds != "2026-11-27 – 2026-11-30" {
		t.Fatalf("work %+v", work)
	}
	if l.SignInEnds != "" {
		t.Fatalf("no warning parsed as one: %q", l.SignInEnds)
	}
	if u := parseClaudeUsage("Error: not logged in"); u.Known() {
		t.Fatalf("garbage parsed: %+v", u)
	}
}

func TestRoomiest(t *testing.T) {
	ps := []ClaudeProfile{{Name: "work", LoggedIn: true}, {Name: "personal", LoggedIn: true}, {Name: "team", LoggedIn: true}, {Name: "out", LoggedIn: false}}
	lim := map[string]ClaudeLimits{
		"work":     {Session: 5, Week: 1},
		"personal": {Session: 1, Week: 63},
		"team":     {Session: 9, Week: 1},
		"out":      {Session: 0, Week: 0},
	}
	if got, ok := Roomiest(ps, lim); !ok || got != "work" {
		t.Fatalf("got %q", got) // week tie at 1%: lower session wins; logged-out ignored
	}
	if _, ok := Roomiest(ps, nil); ok {
		t.Fatal("no limits known should not pick")
	}
}
