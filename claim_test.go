package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/egoist/mygo/ui"
)

// fakeClaim is a sync server that has no users yet: /auth/status says so,
// /auth/claim makes this device the owner, and the pairing routes work
// afterwards. setup is the SETUP_CODE the server wants, "" for none.
type fakeClaim struct {
	mu      sync.Mutex
	claimed bool
	setup   string
	codes   []string // every setup code the server received
	pairs   int
}

func (f *fakeClaim) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/auth/status":
		json.NewEncoder(w).Encode(map[string]any{"claimed": f.claimed, "setup_code_required": f.setup != ""})
	case "/auth/claim":
		var body struct {
			Device    string `json:"device"`
			SetupCode string `json:"setup_code"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.codes = append(f.codes, body.SetupCode)
		switch {
		case f.setup != "" && body.SetupCode != f.setup:
			w.WriteHeader(http.StatusForbidden)
			json.NewEncoder(w).Encode(map[string]string{"error": "wrong setup code"})
		case f.claimed:
			w.WriteHeader(http.StatusConflict)
			json.NewEncoder(w).Encode(map[string]string{"error": "already claimed"})
		default:
			f.claimed = true
			json.NewEncoder(w).Encode(map[string]any{"status": "ok", "token": "owner-token", "device_id": "d1",
				"user":       map[string]string{"id": "u1", "email": "owner@local"},
				"workspaces": []map[string]string{{"id": "w1", "name": "Default", "role": "owner"}},
				"devices":    []map[string]any{{"id": "d1", "name": body.Device}}})
		}
	case "/v1/pair":
		f.pairs++
		json.NewEncoder(w).Encode(map[string]any{"request_id": "req-1", "poll_token": "poll-secret",
			"expires_ms": time.Now().Add(cloudsync.PairingMaxLife).UnixMilli()})
	case "/v1/pair/req-1":
		json.NewEncoder(w).Encode(map[string]string{"status": "pending"})
	case "/v1/me":
		json.NewEncoder(w).Encode(map[string]any{"device_id": "d1", "user": map[string]string{"id": "u1", "email": "owner@local"},
			"workspaces": []map[string]string{{"id": "w1", "name": "Default", "role": "owner"}},
			"devices":    []map[string]any{{"id": "d1", "name": "desktop"}}})
	case "/v1/chats":
		json.NewEncoder(w).Encode(map[string]any{"chats": []any{}, "leases": []any{}, "now": 1})
	default:
		http.NotFound(w, r)
	}
}

// freshApp is an app with a server URL to type and nothing else: no account,
// no email.
func freshApp(t *testing.T, srv *httptest.Server) (*app, *fakeHost, *ui.Tester) {
	t.Helper()
	a, h := newTestApp(fakeRunner{})
	a.syncDir = t.TempDir()
	a.after = func(_ time.Duration, _ func()) {} // no timers in these tests
	a.route = route{view: viewSettings}
	return a, h, ui.NewTester(a.view, 1440, 900)
}

// The first device needs only the server URL: it becomes the owner with no
// email, and the pairing QR is one button away.
func TestFirstDeviceClaimsServer(t *testing.T) {
	f := &fakeClaim{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, tt := freshApp(t, srv)
	tt.Frame()
	if !tt.HasText("Hubungkan") || !tt.HasText("desktop") {
		t.Fatalf("no server form: %v", tt.Texts())
	}

	a.login.url = srv.URL // the URL alone: no email, no setup code
	a.connect()
	h.next(t) // /auth/status: no owner yet, so the claim follows
	h.next(t) // the claim: signed in
	if a.account == nil || a.account.User.Email != "owner@local" || a.sync == nil {
		t.Fatalf("not signed in: %+v %q", a.account, a.login.err)
	}
	if a.account.Workspaces[0].Role != "owner" {
		t.Fatalf("not the owner: %+v", a.account.Workspaces)
	}
	cfg := cloudsync.Load(a.syncDir)
	if cfg.Token != "owner-token" || cfg.URL != srv.URL || cfg.Email != "owner@local" || !cfg.Enabled() {
		t.Fatalf("saved %+v", cfg)
	}

	// No QR until the owner asks for one.
	if a.pair.req != nil || a.pair.busy {
		t.Fatalf("a QR was shown without the button: %+v", a.pair)
	}
	tt.Frame()
	if !tt.HasText("Pasangkan HP (QR)") {
		t.Fatalf("no pairing button: %v", tt.Texts())
	}
	f.mu.Lock()
	before := f.pairs
	f.mu.Unlock()
	if before != 0 {
		t.Fatalf("%d pairing requests before the button", before)
	}

	// The button makes one, and no check code shows until a phone claims.
	a.startPair()
	pump(t, h, func() bool { return a.pair.req != nil })
	if a.pair.qr == nil {
		t.Fatalf("no QR after the button: %+v", a.pair)
	}
	tt.Frame()
	if !tt.HasText("Pindai QR ini dari aplikasi HP.") {
		t.Fatalf("no QR on the sync page: %v", tt.Texts())
	}
	if !tt.HasText("Sembunyikan QR") {
		t.Fatalf("no way to hide the QR: %v", tt.Texts())
	}
	f.mu.Lock()
	pairs := f.pairs
	f.mu.Unlock()
	if pairs != 1 {
		t.Fatalf("%d pairing requests, want 1", pairs)
	}
}

// A server that wants its SETUP_CODE asks for it before the claim, and the
// code goes with the claim.
func TestClaimWithSetupCode(t *testing.T) {
	f := &fakeClaim{setup: "letmein"}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, tt := freshApp(t, srv)

	a.login.url = srv.URL
	a.connect()
	h.next(t) // /auth/status: no owner, and a setup code is required
	f.mu.Lock()
	before := len(f.codes)
	f.mu.Unlock()
	if before != 0 {
		t.Fatalf("claimed without the setup code: %v", f.codes)
	}
	if a.account != nil || a.login.err == "" {
		t.Fatalf("no setup code asked for: %+v %q", a.account, a.login.err)
	}
	tt.Frame()
	if !tt.HasText("Kode setup") || !tt.HasText("Isi kode setup server dulu.") {
		t.Fatalf("no setup code field: %v", tt.Texts())
	}

	a.login.setup = "letmein"
	a.connect()
	h.next(t) // the claim, with the code
	if a.account == nil {
		t.Fatalf("not signed in: %q", a.login.err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.codes) != 1 || f.codes[0] != "letmein" {
		t.Fatalf("setup codes sent: %v", f.codes)
	}
}

// A server that already has an owner keeps the email sign-in; nothing is
// claimed.
func TestClaimFallsBackToEmail(t *testing.T) {
	f := &fakeClaim{claimed: true}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, tt := freshApp(t, srv)

	a.login.url = srv.URL
	a.connect()
	h.next(t) // /auth/status: already claimed
	if a.account != nil {
		t.Fatal("signed in to someone else's server")
	}
	f.mu.Lock()
	sent := len(f.codes)
	f.mu.Unlock()
	if sent != 0 {
		t.Fatalf("%d claims sent to a claimed server", sent)
	}
	tt.Frame()
	if !tt.HasText("Server ini sudah punya pemilik. Masuk dengan email yang diundang.") || !tt.HasText("Email") {
		t.Fatalf("no email form: %v", tt.Texts())
	}
}

// An expired QR is replaced by a fresh one on its own, so the page never sits
// on a dead code.
func TestPairRenewsExpiredQR(t *testing.T) {
	f := &fakePair{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, lp := signedInApp(t, srv)
	pop := func() func() {
		t.Helper()
		if len(*lp) == 0 {
			t.Fatal("no timer scheduled")
		}
		fn := (*lp)[0]
		*lp = (*lp)[1:]
		return fn
	}

	a.startPair()
	pump(t, h, func() bool { return a.pair.req != nil && len(*lp) == 1 }) // the QR, then its poll timer
	if a.pair.qr == nil {
		t.Fatal("no QR")
	}
	a.pair.req.Expires = time.Now().Add(-time.Second) // the code is spent
	pop()()                                           // the poll that notices
	pump(t, h, func() bool { return len(*lp) == 1 })  // a refresh is queued
	pop()()                                           // the refresh: a new request
	pump(t, h, func() bool { return a.pair.qr != nil })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.starts != 2 {
		t.Fatalf("%d QR codes made, want 2 (the first, then the refresh)", f.starts)
	}
}

// "Sembunyikan QR" closes the panel and keeps it closed until asked again.
func TestHideQRStopsRenewal(t *testing.T) {
	f := &fakePair{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, lp := signedInApp(t, srv)
	tt := ui.NewTester(a.view, 1440, 900)

	a.startPair()
	pump(t, h, func() bool { return a.pair.req != nil })
	a.hidePair()
	if a.pair.req != nil || !a.pair.spent {
		t.Fatalf("QR not hidden: %+v", a.pair)
	}
	// The poll timer that is still queued must not bring it back.
	for len(*lp) > 0 {
		fn := (*lp)[0]
		*lp = (*lp)[1:]
		fn()
	}
	if a.pair.req != nil || a.pair.busy {
		t.Fatalf("hidden QR came back: %+v", a.pair)
	}
	tt.Frame()
	if !tt.HasText("Tampilkan QR lagi") {
		t.Fatalf("no way to ask again: %v", tt.Texts())
	}
	a.startPair() // the button still works
	pump(t, h, func() bool { return a.pair.req != nil })
	if a.pair.spent || a.pair.renews != 0 {
		t.Fatalf("the new code kept the old count: %+v", a.pair)
	}
}

// A code nobody scans renews at most pairMaxRenews times, then the panel
// closes itself: no QR sits on screen for ever.
func TestPairStopsRenewingAfterTwo(t *testing.T) {
	f := &fakePair{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, lp := signedInApp(t, srv)
	pop := func() func() {
		t.Helper()
		if len(*lp) == 0 {
			t.Fatal("no timer scheduled")
		}
		fn := (*lp)[0]
		*lp = (*lp)[1:]
		return fn
	}
	tt := ui.NewTester(a.view, 1440, 900)

	a.startPair()
	for i := 0; i < pairMaxRenews; i++ {
		pump(t, h, func() bool { return a.pair.req != nil && len(*lp) == 1 })
		a.pair.req.Expires = time.Now().Add(-time.Second) // the code is spent
		pop()()                                           // the poll that notices
		pump(t, h, func() bool { return len(*lp) == 1 })  // a renewal is queued
		pop()()                                           // the renewal: a new request
	}
	pump(t, h, func() bool { return a.pair.req != nil && len(*lp) == 1 })
	f.mu.Lock()
	starts := f.starts
	f.mu.Unlock()
	if starts != pairMaxRenews+1 {
		t.Fatalf("%d QR codes made, want %d", starts, pairMaxRenews+1)
	}

	// The third expiry closes the panel instead of renewing again.
	a.pair.req.Expires = time.Now().Add(-time.Second)
	pop()()
	pump(t, h, func() bool { return a.pair.req == nil })
	if !a.pair.spent {
		t.Fatalf("the panel did not close: %+v", a.pair)
	}
	tt.Frame()
	if !tt.HasText("Tampilkan QR lagi") || tt.HasText("Sembunyikan QR") {
		t.Fatalf("no way to ask again: %v", tt.Texts())
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.starts != pairMaxRenews+1 {
		t.Fatalf("%d QR codes made, want no more than %d", f.starts, pairMaxRenews+1)
	}
}
