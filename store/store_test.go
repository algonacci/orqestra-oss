package store

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"testing/fstest"
	"time"
)

func testStore(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "orqestra.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func TestOpenMigratesAndSeedsOnce(t *testing.T) {
	s, path := testStore(t)
	all, _ := migrations()
	v, err := s.Version()
	if err != nil || v != len(all) {
		t.Fatalf("version %d %v", v, err)
	}
	ds, err := s.Domains()
	if err != nil || len(ds) != len(SeedDomains) {
		t.Fatalf("domains %d %v", len(ds), err)
	}
	// The owner edits the seed: renames one, archives another.
	ds[0].Name = "Penjualan"
	ds[1].Archived = time.Now()
	for _, d := range ds[:2] {
		if err := s.SaveDomain(d); err != nil {
			t.Fatal(err)
		}
	}
	org, ws := s.Org, s.Workspace
	s.Close()

	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if s2.Org != org || s2.Workspace != ws {
		t.Fatal("seed IDs changed on reopen")
	}
	ds2, _ := s2.Domains()
	if len(ds2) != len(SeedDomains) || ds2[0].Name != "Penjualan" || ds2[1].Archived.IsZero() {
		t.Fatalf("seed re-applied over owner edits: %+v", ds2[:2])
	}
}

func TestNewerSchemaRefused(t *testing.T) {
	s, path := testStore(t)
	if _, err := s.db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(path); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("got %v", err)
	}
}

func TestBackupBeforePendingMigration(t *testing.T) {
	s, path := testStore(t)
	s.SetMeta("probe", "old")
	s.Close()
	real, _ := migrations()
	src := fstest.MapFS{}
	for _, m := range real {
		src[fmt.Sprintf("migrations/%04d_%s.sql", m.version, m.name)] = &fstest.MapFile{Data: []byte(m.sql)}
	}
	next := len(real) + 1
	src[fmt.Sprintf("migrations/%04d_probe.sql", next)] = &fstest.MapFile{Data: []byte(`UPDATE meta SET value = 'new' WHERE key = 'probe';`)}
	migrationSource = src
	defer func() { migrationSource = migrationFS }()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if v, _ := s2.Version(); v != next || s2.Meta("probe") != "new" {
		t.Fatalf("v%d %q", v, s2.Meta("probe"))
	}
	migrationSource = migrationFS // the backup is read by the current app
	bak, err := Open(fmt.Sprintf("%s.bak-v%d", path, len(real)))
	if err != nil {
		t.Fatal(err)
	}
	defer bak.Close()
	if bak.Meta("probe") != "old" {
		t.Fatalf("backup holds %q", bak.Meta("probe"))
	}
}

// A v1 database (as installed 23 Nov) gains the entity workspace columns
// without losing rows.
func TestMigrateV1ToV2KeepsEntities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orqestra.db")
	real, _ := migrations()
	migrationSource = fstest.MapFS{"migrations/0001_core.sql": {Data: []byte(real[0].sql)}}
	defer func() { migrationSource = migrationFS }()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	// Written as the v1 app wrote it: the new columns do not exist yet.
	if _, err := s.db.Exec(`INSERT INTO entities(id, organization_id, home_workspace_id, name, slug, created_at, updated_at) VALUES ('e1', ?, ?, 'Acme Group', 'acme-group', 1, 1)`, s.Org, s.Workspace); err != nil {
		t.Fatal(err)
	}
	s.Close()
	migrationSource = migrationFS
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	es, err := s2.Entities()
	if err != nil || len(es) != 1 || es[0].Name != "Acme Group" || es[0].ContextDir != "" {
		t.Fatalf("%+v %v", es, err)
	}
	es[0].ContextDir, es[0].MainSession = "/x/Acme Group", "s-1"
	if err := s2.SaveEntity(es[0]); err != nil {
		t.Fatal(err)
	}
	es, _ = s2.Entities()
	if es[0].ContextDir != "/x/Acme Group" || es[0].MainSession != "s-1" {
		t.Fatalf("%+v", es[0])
	}
	if st, err := os.Stat(path + ".bak-v1"); err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
		t.Fatalf("backup before migrating v1: %v %v", err, st)
	}
}

func TestEventsAreAppendOnly(t *testing.T) {
	s, _ := testStore(t)
	if err := s.Append(Event{ID: NewID(), Kind: "test", Summary: "a", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`UPDATE events SET summary = 'b'`); err == nil {
		t.Fatal("update allowed")
	}
	if _, err := s.db.Exec(`DELETE FROM events`); err == nil {
		t.Fatal("delete allowed")
	}
	ev, _ := s.RecentEvents(5)
	if len(ev) != 1 || ev[0].Summary != "a" {
		t.Fatalf("%+v", ev)
	}
}

func TestOnePrimaryEntityPerProject(t *testing.T) {
	s, _ := testStore(t)
	a, b := Entity{ID: NewID(), Name: "Alpha"}, Entity{ID: NewID(), Name: "Beta"}
	for _, e := range []Entity{a, b} {
		if err := s.SaveEntity(e); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SaveEntity(Entity{ID: NewID(), Name: "alpha"}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("duplicate slug: %v", err)
	}
	p := NewID()
	now := time.Now().UnixMilli()
	if _, err := s.db.Exec(`INSERT INTO projects(id, workspace_id, name, created_at, updated_at) VALUES (?, ?, 'P', ?, ?)`, p, s.Workspace, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO project_entities VALUES (?, ?, 'primary')`, p, a.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO project_entities VALUES (?, ?, 'primary')`, p, b.ID); err == nil {
		t.Fatal("second primary allowed")
	}
	if _, err := s.db.Exec(`INSERT INTO project_entities VALUES (?, ?, 'participant')`, p, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO project_entities VALUES (?, 'missing', 'participant')`, p); err == nil {
		t.Fatal("foreign keys are off")
	}
	c, err := s.Counts()
	if err != nil || c.ActiveProjects != 1 {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestSessionsRoundTripAndLinks(t *testing.T) {
	s, path := testStore(t)
	ents := []Entity{{ID: NewID(), Name: "Alpha"}}
	if err := s.SaveEntity(ents[0]); err != nil {
		t.Fatal(err)
	}
	ds, _ := s.Domains()
	at := time.UnixMilli(time.Now().UnixMilli())
	snap := Sessions{Active: 2, Tombstones: map[string]Tombstone{"gone": {At: at.UTC(), Synced: true}}, List: []Session{
		{ID: "s2", LocalID: 2, Runtime: "claude", Title: "dua", Updated: at, Doc: []byte(`{"id":2}`), Entities: []string{ents[0].ID}, Domains: []string{ds[2].ID}},
		{ID: "s1", LocalID: 1, Runtime: "opencode", Title: "satu", Updated: at, Doc: []byte(`{"id":1}`), Running: true, CostUSD: 0.5},
	}}
	if err := s.SaveSessions(snap); err != nil {
		t.Fatal(err)
	}
	// Reorder, change one, drop one: unchanged rows are skipped, the rest lands.
	snap.List = []Session{snap.List[0]}
	snap.List[0].Title, snap.List[0].Doc = "dua!", []byte(`{"id":2,"x":1}`)
	if err := s.SaveSessions(snap); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	got, err := s2.LoadSessions()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.List) != 1 || got.List[0].Title != "dua!" || string(got.List[0].Doc) != `{"id":2,"x":1}` || got.Active != 2 {
		t.Fatalf("%+v", got)
	}
	if len(got.List[0].Entities) != 1 || len(got.List[0].Domains) != 1 {
		t.Fatalf("links lost: %+v", got.List[0])
	}
	if tb := got.Tombstones["gone"]; !tb.Synced || !tb.At.Equal(at) {
		t.Fatalf("tombstone %+v", got.Tombstones)
	}
	// Local IDs swap between two sessions without tripping the unique index.
	got.List = append(got.List, Session{ID: "s3", LocalID: 3, Runtime: "pi", Updated: at, Doc: []byte(`{}`)})
	got.List[0].LocalID, got.List[1].LocalID = 3, 2
	if err := s2.SaveSessions(got); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverClosesOpenWork(t *testing.T) {
	s, _ := testStore(t)
	now := time.Now()
	if err := s.StartRun(Run{ID: "r1", SessionID: "s", Runtime: "claude", Started: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.RequestApproval(Approval{ID: "a1", SourceKind: "agent_run", SourceID: "r1", Tool: "Bash", Requested: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.AddInbox(InboxItem{ID: "i1", Kind: "approval", SubjectKind: "approval", SubjectID: "a1", Title: "x", Created: now}); err != nil {
		t.Fatal(err)
	}
	n, err := s.Recover()
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	runs, _ := s.RunsSince(now.Add(-time.Minute))
	if len(runs) != 1 || runs[0].Status != "interrupted" {
		t.Fatalf("%+v", runs)
	}
	open, _ := s.OpenInbox()
	if len(open) != 0 {
		t.Fatalf("%+v", open)
	}
}

func TestFilesPrivate(t *testing.T) {
	s, path := testStore(t)
	if err := s.SetMeta("x", "y"); err != nil { // makes sure the WAL exists
		t.Fatal(err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		st, err := os.Stat(p)
		if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) {
			t.Fatalf("%s: %v %v", p, st, err)
		}
	}
}

func TestProjectsAndSessionLinks(t *testing.T) {
	s, _ := testStore(t)
	if err := s.SaveEntity(Entity{ID: "acme", Name: "Acme Group"}); err != nil {
		t.Fatal(err)
	}
	ds, _ := s.Domains()
	p := Project{ID: "acme-hr", Name: "Acme HR", Entity: "acme", Domains: []string{ds[2].ID, ds[7].ID}, ContextDir: "/ctx"}
	if err := s.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	ps, err := s.Projects()
	if err != nil || len(ps) != 1 || ps[0].Entity != "acme" || ps[0].Status != "active" || len(ps[0].Domains) != 2 || ps[0].Domains[0] != ds[2].ID || ps[0].ContextDir != "/ctx" {
		t.Fatalf("%+v %v", ps, err)
	}
	if c, _ := s.Counts(); c.ActiveProjects != 1 {
		t.Fatalf("counts %+v", c)
	}
	snap := Sessions{Active: 1, Tombstones: map[string]Tombstone{}, List: []Session{{ID: "s1", LocalID: 1, Runtime: "claude", Updated: time.Now(), Doc: []byte(`{}`), Entities: []string{"acme"}, Projects: []string{"acme-hr"}}}}
	if err := s.SaveSessions(snap); err != nil {
		t.Fatal(err)
	}
	got, _ := s.LoadSessions()
	if len(got.List[0].Projects) != 1 || got.List[0].Projects[0] != "acme-hr" {
		t.Fatalf("%+v", got.List[0])
	}
}

// A path with "#", "?", "%" or spaces opens the file it names.
func TestOpenOddPath(t *testing.T) {
	name := "a#b?c %41 d"
	if runtime.GOOS == "windows" {
		name = "a#bc %41 d" // '?' is not a valid Windows filename character.
	}
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "orq#1.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("database not at its path: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Dir(dir))
	if len(entries) != 1 {
		t.Fatalf("stray files next to the folder: %v", entries)
	}
}
