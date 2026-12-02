package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"
)

func TestRelayClientRequests(t *testing.T) {
	type call struct {
		method, path string
		body         map[string]any
	}
	var calls []call
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		calls = append(calls, call{r.Method, r.URL.RequestURI(), body})
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/relay/approvals/ap-1/close":
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":"conflict","approval":{"id":"ap-1","state":"answered","decision":"allow","answered_by":"mobile:d9"}}`)
		case "/v1/relay/jobs/claim":
			io.WriteString(w, `{"job":null}`)
		case "/v1/relay/jobs":
			io.WriteString(w, `{"job":{"id":"j1","kind":"message","state":"pending","device":"desk"}}`)
		case "/v1/relay/jobs/j1/done":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"forbidden"}`)
		default:
			io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	c := New(Config{URL: srv.URL, Device: "desk", Token: "tok"})
	ctx := context.Background()

	if err := c.PublishApproval(ctx, RelayApproval{ID: "ap-1", ChatUID: "a1b2c3d4", Tool: "Bash", Summary: "ls", ExpiresMs: 5}); err != nil {
		t.Fatal(err)
	}
	if b := calls[0].body; calls[0].path != "/v1/relay/approvals" || b["device"] != "desk" || b["tool"] != "Bash" || b["expires_ms"] != 5.0 {
		t.Fatalf("publish %+v", calls[0])
	}
	err := c.CloseApproval(ctx, "ap-1", "answered_local", "deny")
	cf, ok := IsConflict(err)
	if !ok || cf.Approval == nil || cf.Approval.Decision != "allow" || cf.Approval.AnsweredBy != "mobile:d9" {
		t.Fatalf("close conflict: %v %+v", err, cf)
	}
	if b := calls[1].body; b["status"] != "answered_local" || b["decision"] != "deny" {
		t.Fatalf("close body %+v", b)
	}
	if j, err := c.ClaimJob(ctx); err != nil || j != nil {
		t.Fatalf("claim %v %+v", err, j)
	}
	if calls[2].body["device"] != "desk" {
		t.Fatalf("claim body %+v", calls[2].body)
	}
	j, err := c.CreateJob(ctx, RelayJob{ID: "j1", Kind: "message", ChatUID: "a1b2c3d4", Text: "hello"})
	if err != nil || j.State != "pending" || j.Device != "desk" {
		t.Fatalf("create %v %+v", err, j)
	}
	if _, has := calls[3].body["project_id"]; has {
		t.Fatalf("empty fields sent: %+v", calls[3].body)
	}
	if err := c.FinishJob(ctx, "j1", "", "folder missing"); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("done 403: %v", err)
	}
	if b := calls[4].body; b["status"] != "failed" || b["error"] != "folder missing" {
		t.Fatalf("done body %+v", b)
	}
}

// TestRelayWorker runs the relay's races against a real Worker (wrangler dev
// with relay.sql applied). It needs three owner device tokens: two desktops
// named ORQ_RELAY_DEVICE_A/B (their devices.name) and a phone, e.g.
//
//	ORQ_RELAY_URL=http://localhost:8799 ORQ_RELAY_A=… ORQ_RELAY_B=… ORQ_RELAY_PHONE=… \
//	ORQ_RELAY_DEVICE_A=desk ORQ_RELAY_DEVICE_B=laptop ORQ_RELAY_LEGACY=<SYNC_TOKEN> go test ./cloudsync -run RelayWorker
func TestRelayWorker(t *testing.T) {
	base := os.Getenv("ORQ_RELAY_URL")
	if base == "" {
		t.Skip("set ORQ_RELAY_URL and the ORQ_RELAY_* tokens")
	}
	ctx := context.Background()
	devA, devB := os.Getenv("ORQ_RELAY_DEVICE_A"), os.Getenv("ORQ_RELAY_DEVICE_B")
	a := New(Config{URL: base, Device: devA, Token: os.Getenv("ORQ_RELAY_A")})
	b := New(Config{URL: base, Device: devB, Token: os.Getenv("ORQ_RELAY_B")})
	phone := New(Config{URL: base, Device: "phone", Token: os.Getenv("ORQ_RELAY_PHONE")})
	stamp := time.Now().Format("150405.000000")

	// MR-009: the old shared token is refused.
	if tok := os.Getenv("ORQ_RELAY_LEGACY"); tok != "" {
		legacy := New(Config{URL: base, Device: devA, Token: tok})
		if _, err := legacy.OpenApprovals(ctx); !errors.Is(err, ErrNoAccount) {
			t.Fatalf("legacy token: %v", err)
		}
	}

	// MR-003: only allow or deny.
	ap := RelayApproval{ID: "ap-" + stamp, ChatUID: "a1b2c3d4-0000-4000-8000-000000000001", Tool: "Bash", Summary: "ls", ExpiresMs: time.Now().Add(time.Hour).UnixMilli()}
	if err := a.PublishApproval(ctx, ap); err != nil {
		t.Fatal(err)
	}
	if err := a.PublishApproval(ctx, ap); err != nil {
		t.Fatalf("republish: %v", err)
	}
	if _, err := phone.AnswerApproval(ctx, ap.ID, "always"); err == nil {
		t.Fatal("decision 'always' accepted")
	}

	// MR-001: answer and close at the same time, ten times: one wins each.
	for i := range 10 {
		ap.ID = fmt.Sprintf("race-%s-%d", stamp, i)
		if err := a.PublishApproval(ctx, ap); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var answerErr, closeErr error
		wg.Add(2)
		go func() { defer wg.Done(); _, answerErr = phone.AnswerApproval(ctx, ap.ID, "allow") }()
		go func() { defer wg.Done(); closeErr = a.CloseApproval(ctx, ap.ID, "answered_local", "deny") }()
		wg.Wait()
		_, aLost := IsConflict(answerErr)
		_, cLost := IsConflict(closeErr)
		if (answerErr == nil) == (closeErr == nil) || (answerErr != nil && !aLost) || (closeErr != nil && !cLost) {
			t.Fatalf("race %d: answer %v, close %v", i, answerErr, closeErr)
		}
		got, err := a.Approval(ctx, ap.ID)
		switch {
		case err != nil:
			t.Fatal(err)
		case answerErr == nil && (got.State != "answered" || got.Decision != "allow" || got.AnsweredBy == ""):
			t.Fatalf("answer won but %+v", got)
		case closeErr == nil && (got.State != "closed" || got.Decision != "deny"):
			t.Fatalf("close won but %+v", got)
		}
	}

	// MR-008, MR-006: one job per ID; only its device claims it, once.
	j := RelayJob{ID: "job-" + stamp, Kind: "new_chat", ProjectID: "p-1", Runtime: "claude", Device: devA, Text: "hello"}
	j1, err := phone.CreateJob(ctx, j)
	if err != nil {
		t.Fatal(err)
	}
	j.Text = "lain"
	if j2, err := phone.CreateJob(ctx, j); err != nil || j2.CreatedMs != j1.CreatedMs || j2.Text != "hello" {
		t.Fatalf("retry made another job: %v %+v", err, j2)
	}
	if _, err := New(Config{URL: base, Device: devA, Token: os.Getenv("ORQ_RELAY_B")}).ClaimJob(ctx); !errors.Is(err, ErrNoAccount) {
		t.Fatalf("claim under another device's name: %v", err)
	}
	var wg sync.WaitGroup
	got := make([]*RelayJob, 4)
	for i := range got {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := a
			if i%2 == 1 {
				c = b
			}
			got[i], _ = c.ClaimJob(ctx)
		}()
	}
	wg.Wait()
	n := 0
	for i, g := range got {
		if g != nil && g.ID == j.ID {
			n++
			if i%2 == 1 {
				t.Fatalf("device B claimed A's job")
			}
		}
	}
	if n != 1 {
		t.Fatalf("job claimed %d times", n)
	}
	if err := b.FinishJob(ctx, j.ID, "", ""); err == nil {
		t.Fatal("done from a device that did not claim")
	}
	if err := a.FinishJob(ctx, j.ID, "", "folder project tidak ada di device ini"); err != nil {
		t.Fatal(err)
	}
	if err := a.FinishJob(ctx, j.ID, "", ""); err == nil {
		t.Fatal("job finished twice")
	}
	// A message goes to the device that last wrote the chat.
	uid := "a1b2c3d4-0000-4000-8000-" + time.Now().Format("150405000000")
	if err := b.PutChat(ctx, uid, time.Now(), []byte(`{"uid":"x"}`)); err != nil {
		t.Fatal(err)
	}
	m, err := phone.CreateJob(ctx, RelayJob{ID: "msg-" + stamp, Kind: "message", ChatUID: uid, Device: devA, Text: "lanjut"})
	if err != nil || m.Device != devB {
		t.Fatalf("message job device: %v %+v", err, m)
	}
	if g, _ := a.ClaimJob(ctx); g != nil && g.ID == m.ID {
		t.Fatal("A claimed a message for B's chat")
	}
	if g, err := b.ClaimJob(ctx); err != nil || g == nil || g.ID != m.ID {
		t.Fatalf("B claim: %v %+v", err, g)
	}
	jobs, _, err := phone.Jobs(ctx, j1.CreatedMs-1)
	found := false
	for _, x := range jobs {
		if x.ID == j.ID {
			found = x.State == "failed" && x.Error != ""
		}
	}
	if err != nil || !found {
		t.Fatalf("phone does not see the failed job: %v %+v", err, jobs)
	}
}
