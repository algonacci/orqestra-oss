package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/egoist/mygo/ui"
)

// fakeAuth answers the sign-in routes: pending until approved is set.
type fakeAuth struct {
	mu       sync.Mutex
	approved bool
	loggedIn bool
}

func (f *fakeAuth) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.URL.Path {
	case "/auth/status":
		json.NewEncoder(w).Encode(map[string]any{"claimed": true, "setup_code_required": false})
	case "/auth/start":
		json.NewEncoder(w).Encode(map[string]any{"request_id": "r1", "poll_token": "p1",
			"expires_ms": time.Now().Add(15 * time.Minute).UnixMilli()})
	case "/auth/poll":
		if !f.approved {
			json.NewEncoder(w).Encode(map[string]string{"status": "pending"})
			return
		}
		f.loggedIn = true
		json.NewEncoder(w).Encode(map[string]any{"status": "ok", "token": "device-token", "device_id": "d1",
			"user":       map[string]string{"id": "u1", "email": "owner@example.invalid"},
			"workspaces": []map[string]string{{"id": "w1", "name": "Operations", "role": "owner"}},
			"devices":    []map[string]any{{"id": "d1", "name": "desktop", "last_seen_ms": time.Now().UnixMilli()}}})
	case "/v1/pair":
		json.NewEncoder(w).Encode(map[string]any{"request_id": "preq-1", "poll_token": "ppoll",
			"expires_ms": time.Now().Add(cloudsync.PairingMaxLife).UnixMilli()})
	case "/v1/pair/preq-1":
		json.NewEncoder(w).Encode(map[string]string{"status": "pending"})
	case "/v1/chats":
		json.NewEncoder(w).Encode(map[string]any{"chats": []any{}, "leases": []any{}, "now": 1})
	case "/v1/logout":
		f.loggedIn = false
		io.WriteString(w, `{}`)
	default:
		http.NotFound(w, r)
	}
}

// syncURL: https anywhere, plain http only on the owner's own network, so a
// typed URL never sends a token in the clear over the internet.
func TestSyncURLNeedsHTTPSOffTheLAN(t *testing.T) {
	ok := []string{
		"https://sync.example.com",
		"https://sync.example.com/",
		"https://192.168.1.5:8787",
		"http://localhost:8787",
		"http://127.0.0.1:8787/",
		"http://10.1.2.3",
		"http://172.16.0.1",
		"http://172.31.255.254",
		"http://192.168.1.5:8787",
		"http://100.64.0.1:8787", // CGNAT, and Tailscale's own range
		"http://100.127.255.254",
		"http://desktop.local:8787",
		"http://box.tailnet.ts.net",
	}
	for _, in := range ok {
		got, msg := syncURL(in)
		if msg != "" || got != strings.TrimRight(in, "/") {
			t.Fatalf("%q: got %q, %q", in, got, msg)
		}
	}
	// Everything else must be https: a public name or IP over http would send
	// the device token in the clear.
	bad := []string{
		"http://sync.example.com",
		"http://orqestra-sync.someone.workers.dev",
		"http://8.8.8.8",
		"http://172.15.0.1",
		"http://172.32.0.1",
		"http://100.63.0.1",
		"http://100.128.0.1",
		"http://11.0.0.1",
		"http://192.169.0.1",
		"http://example.local.evil.com",
		"http://ts.net.example.com",
	}
	for _, in := range bad {
		got, msg := syncURL(in)
		if got != "" || msg != T("Server di luar jaringan Anda harus https://. http:// hanya untuk localhost, IP privat, atau nama .local.") {
			t.Fatalf("%q: got %q, %q", in, got, msg)
		}
	}
	// A URL that is not one at all keeps the old message.
	for _, in := range []string{"", "sync.example.com", "ftp://x"} {
		if _, msg := syncURL(in); msg != T("Isi URL server sinkron (https://…) dulu.") {
			t.Fatalf("%q: %q", in, msg)
		}
	}
}

// The same rule in the panel: a public http URL is refused before any request,
// with a message the owner can act on.
func TestSyncPanelRefusesPlainHTTPOffTheLAN(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	a, _ := newTestApp(fakeRunner{})
	a.syncDir = t.TempDir()
	a.route = route{view: viewSettings}
	a.login.url = "http://sync.example.com"
	a.connect()
	if a.login.err != T("Server di luar jaringan Anda harus https://. http:// hanya untuk localhost, IP privat, atau nama .local.") {
		t.Fatalf("err %q", a.login.err)
	}
	if hits.Load() != 0 {
		t.Fatal("a plain http URL reached the network")
	}
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	if !tt.HasText("Server di luar jaringan Anda harus https://. http:// hanya untuk localhost, IP privat, atau nama .local.") {
		t.Fatalf("no error shown: %v", tt.Texts())
	}
}

// OSS-006: a fresh install has no server and contacts none. Without a
// valid URL, signing in does not reach the network either.
func TestSyncOffWithoutServerURL(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer srv.Close()
	a, _ := newTestApp(fakeRunner{})
	a.syncDir = t.TempDir()
	var later []func()
	a.after = func(_ time.Duration, fn func()) { later = append(later, fn) }
	a.syncCfg = cloudsync.Load(a.syncDir)
	if a.syncCfg.URL != "" || a.syncCfg.Enabled() {
		t.Fatalf("a default server: %+v", a.syncCfg)
	}
	a.loadAccount()
	if a.sync != nil || a.authChecking || a.syncCfg.Device == "" {
		t.Fatalf("sync started without a server: %+v", a.syncCfg)
	}
	a.pull()
	a.syncRecords()
	a.startRelay()
	for len(later) > 0 {
		fns := later
		later = nil
		for _, fn := range fns {
			fn()
		}
	}
	a.login.email = "owner@example.invalid"
	for _, u := range []string{"", "sync.example.com", "ftp://x"} {
		a.login.url = u
		a.startLogin()
		if a.login.busy || a.login.err == "" {
			t.Fatalf("%q: sign-in started", u)
		}
	}
	a.route = route{view: viewSettings}
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("SINKRON") || !strings.Contains(strings.Join(tt.Texts(), "|"), "Sinkron mati sampai URL server diisi") {
		t.Fatalf("no sync settings: %v", tt.Texts())
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("%d requests without a server URL", n)
	}
	if _, err := os.Stat(filepath.Join(a.syncDir, "sync.json")); err == nil {
		t.Fatal("sync.json written without a server URL")
	}
}

// With a server URL typed in Settings, the device waits for the link, saves
// its own token, syncs, and signs out again.
func TestSignInWithServerURL(t *testing.T) {
	f := &fakeAuth{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h := newTestApp(fakeRunner{})
	a.syncDir = t.TempDir()
	var later []func()
	a.after = func(_ time.Duration, fn func()) { later = append(later, fn) }
	a.syncCfg = cloudsync.Config{Device: "desktop"}
	a.route = route{view: viewSettings}
	tt := ui.NewTester(a.view, 1440, 900)
	if !tt.HasText("Hubungkan") || !tt.HasText("desktop") {
		t.Fatalf("no sign-in form: %v", tt.Texts())
	}
	// Only the server URL is typed: the app asks who owns the server first,
	// and this one has an owner, so the email form follows.
	a.login.url, a.login.email = srv.URL+"/", "owner@example.invalid"
	a.connect()
	h.next(t) // the /auth/status answer, claimed: the email form is next
	tt.Frame()
	if !tt.HasText("Email") || !tt.HasText("Server ini sudah punya pemilik. Masuk dengan email yang diundang.") {
		t.Fatalf("no email form: %v", tt.Texts())
	}
	h.next(t) // start answered, first poll sent
	h.next(t) // pending
	if a.login.req == nil || a.account != nil {
		t.Fatalf("not waiting for the link: %+v", a.login)
	}
	if cfg := cloudsync.Load(a.syncDir); cfg.URL != srv.URL || cfg.Device != "desktop" || cfg.Token != "" {
		t.Fatalf("URL not kept: %+v", cfg)
	}
	f.mu.Lock()
	f.approved = true
	f.mu.Unlock()
	for len(later) > 0 && a.account == nil {
		fn := later[0]
		later = later[1:]
		fn()
		h.next(t) // run the queued poll
		h.next(t) // its answer
	}
	if a.account == nil || a.account.User.Email != "owner@example.invalid" || a.sync == nil {
		t.Fatalf("not signed in: %+v", a.account)
	}
	cfg := cloudsync.Load(a.syncDir)
	if cfg.Token != "device-token" || cfg.Email != "owner@example.invalid" || cfg.Device != "desktop" || cfg.URL != srv.URL {
		t.Fatalf("saved %+v", cfg)
	}
	if st, _ := os.Stat(filepath.Join(a.syncDir, "sync-token")); runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("token mode %v", st.Mode())
	}
	h.next(t) // the first pull
	tt.Frame()
	if !tt.HasText("owner@example.invalid") || !tt.HasText(srv.URL) || !tt.HasText("Keluar dari device ini") {
		t.Fatalf("account not shown: %v", tt.Texts())
	}

	a.signOut()
	for i := 0; i < 20 && a.account != nil; i++ {
		h.next(t) // sign-out, and any pairing update still in flight
	}
	if a.account != nil || a.sync != nil || cloudsync.Load(a.syncDir).Enabled() {
		t.Fatal("still signed in after sign-out")
	}
	if got := cloudsync.Load(a.syncDir); got.URL != srv.URL || got.Device != "desktop" {
		t.Fatalf("sign-out forgot the server: %+v", got)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.loggedIn {
		t.Fatal("token not revoked on the server")
	}
}

// Against a real sync server (wrangler dev with EMAIL_DEV=1 and an
// OWNER_EMAIL, docs/sync.md), e.g. ORQ_AUTH_URL=http://localhost:8799
// ORQ_AUTH_EMAIL=owner@example.invalid go test -run Worker .
func TestWorkerSignInEndToEnd(t *testing.T) {
	base, email := os.Getenv("ORQ_AUTH_URL"), os.Getenv("ORQ_AUTH_EMAIL")
	if base == "" || email == "" {
		t.Skip("ORQ_AUTH_URL/ORQ_AUTH_EMAIL not set")
	}
	a, h := newTestApp(fakeRunner{})
	a.syncDir = t.TempDir()
	a.syncCfg = cloudsync.Config{Device: "e2e-device"}
	var later []func()
	a.after = func(_ time.Duration, fn func()) { later = append(later, fn) }
	a.login.url, a.login.email = base, email
	a.startLogin()
	h.next(t)
	if a.login.req == nil {
		t.Fatalf("start: %s", a.login.err)
	}
	h.next(t) // pending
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
	for i := 0; i < 5 && a.account == nil && len(later) > 0; i++ {
		fn := later[0]
		later = later[1:]
		fn()
		h.next(t)
		h.next(t)
	}
	if a.account == nil || a.account.User.Email != email {
		t.Fatalf("not signed in: %+v %s", a.account, a.login.err)
	}
	h.next(t) // the sync pull startSync began
	if strings.Contains(a.syncStatus, "gagal") {
		t.Fatalf("sync with the device token: %s", a.syncStatus)
	}
	a.signOut()
	h.next(t)
	if a.account != nil || cloudsync.Load(a.syncDir).Enabled() {
		t.Fatal("still signed in after sign-out")
	}
}
