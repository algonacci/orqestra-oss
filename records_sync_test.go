package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/algonacci/orqestra-oss/store"
)

// settle runs UI updates until none arrive for a while (a sync round hops
// between the UI thread, the writer and the network several times).
func (h *fakeHost) settle(t *testing.T) {
	t.Helper()
	for {
		select {
		case fn := <-h.updates:
			fn()
		case <-time.After(1500 * time.Millisecond):
			return
		}
	}
}

func storedApp(t *testing.T, base, token, device string) (*app, *fakeHost, *store.Store) {
	t.Helper()
	a, h := newTestApp(fakeRunner{name: "claude"})
	st, err := store.Open(filepath.Join(t.TempDir(), "orqestra.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := a.loadOps(st); err != nil {
		t.Fatal(err)
	}
	a.loadLinksState(st)
	a.record = func(fn func(*store.Store) error) {
		if err := fn(st); err != nil {
			t.Error(err)
		}
	}
	a.after = func(time.Duration, func()) {}
	a.sync = cloudsync.New(cloudsync.Config{URL: base, Device: device, Token: token})
	return a, h, st
}

func signInForTest(t *testing.T, base, email string) string {
	t.Helper()
	ctx := context.Background()
	r, err := cloudsync.StartLogin(ctx, base, email, "records-e2e")
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Get(base + "/dev/outbox?email=" + url.QueryEscape(email))
	if err != nil {
		t.Fatal(err)
	}
	mail, _ := io.ReadAll(res.Body)
	res.Body.Close()
	tok := regexp.MustCompile(`verify\?t=([a-f0-9]{64})`).FindStringSubmatch(string(mail))
	if tok == nil {
		t.Fatalf("no link in mail: %s", mail)
	}
	if _, err := http.PostForm(base+"/auth/verify", url.Values{"t": {tok[1]}}); err != nil {
		t.Fatal(err)
	}
	token, _, err := cloudsync.PollLogin(ctx, base, r)
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// Against a real sync server with a fresh database (docs/sync.md), e.g.
// ORQ_AUTH_URL=http://localhost:8799 ORQ_AUTH_EMAIL=owner@example.invalid
// go test -run WorkerRecords .
// The Mac has entities, a session linked to one, a finished run; laptop is a
// fresh install. After a round each, laptop has all of it, its seeded domains
// merged into the same IDs, and a rename on laptop comes back to the Mac.
func TestWorkerRecordsEndToEnd(t *testing.T) {
	base, email := os.Getenv("ORQ_AUTH_URL"), os.Getenv("ORQ_AUTH_EMAIL")
	if base == "" || email == "" {
		t.Skip("ORQ_AUTH_URL/ORQ_AUTH_EMAIL not set")
	}
	token := signInForTest(t, base, email)
	mac, mh, macDB := storedApp(t, base, token, "desktop")
	laptop, lh, laptopDB := storedApp(t, base, token, "laptop")

	// Real data on the Mac.
	mac.forms.entityName = "Acme Group"
	mac.addEntity()
	ent := mac.ops.entities[0]
	dev := mac.ops.domains[2]
	ent.Domains = []string{dev.ID}
	ent.ContextDir = "/home/bob/notes/Acme-Group"
	_ = mac.saveEntity(ent, "entity.updated", "Domain entitas diubah")
	ch := mac.cur()
	ch.title = "Komplain HR"
	ch.add(roleUser, "absensi error", "")
	ch.add(roleAssistant, "dicek", "")
	ch.turns, ch.updated = 1, time.Now()
	ch.entities, ch.domains = []string{ent.ID}, []string{dev.ID}
	run := store.Run{ID: store.NewID(), SessionID: ch.uid, Runtime: "claude", Prompt: "absensi", Started: time.Now().Add(-time.Minute)}
	_ = macDB.StartRun(run)
	run.Status, run.CostUSD, run.Ended = "done", 0.42, time.Now()
	_ = macDB.FinishRun(run)

	mac.pull()
	mh.settle(t)
	if mac.rec.running || mac.syncStatus == "" || regexp.MustCompile(`gagal|masuk`).MatchString(mac.syncStatus) {
		t.Fatalf("mac round: running %v status %q", mac.rec.running, mac.syncStatus)
	}
	if n, _ := macDB.PendingCount(); n != 0 {
		t.Fatalf("mac still has %d pending", n)
	}

	// laptop: first sync pulls the chat and every record.
	laptop.pull()
	lh.settle(t)
	if len(laptop.ops.entities) != 1 || laptop.ops.entities[0].ID != ent.ID {
		t.Fatalf("laptop entities %+v (status %q)", laptop.ops.entities, laptop.syncStatus)
	}
	home, _ := os.UserHomeDir()
	if got := laptop.ops.entities[0].ContextDir; got != filepath.Join(home, "notes/Acme-Group") {
		t.Fatalf("context dir %q", got)
	}
	var got *chat
	for _, c := range laptop.chats {
		if c.uid == ch.uid {
			got = c
		}
	}
	if got == nil || len(got.entities) != 1 || got.entities[0] != ent.ID || len(got.domains) != 1 {
		t.Fatalf("session context on laptop: %+v", got)
	}
	runs, _ := laptopDB.RunsSince(time.Now().Add(-time.Hour))
	if len(runs) != 1 || runs[0].CostUSD != 0.42 {
		t.Fatalf("runs on laptop %+v", runs)
	}
	// Domains settle on one ID per key on both devices, links included.
	mac.pull()
	mh.settle(t)
	laptop.pull()
	lh.settle(t)
	for i := range laptop.ops.domains {
		if laptop.ops.domains[i].ID != mac.ops.domains[i].ID {
			t.Fatalf("domain %s: laptop %s mac %s", laptop.ops.domains[i].Key, laptop.ops.domains[i].ID, mac.ops.domains[i].ID)
		}
	}
	if len(got.domains) != 1 || got.domains[0] != mac.ops.domains[2].ID || ch.domains[0] != mac.ops.domains[2].ID {
		t.Fatalf("session domain laptop %v mac %v want %s", got.domains, ch.domains, mac.ops.domains[2].ID)
	}

	// A rename on laptop reaches the Mac.
	e := laptop.ops.entities[0]
	e.Name = "Acme Group (HR)"
	time.Sleep(5 * time.Millisecond)
	_ = laptop.saveEntity(e, "entity.updated", "Nama entitas diubah")
	laptop.pull()
	lh.settle(t)
	mac.pull()
	mh.settle(t)
	if mac.ops.entities[0].Name != "Acme Group (HR)" {
		t.Fatalf("rename did not reach the Mac: %q (status %q)", mac.ops.entities[0].Name, mac.syncStatus)
	}
}

// fakeRecords is the sync server's chats and records as far as a records
// round uses them: newer updated_ms wins, every kept write gets the next rev.
type fakeRecords struct {
	mu   sync.Mutex
	rev  int64
	recs map[string]cloudsync.Record
	revs map[string]int64
}

func (f *fakeRecords) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/v1/chats":
		json.NewEncoder(w).Encode(map[string]any{"chats": []any{}, "leases": []any{}, "now": 1})
	case r.URL.Path == "/v1/records" && r.Method == http.MethodGet:
		since, _ := strconv.ParseInt(r.URL.Query().Get("since"), 10, 64)
		var out []cloudsync.Record
		for k, rec := range f.recs {
			if f.revs[k] > since {
				out = append(out, rec)
			}
		}
		sort.Slice(out, func(i, j int) bool { return f.revs[out[i].Kind+out[i].ID] < f.revs[out[j].Kind+out[j].ID] })
		json.NewEncoder(w).Encode(cloudsync.RecordPage{WS: "w1", Rev: f.rev, Records: out})
	case r.URL.Path == "/v1/records":
		var in struct {
			Device  string             `json:"device"`
			Records []cloudsync.Record `json:"records"`
		}
		json.NewDecoder(r.Body).Decode(&in)
		for _, rec := range in.Records {
			k := rec.Kind + rec.ID
			if old, ok := f.recs[k]; ok && old.UpdatedMs > rec.UpdatedMs {
				continue
			}
			f.rev++
			rec.Device = in.Device
			f.recs[k], f.revs[k] = rec, f.rev
		}
		io.WriteString(w, `{}`)
	default:
		io.WriteString(w, `{}`)
	}
}

// Records through the app: an entity, a project with a session linked to
// it, and a task made on one device reach a fresh one, whose seeded domains
// settle on the same IDs; a later rename comes back.
func TestRecordsSyncBetweenApps(t *testing.T) {
	f := &fakeRecords{recs: map[string]cloudsync.Record{}, revs: map[string]int64{}}
	srv := httptest.NewServer(f)
	defer srv.Close()
	mac, mh, macDB := storedApp(t, srv.URL, "t", "desktop")
	laptop, lh, _ := storedApp(t, srv.URL, "t", "laptop")

	mac.forms.entityName = "Acme Group"
	mac.addEntity()
	ent := mac.ops.entities[0]
	mac.forms.projectName = "Site"
	mac.addProject()
	pr := mac.ops.projects[0]
	if err := macDB.SaveTask(store.Task{ID: store.NewID(), Title: "Ship it", Status: "todo", Project: pr.ID}); err != nil {
		t.Fatal(err)
	}
	ch := mac.cur()
	ch.title = "Plan"
	ch.add(roleUser, "plan the site", "")
	ch.turns, ch.updated = 1, time.Now()
	ch.entities, ch.projects = []string{ent.ID}, []string{pr.ID}

	mac.pull()
	mh.settle(t)
	if n, _ := macDB.PendingCount(); n != 0 || mac.syncWarn {
		t.Fatalf("mac still has %d pending (status %q)", n, mac.syncStatus)
	}
	laptop.pull()
	lh.settle(t)
	if len(laptop.ops.entities) != 1 || laptop.ops.entities[0].ID != ent.ID {
		t.Fatalf("laptop entities %+v (status %q)", laptop.ops.entities, laptop.syncStatus)
	}
	if p, i := laptop.projectByID(pr.ID); i < 0 || p.Name != "Site" {
		t.Fatalf("laptop projects %+v", laptop.ops.projects)
	}
	if len(laptop.ops.tasks) != 1 || laptop.ops.tasks[0].Project != pr.ID {
		t.Fatalf("laptop tasks %+v", laptop.ops.tasks)
	}
	if w := laptop.rec.waiting[ch.uid]; len(w.Projects) != 1 || w.Projects[0] != pr.ID {
		t.Fatalf("session links for a chat not here yet: %+v", laptop.rec.waiting)
	}
	mac.pull()
	mh.settle(t)
	for i := range laptop.ops.domains {
		if laptop.ops.domains[i].ID != mac.ops.domains[i].ID {
			t.Fatalf("domain %s: laptop %s mac %s", laptop.ops.domains[i].Key, laptop.ops.domains[i].ID, mac.ops.domains[i].ID)
		}
	}

	e := laptop.ops.entities[0]
	e.Name = "Acme Group (HR)"
	time.Sleep(5 * time.Millisecond)
	_ = laptop.saveEntity(e, "entity.updated", "x")
	laptop.pull()
	lh.settle(t)
	mac.pull()
	mh.settle(t)
	if mac.ops.entities[0].Name != "Acme Group (HR)" {
		t.Fatalf("rename did not come back: %q (status %q)", mac.ops.entities[0].Name, mac.syncStatus)
	}
}
