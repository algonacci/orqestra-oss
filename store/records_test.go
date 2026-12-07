package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// server is the sync server's records table in miniature: newer Updated wins,
// and every kept write gets the next rev.
type server struct {
	recs map[string]Record
	revs map[string]int
	rev  int
	seen map[*Store]int // each device's cursor
}

func newServer() *server {
	return &server{recs: map[string]Record{}, revs: map[string]int{}, seen: map[*Store]int{}}
}

func (sv *server) push(t *testing.T, s *Store) int {
	t.Helper()
	recs, err := s.PendingRecords(1000)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		if old, ok := sv.recs[r.Kind+"/"+r.ID]; !ok || r.Updated > old.Updated {
			sv.rev++
			sv.recs[r.Kind+"/"+r.ID], sv.revs[r.Kind+"/"+r.ID] = r, sv.rev
		}
	}
	if err := s.ClearPending(recs); err != nil {
		t.Fatal(err)
	}
	return len(recs)
}

// pull is what s has not seen yet.
func (sv *server) pull(s *Store) []Record {
	var out []Record
	for k, r := range sv.recs {
		if sv.revs[k] > sv.seen[s] {
			out = append(out, r)
		}
	}
	sv.seen[s] = sv.rev
	return out
}

func domainByKey(t *testing.T, s *Store, key string) Domain {
	t.Helper()
	ds, err := s.Domains()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range ds {
		if d.Key == key {
			return d
		}
	}
	t.Fatalf("no domain %s", key)
	return Domain{}
}

func TestRecordsFollowTheAccount(t *testing.T) {
	mac, _ := testStore(t)
	laptop, _ := testStore(t)
	sv := newServer()

	// The Mac has the real data: an entity in Development, a session linked
	// to it, a finished run and an event.
	dev := domainByKey(t, mac, "development")
	ent := Entity{ID: NewID(), Name: "Acme Group", ContextDir: "/mac/alice/notes/Acme-Group", Domains: []string{dev.ID}}
	if err := mac.SaveEntity(ent); err != nil {
		t.Fatal(err)
	}
	run := Run{ID: NewID(), SessionID: "s1", Runtime: "claude", Prompt: "hi", Started: time.UnixMilli(1000)}
	if err := mac.StartRun(run); err != nil {
		t.Fatal(err)
	}
	if n, _ := mac.PendingCount(); n != len(SeedDomains)+1 { // seeds and the entity; the run is still running
		t.Fatalf("pending before the run ends: %d", n)
	}
	run.Status, run.CostUSD, run.Ended = "done", 0.25, time.UnixMilli(2000)
	if err := mac.FinishRun(run); err != nil {
		t.Fatal(err)
	}
	if err := mac.Append(Event{ID: NewID(), Kind: "entity.created", Actor: mac.Owner, Summary: "Acme", At: time.UnixMilli(1500)}); err != nil {
		t.Fatal(err)
	}

	// First sync of the Mac: nothing on the server, every row goes up.
	if _, err := mac.ApplyRecords(nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := mac.MarkAllPending(); err != nil {
		t.Fatal(err)
	}
	if n := sv.push(t, mac); n != 8+1+1+1 { // domains, the entity, the run, the event
		t.Fatalf("pushed %d", n)
	}

	// laptop joins: pull and apply first, then send its own rows. Seeded
	// domains with the same key settle on the smaller ID on both devices.
	oldDev := domainByKey(t, laptop, "development").ID
	toLaptop := func(d string) string { return strings.Replace(d, "/mac/alice/", "/linux/alice/", 1) }
	got, err := laptop.ApplyRecords(sv.pull(laptop), toLaptop)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Kinds["entity"] || !got.Kinds["run"] {
		t.Fatalf("applied %+v", got)
	}
	if err := laptop.MarkAllPending(); err != nil {
		t.Fatal(err)
	}

	for round := 0; round < 3; round++ {
		sv.push(t, laptop)
		if _, err := mac.ApplyRecords(sv.pull(mac), nil); err != nil {
			t.Fatal(err)
		}
		sv.push(t, mac)
		if _, err := laptop.ApplyRecords(sv.pull(laptop), toLaptop); err != nil {
			t.Fatal(err)
		}
	}
	want := min(oldDev, dev.ID)
	for _, s := range []*Store{mac, laptop} {
		ds, _ := s.Domains()
		if len(ds) != len(SeedDomains) || domainByKey(t, s, "development").ID != want {
			t.Fatalf("domains not merged: %+v", ds)
		}
	}
	es, _ := laptop.Entities()
	if len(es) != 1 || es[0].ID != ent.ID || es[0].ContextDir != "/linux/alice/notes/Acme-Group" ||
		len(es[0].Domains) != 1 || es[0].Domains[0] != want {
		t.Fatalf("entity %+v", es)
	}
	runs, _ := laptop.RunsSince(time.UnixMilli(0))
	if len(runs) != 1 || runs[0].CostUSD != 0.25 {
		t.Fatalf("runs %+v", runs)
	}
	ev, _ := laptop.RecentEvents(10)
	if len(ev) != 1 || ev[0].Actor != laptop.Owner {
		t.Fatalf("events %+v", ev)
	}
	// Once settled, applying again is not a change of laptop's own.
	if _, err := laptop.ApplyRecords(sv.pull(laptop), toLaptop); err != nil {
		t.Fatal(err)
	}
	if n, _ := laptop.PendingCount(); n != 0 {
		recs, _ := laptop.PendingRecords(100)
		t.Fatalf("echo: %d pending %+v", n, recs)
	}
	// A session link saved with the old ID lands on the merged one.
	err = laptop.SaveSessions(Sessions{List: []Session{{ID: "s1", LocalID: 1, Runtime: "claude", Doc: []byte(`{}`),
		Domains: []string{max(oldDev, dev.ID)}, Entities: []string{ent.ID, "not-here-yet"}}}})
	if err != nil {
		t.Fatal(err)
	}
	ss, _ := laptop.LoadSessions()
	if l := ss.List[0]; len(l.Domains) != 1 || l.Domains[0] != want || len(l.Entities) != 1 {
		t.Fatalf("links %+v %+v", l.Domains, l.Entities)
	}

	// laptop renames a domain later; the Mac renamed it earlier but had not
	// synced. The newer one wins on both devices.
	ad := domainByKey(t, laptop, "sales")
	ad.Name = "Sales (laptop)"
	laptop.now = func() time.Time { return time.Now().Add(time.Hour) }
	if err := laptop.SaveDomain(ad); err != nil {
		t.Fatal(err)
	}
	md := domainByKey(t, mac, "sales")
	md.Name = "Sales (mac)"
	if err := mac.SaveDomain(md); err != nil {
		t.Fatal(err)
	}
	sv.push(t, laptop)
	sv.push(t, mac) // older: the server keeps laptop's
	if _, err := mac.ApplyRecords(sv.pull(mac), nil); err != nil {
		t.Fatal(err)
	}
	if md = domainByKey(t, mac, "sales"); md.Name != "Sales (laptop)" {
		t.Fatalf("mac kept %q", md.Name)
	}
	// A local change newer than what arrives is kept and still pending.
	mac.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	md.Description = "klien"
	if err := mac.SaveDomain(md); err != nil {
		t.Fatal(err)
	}
	if _, err := mac.ApplyRecords(sv.pull(mac), nil); err != nil {
		t.Fatal(err)
	}
	if md = domainByKey(t, mac, "sales"); md.Description != "klien" {
		t.Fatal("older server copy overwrote a newer local change")
	}
	if n, _ := mac.PendingCount(); n != 1 {
		t.Fatalf("pending %d", n)
	}
	// Entities travel like domains: the Mac's later rename reaches laptop.
	mac.now = func() time.Time { return time.Now().Add(3 * time.Hour) }
	mine, _ := mac.Entities()
	mine[0].Name = "Acme (mac)"
	if err := mac.SaveEntity(mine[0]); err != nil {
		t.Fatal(err)
	}
	sv.push(t, mac)
	if _, err := laptop.ApplyRecords(sv.pull(laptop), toLaptop); err != nil {
		t.Fatal(err)
	}
	if es, _ := laptop.Entities(); es[0].Name != "Acme (mac)" {
		t.Fatalf("entity rename did not travel: %q", es[0].Name)
	}
}

// An existing database (v4) keeps every row through the sync migration;
// nothing is queued until a first sync marks it, and a device that does not
// sync drops what the triggers queue.
func TestSyncMigrationKeepsExistingData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orqestra.db")
	real, _ := migrations()
	old := fstest.MapFS{}
	for _, m := range real[:4] {
		old[fmt.Sprintf("migrations/%04d_%s.sql", m.version, m.name)] = &fstest.MapFile{Data: []byte(m.sql)}
	}
	migrationSource = old
	defer func() { migrationSource = migrationFS }()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SaveClient(Client{ID: "c1", Name: "Client"}); err != nil {
		t.Fatal(err)
	}
	p := Project{ID: NewID(), Name: "Site", Client: "c1"}
	if err := s.SaveProject(p); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveTask(Task{ID: NewID(), Title: "Ship", Status: "todo", Project: p.ID}); err != nil {
		t.Fatal(err)
	}
	s.Close()

	migrationSource = migrationFS
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if v, _ := s2.Version(); v != len(real) {
		t.Fatalf("version %d", v)
	}
	ps, _ := s2.Projects()
	ts, _ := s2.Tasks()
	if len(ps) != 1 || ps[0].Client != "c1" || len(ts) != 1 {
		t.Fatalf("data lost: %+v %+v", ps, ts)
	}
	if n, _ := s2.PendingCount(); n != 0 {
		t.Fatalf("pending right after migrating: %d", n)
	}
	if err := s2.MarkAllPending(); err != nil {
		t.Fatal(err)
	}
	recs, _ := s2.PendingRecords(100)
	kinds := map[string]int{}
	for _, r := range recs {
		kinds[r.Kind]++
	}
	if kinds["project"] != 1 || kinds["task"] != 1 || kinds["domain"] != len(SeedDomains) {
		t.Fatalf("first sync would send %v", kinds)
	}
	if err := s2.ForgetSyncState(); err != nil {
		t.Fatal(err)
	}
	if n, _ := s2.PendingCount(); n != 0 {
		t.Fatalf("pending after forget: %d", n)
	}
}

// MR-004: a phone is no principal; its event keeps actor mobile:<device_id>
// locally and in the record other devices get.
func TestMobileActorEvent(t *testing.T) {
	s, _ := testStore(t)
	if err := s.Append(Event{ID: NewID(), Kind: "approval.approved", Actor: MobileActor + "d9", Summary: "Bash", At: time.UnixMilli(5)}); err != nil {
		t.Fatal(err)
	}
	ev, _ := s.RecentEvents(1)
	if len(ev) != 1 || ev[0].Actor != "mobile:d9" {
		t.Fatalf("events %+v", ev)
	}
	recs, _ := s.PendingRecords(100)
	for _, r := range recs {
		if r.Kind == "event" && !strings.Contains(string(r.Body), `"actor":"mobile:d9"`) {
			t.Fatalf("record %s", r.Body)
		}
	}
}

func TestInboxMigrationKeepsExistingRowsAndSyncsNewKinds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "orqestra.db")
	real, err := migrations()
	if err != nil {
		t.Fatal(err)
	}
	old := fstest.MapFS{}
	for _, m := range real[:5] {
		old[fmt.Sprintf("migrations/%04d_%s.sql", m.version, m.name)] = &fstest.MapFile{Data: []byte(m.sql)}
	}
	migrationSource = old
	defer func() { migrationSource = migrationFS }()
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if err := s.AddInbox(InboxItem{ID: "existing", Kind: "run_failed", Created: now}); err != nil {
		s.Close()
		t.Fatal(err)
	}
	s.Close()

	migrationSource = migrationFS
	s, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	items, err := s.OpenInbox()
	if err != nil || len(items) != 1 || items[0].ID != "existing" {
		t.Fatalf("pre-migration data changed: %+v, %v", items, err)
	}
	if err := s.AddInbox(InboxItem{ID: "new", Kind: "note", Created: now}); err != nil {
		t.Fatal(err)
	}
	sv := newServer()
	sv.push(t, s)
	peer, err := Open(filepath.Join(t.TempDir(), "peer.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	if _, err := peer.ApplyRecords(sv.pull(peer), func(path string) string { return path }); err != nil {
		t.Fatal(err)
	}
	items, err = peer.OpenInbox()
	if err != nil || len(items) != 2 {
		t.Fatalf("could not sync migrated Inbox: %+v, %v", items, err)
	}
}
