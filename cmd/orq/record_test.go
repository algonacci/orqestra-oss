package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/store"
)

// TestMain gives the tests their own HOME: `orq run` records into the app's
// database under the user config dir, never the real one.
func TestMain(m *testing.M) {
	home, err := os.MkdirTemp("", "orq-home")
	if err != nil {
		panic(err)
	}
	os.Setenv("HOME", home)
	os.Setenv("USERPROFILE", home)
	os.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	os.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	os.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

// D11: `orq run` lands in the app's agent_runs; session totals (opencode)
// are counted once; no database is made where the app never ran.
func TestRunIsRecordedInTheApp(t *testing.T) {
	path := appDatabase()
	os.Remove(path)
	t.Cleanup(func() { os.RemoveAll(filepath.Dir(path)) })
	var req agent.Request
	orq := func(events []agent.Event, args ...string) {
		t.Helper()
		var out, errb bytes.Buffer
		run(context.Background(), append([]string{"run", "--agent", "fake", "--dir", t.TempDir()}, args...),
			strings.NewReader(""), &out, &errb, factoryWith(fake{events: events, got: &req}))
		if strings.Contains(errb.String(), "not recorded") {
			t.Fatal(errb.String())
		}
	}
	orq(okTurn, "hai")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("a database was made where the app never ran")
	}

	st, err := store.Open(path) // the app has run on this device
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	orq(okTurn, "--model", "opus", "hai")
	total := func(n int) agent.Event {
		return agent.Event{Kind: agent.Done, SessionID: "oc-1", Cumulative: true, Usage: agent.Usage{Input: 10 * n, Output: n}, CostUSD: 0.5 * float64(n)}
	}
	orq([]agent.Event{{Kind: agent.Session, SessionID: "oc-1"}, total(1)}, "satu")
	orq([]agent.Event{total(3)}, "--session", "oc-1", "dua")
	orq([]agent.Event{{Kind: agent.Error, Text: "boom"}}, "--no-record", "tiga")

	st, _ = store.Open(path)
	defer st.Close()
	runs, err := st.RunsSince(time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 3 {
		t.Fatalf("runs %d: %+v", len(runs), runs)
	}
	by := map[string][]store.Run{}
	for _, r := range runs {
		by[r.SessionID] = append(by[r.SessionID], r)
	}
	fk := by["cli:s-1"]
	if len(fk) != 1 || fk[0].Status != "done" || fk[0].Model != "opus" || fk[0].Input != 2 || fk[0].CostUSD != 0.1 || fk[0].Runtime != "fake" {
		t.Fatalf("claude-style run %+v", fk)
	}
	oc := by["cli:oc-1"]
	var in int
	var cost float64
	for _, r := range oc {
		in += r.Input
		cost += r.CostUSD
	}
	if len(oc) != 2 || in != 30 || cost != 1.5 {
		t.Fatalf("session totals counted twice: %d runs, input %d, cost %v", len(oc), in, cost)
	}
}
