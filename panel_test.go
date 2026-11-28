package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

const sampleBoard = `{"title": "Globex Analytics", "subtitle": "uji", "panels": [
  {"type": "stats", "items": [{"label": "Pendapatan total", "value": "Rp3.900.000", "hint": "39 pembelian"}]},
  {"type": "bar", "title": "Pembelian per minggu", "stacked": true, "x": ["12 Okt", "19 Okt"],
   "series": [{"name": "Pembeli baru", "values": [1, 10]}, {"name": "Beli lagi", "values": [0, null]}]},
  {"type": "line", "title": "Aktif per hari", "x": ["1", "2", "3"], "series": [{"name": "Aktif", "values": [3, null, 5]}]},
  {"type": "table", "title": "Balik lagi", "columns": ["Pembeli", "Beli"], "align": ["left", "right"], "rows": [["ab•••@gmail.com", 2]]},
  {"type": "status", "title": "Retensi", "items": [{"label": "Habis 7 hari", "state": "warn", "detail": "4 pelanggan"}]}
]}`

func TestParsePanels(t *testing.T) {
	doc, err := parsePanels(sampleBoard)
	if err != nil || doc.Title != "Globex Analytics" || len(doc.Panels) != 5 {
		t.Fatalf("doc %+v err %v", doc, err)
	}
	if v := doc.Panels[1].Series[1].Values[1]; v != nil {
		t.Fatalf("null value read as %v", *v)
	}
	one, err := parsePanels(`{"type": "stats", "items": [{"label": "a", "value": "1"}]}`)
	if err != nil || len(one.Panels) != 1 {
		t.Fatalf("single panel: %+v %v", one, err)
	}
	list, err := parsePanels(`[{"type": "text", "body": "x"}, {"type": "text", "body": "y"}]`)
	if err != nil || len(list.Panels) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	for _, bad := range []string{``, `{"panels": []}`, `{"type": "pie"}`, `{"type": "bar", "series": []}`, `{"type": "stats",`} {
		if _, err := parsePanels(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestFormatValueIndonesian(t *testing.T) {
	for _, tc := range []struct {
		v      float64
		format string
		want   string
	}{
		{3900000, "idr", "Rp3.900.000"},
		{29.654, "usd", "$29,65"},
		{1234.56, "float", "1.234,6"},
		{-1500, "int", "-1.500"},
		{0, "int", "0"},
	} {
		if got := formatValue(tc.v, tc.format); got != tc.want {
			t.Fatalf("formatValue(%v, %s) = %q, want %q", tc.v, tc.format, got, tc.want)
		}
	}
	if got := formatTick(1500000, "idr"); got != "Rp1,5jt" {
		t.Fatalf("tick %q", got)
	}
}

// An agent's orq-panel block shows as a panel in the transcript, and a
// broken one says why instead of disappearing.
func TestPanelBlockInAgentReply(t *testing.T) {
	a, _ := newTestApp(fakeRunner{name: "claude"})
	ch := a.cur()
	ch.add(roleUser, "pendapatan?", "")
	ch.add(roleAssistant, "Ini ringkasannya:\n\n```orq-panel\n"+sampleBoard+"\n```\n\nSumber: replica.", "")
	ch.add(roleAssistant, "```orq-panel\n{\"type\": \"pie\"}\n```", "")
	tt := ui.NewTester(a.view, 1280, 1400)
	for _, want := range []string{"PENDAPATAN TOTAL", "Rp3.900.000", "PEMBELIAN PER MINGGU", "Pembeli baru", "ab•••@gmail.com", "Habis 7 hari", "Sumber: replica."} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	if tt.HasText(`"type": "stats"`) {
		t.Fatal("panel JSON shown as code")
	}
	found := false
	for _, s := range tt.Texts() {
		if strings.HasPrefix(s, "Panel tidak bisa ditampilkan") {
			found = true
		}
	}
	if !found {
		t.Fatalf("broken panel not explained: %v", tt.Texts())
	}
}

// A board runs its command, keeps the result on disk for the next start,
// and keeps showing the last good result when a refresh fails.
func TestBoardRefreshCacheAndFailure(t *testing.T) {
	a, h := newTestApp(agent.Runners()...)
	dir := t.TempDir()
	a.dbPath = filepath.Join(dir, "data", "orqestra.db")
	ctxDir := filepath.Join(dir, "ctx")
	os.MkdirAll(ctxDir, 0o700)
	os.WriteFile(filepath.Join(ctxDir, manifestFile), []byte(`{"version": 1, "boards": [{"id": "bisnis", "title": "Analitik bisnis", "command": "make-board"}]}`), 0o600)
	a.ops.projects = append(a.ops.projects, store.Project{ID: "p1", Name: "Globex Analytics", ContextDir: ctxDir})
	var gotDir string
	out, fail := sampleBoard, error(nil)
	a.runBoard = func(_ context.Context, command, d string) (string, string, error) {
		gotDir = d
		if command != "make-board" {
			t.Errorf("command %q", command)
		}
		return out, "Warning: Permanently added host", fail
	}
	until := func(done func() bool) {
		for !done() {
			h.next(t)
		}
	}
	a.loadManifests()
	until(func() bool { return a.rt("p1").m != nil })
	nav := a.boardNav()
	if len(nav) != 1 || nav[0].label != "Globex Analytics · Analitik bisnis" {
		t.Fatalf("nav %+v", nav)
	}
	a.navigate(nav[0].r)
	b := a.rt("p1").board("bisnis")
	until(func() bool { return b.doc != nil || b.err != "" })
	if b.err != "" || gotDir != ctxDir {
		t.Fatalf("err %q dir %q", b.err, gotDir)
	}
	tt := ui.NewTester(a.view, 1440, 900)
	for _, want := range []string{"Globex Analytics", "Rp3.900.000", "Perbarui", "Ubah dengan agent"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q: %v", want, tt.Texts())
		}
	}
	cache := boardCachePath(a.dbPath, "p1", "bisnis")
	if st, err := os.Stat(cache); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("cache %v %v", st, err)
	}

	// A failed refresh keeps the last good board and says what failed.
	out, fail = "", errors.New("exit status 255")
	_, def, _ := a.boardDef(a.route.id)
	a.refreshBoard("p1", def)
	until(func() bool { return !b.running })
	if b.doc == nil || !strings.Contains(b.err, "exit status 255") {
		t.Fatalf("doc %v err %q", b.doc != nil, b.err)
	}
	tt.Frame()
	if !tt.HasText("GAGAL MEMPERBARUI") || !tt.HasText("Rp3.900.000") {
		t.Fatalf("failure view: %v", tt.Texts())
	}

	// Output that is not a panel document is an error, not a blank board.
	out, fail = "psql: hello", nil
	a.refreshBoard("p1", def)
	until(func() bool { return !b.running })
	if !strings.Contains(b.err, "bukan panel") {
		t.Fatalf("err %q", b.err)
	}

	// Another start reads the cached board before running anything.
	a2, h2 := newTestApp(agent.Runners()...)
	a2.dbPath = a.dbPath
	a2.ops.projects = a.ops.projects
	ran := false
	a2.runBoard = func(context.Context, string, string) (string, string, error) { ran = true; return sampleBoard, "", nil }
	a2.loadManifests()
	for a2.rt("p1").m == nil {
		h2.next(t)
	}
	a2.navigate(boardRoute("p1", "bisnis"))
	b2 := a2.rt("p1").board("bisnis")
	for b2.doc == nil {
		h2.next(t)
	}
	if ran {
		t.Fatal("a fresh cached board ran its command again")
	}
}

// The picker lists only the agents this device has; a chat already on a
// missing agent still shows it.
func TestModelPickerHidesMissingAgents(t *testing.T) {
	missing := agent.ACP{IDv: "ghost", NameV: "Ghost", Bin: "orq-no-such-agent"}
	a, _ := newTestApp(fakeRunner{name: "claude"}, missing)
	for _, mc := range a.modelChoices("") {
		if mc.agent == 1 {
			t.Fatal("missing agent listed")
		}
	}
	a.cur().agent = 1
	found := false
	for _, mc := range a.modelChoices("") {
		found = found || mc.agent == 1
	}
	if !found {
		t.Fatal("current chat's agent hidden")
	}
}
