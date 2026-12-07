package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/cloudsync"
	"github.com/egoist/mygo/ui"
	"rsc.io/qr"
)

// fakeNonce is the nonce the fake phone picks when it claims.
const fakeNonce = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

// fakePair is the pairing half of the sync server, enough for the Settings
// panel: one request at a time, claimed or not, approved or not.
type fakePair struct {
	mu      sync.Mutex
	claimed bool
	denied  bool
	device  string
	revoked []string
	starts  int // how many QR codes the desktop asked for
	approve int
	polls   int
	me      int // how many times the desktop asked who it is
}

// devices is the account's list: this desktop, a phone that paired once, a
// laptop, and any phone a test added, less the ones revoked.
func (f *fakePair) devices() []map[string]any {
	out := []map[string]any{{"id": "d1", "name": "desktop"}}
	if f.approve > 0 {
		out = append(out, map[string]any{"id": "d2", "name": "Pixel 9", "last_seen_ms": time.Now().UnixMilli()})
	}
	out = append(out, map[string]any{"id": "d3", "name": "MacBook", "last_seen_ms": 1})
	var kept []map[string]any
	for _, d := range out {
		gone := false
		for _, id := range f.revoked {
			if d["id"] == id {
				gone = true
			}
		}
		if !gone {
			kept = append(kept, d)
		}
	}
	return kept
}

func (f *fakePair) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/v1/pair":
		f.starts++
		json.NewEncoder(w).Encode(map[string]any{"request_id": "req-1", "poll_token": "poll-secret",
			"expires_ms": time.Now().Add(cloudsync.PairingMaxLife).UnixMilli()})
	case r.URL.Path == "/v1/pair/req-1":
		f.polls++
		status := "pending"
		switch {
		case f.denied:
			status = "expired"
		case f.approve > 0:
			status = "approved"
		case f.claimed:
			status = "claimed"
		}
		out := map[string]any{"status": status}
		if f.device != "" {
			// The nonce arrives with the claim, never before it.
			out["device"], out["nonce"] = f.device, fakeNonce
		}
		json.NewEncoder(w).Encode(out)
	case r.URL.Path == "/v1/pair/req-1/approve":
		f.approve++
		io.WriteString(w, `{"status":"approved"}`)
	case r.URL.Path == "/v1/pair/req-1/deny":
		f.denied = true
		io.WriteString(w, `{"status":"denied"}`)
	case strings.HasPrefix(r.URL.Path, "/v1/devices/") && strings.HasSuffix(r.URL.Path, "/revoke"):
		f.revoked = append(f.revoked, strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/v1/devices/"), "/revoke"))
		io.WriteString(w, `{}`)
	case r.URL.Path == "/v1/me":
		f.me++
		json.NewEncoder(w).Encode(map[string]any{"device_id": "d1", "user": map[string]string{"id": "u1", "email": "owner@example.invalid"},
			"devices": f.devices()})
	case r.URL.Path == "/v1/chats":
		json.NewEncoder(w).Encode(map[string]any{"chats": []any{}, "leases": []any{}, "now": 1})
	default:
		http.NotFound(w, r)
	}
}

// signedInApp is an app already signed in to the fake server, with the
// pairing panel reachable in Settings.
func signedInApp(t *testing.T, srv *httptest.Server) (*app, *fakeHost, *[]func()) {
	t.Helper()
	a, h := newTestApp(fakeRunner{})
	a.syncDir = t.TempDir()
	var later []func()
	a.after = func(_ time.Duration, fn func()) { later = append(later, fn) }
	cfg := cloudsync.Config{URL: srv.URL, Device: "desktop", Email: "owner@example.invalid", Token: "tok"}
	a.syncCfg, a.sync = cfg, cloudsync.New(cfg)
	a.account = &cloudsync.Account{DeviceID: "d1", User: cloudsync.User{ID: "u1", Email: "owner@example.invalid"},
		Devices: []cloudsync.Device{{ID: "d1", Name: "desktop"}, {ID: "d2", Name: "Pixel 9"}}}
	a.route = route{view: viewSettings}
	return a, h, &later
}

// pump applies queued UI updates until want holds. The app answers on its own
// goroutines, so a test cannot count the callbacks that will arrive.
func pump(t *testing.T, h *fakeHost, want func() bool) {
	t.Helper()
	timeout := time.After(3 * time.Second)
	for !want() {
		select {
		case fn := <-h.updates:
			fn()
		case <-timeout:
			t.Fatal("timed out waiting for the app")
		}
	}
}

// The QR panel goes from a scan to a claimed phone to an approved sign-in,
// and the new device shows up in the list. The check code appears only after
// the claim, and it is bound to the phone's nonce.
func TestPairPhoneFromSettings(t *testing.T) {
	f := &fakePair{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, later := signedInApp(t, srv)
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	if !tt.HasText("Pasangkan HP (QR)") {
		t.Fatalf("no pairing button: %v", tt.Texts())
	}
	if a.pair.req != nil {
		t.Fatal("a QR was shown without the button")
	}

	a.startPair()
	pump(t, h, func() bool { return len(*later) == 1 }) // the request, its QR, the first poll
	if a.pair.req == nil || a.pair.qr == nil {
		t.Fatalf("no QR: %+v", a.pair)
	}
	tt.Frame()
	// Nothing is claimed, so there is no code to compare yet.
	if !tt.HasText("Pindai QR ini dari aplikasi HP.") {
		t.Fatalf("no scan hint: %v", tt.Texts())
	}
	for _, txt := range tt.Texts() {
		if strings.Contains(txt, "Kode cek") {
			t.Fatalf("a check code showed before the claim: %v", tt.Texts())
		}
	}

	// The phone claims it; the next poll shows who and offers Allow/Deny.
	f.mu.Lock()
	f.claimed, f.device = true, "Pixel 9"
	f.mu.Unlock()
	(*later)[0]()
	pump(t, h, func() bool { return a.pair.info.Status == "claimed" })
	tt.Frame()
	code := cloudsync.PairCode("poll-secret", fakeNonce)
	if !tt.HasText("Pixel 9 ingin masuk. Kode cek "+code) || !tt.HasText("Izinkan") || !tt.HasText("Tolak") {
		t.Fatalf("claim not shown: %v", tt.Texts())
	}
	if !tt.HasText("Cocokkan kode ini dengan yang tampil di HP.") {
		t.Fatalf("no compare hint: %v", tt.Texts())
	}

	a.answerPair(true)
	pump(t, h, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.approve == 1 && a.pair.req == nil
	})
	tt.Frame()
	// Approved: the panel is gone and the button is back.
	if !tt.HasText("Pasangkan HP (QR)") || tt.HasText("Sembunyikan QR") {
		t.Fatalf("the panel did not close: %v", tt.Texts())
	}

	// The approved phone shows up in the list without a restart, next to
	// the other devices.
	pump(t, h, func() bool { return len(a.account.Devices) == 3 })
	tt.Frame()
	if !tt.HasText("Pixel 9") || !tt.HasText("MacBook") || !tt.HasText("Putuskan semua HP") {
		t.Fatalf("devices not listed: %v", tt.Texts())
	}

	// Revoke asks first, then the list drops the device.
	var laptop cloudsync.Device
	for _, d := range a.account.Devices {
		if d.ID == "d3" {
			laptop = d
		}
	}
	a.revokeDevice(laptop)
	tt.Frame()
	if !a.asking.open || !tt.HasText("Cabut MacBook?") {
		t.Fatalf("no confirmation: %v", tt.Texts())
	}
	if err := tt.Click(T("Cabut device")); err != nil {
		t.Fatal(err)
	}
	pump(t, h, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.revoked) == 1 && f.revoked[0] == "d3"
	})
	pump(t, h, func() bool { return len(a.account.Devices) == 2 })
	tt.Frame()
	if tt.HasText("MacBook") {
		t.Fatalf("revoked device still listed: %v", tt.Texts())
	}
}

// Unlink all phones revokes every other device, one after the other.
func TestUnlinkAllPhones(t *testing.T) {
	f := &fakePair{approve: 1}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, _ := signedInApp(t, srv)
	a.account.Devices = append(a.account.Devices, cloudsync.Device{ID: "d3", Name: "MacBook"})
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()

	a.revokeAllPhones()
	tt.Frame()
	if !tt.HasText("Cabut 2 device lain?") {
		t.Fatalf("no confirmation: %v", tt.Texts())
	}
	if err := tt.Click(T("Cabut semua")); err != nil {
		t.Fatal(err)
	}
	pump(t, h, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.revoked) == 2
	})
	pump(t, h, func() bool { return len(a.others()) == 0 })
	tt.Frame()
	if tt.HasText("Putuskan semua HP") || tt.HasText("Pixel 9") || tt.HasText("MacBook") {
		t.Fatalf("devices still listed: %v", tt.Texts())
	}
}

// Deny ends the request and offers a new QR; an expired code does the same.
func TestPairPhoneDenyAndExpiry(t *testing.T) {
	f := &fakePair{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, h, later := signedInApp(t, srv)
	tt := ui.NewTester(a.view, 1440, 900)

	a.startPair()
	pump(t, h, func() bool { return len(*later) == 1 })
	f.mu.Lock()
	f.claimed, f.device = true, "Pixel 9"
	f.mu.Unlock()
	(*later)[0]()
	pump(t, h, func() bool { return a.pair.info.Status == "claimed" })

	a.answerPair(false)
	pump(t, h, func() bool { return a.pair.info.Status == "denied" })
	f.mu.Lock()
	denied := f.denied
	f.mu.Unlock()
	if !denied {
		t.Fatal("server never saw the deny")
	}
	tt.Frame()
	if !tt.HasText("Permintaan ditolak.") || !tt.HasText("QR baru") {
		t.Fatalf("deny not shown: %v", tt.Texts())
	}
}

// A request the server no longer knows closes the panel instead of leaving
// a QR that cannot work.
func TestPairGone(t *testing.T) {
	f := &fakePair{}
	srv := httptest.NewServer(f)
	defer srv.Close()
	a, _, _ := signedInApp(t, srv)
	exp := time.Now().Add(-time.Second)
	a.pair.req = &cloudsync.PairRequest{ID: "req-1", Poll: "poll-secret", Expires: exp}
	a.pair.qr = pairQR("orqestra://pair?v=1")
	tt := ui.NewTester(a.view, 1440, 900)
	tt.Frame()
	if !tt.HasText("QR kedaluwarsa.") {
		t.Fatalf("expired QR still shown: %v", tt.Texts())
	}
	a.hidePair()
	if a.pair.req != nil {
		t.Fatal("panel not cleared")
	}
}

// The QR is a square of whole-pixel modules inside its box, not a few-pixel
// code lost in the corner of a scaled bitmap.
func TestPairQRIsWholePixels(t *testing.T) {
	payload := "orqestra://pair?v=1&s=https%3A%2F%2Fexample.invalid&r=req-1&p=poll-secret"
	code, err := qr.Encode(payload, qr.M)
	if err != nil {
		t.Fatal(err)
	}
	img := qrImage(code, pairQRBox)
	b := img.Bounds()
	modules := code.Size + 2*pairQuiet
	px := pairQRBox / modules
	if b.Dx() != modules*px || b.Dy() != modules*px {
		t.Fatalf("bitmap %dx%d, want %d per side", b.Dx(), b.Dy(), modules*px)
	}
	if b.Dx() > pairQRBox {
		t.Fatalf("bitmap %d wider than the box %d", b.Dx(), pairQRBox)
	}
	// A module is a whole square of pixels: the top-left finder pattern is
	// black for its first 7 modules on every one of their rows, and white
	// after them.
	for _, y := range []int{pairQuiet * px, (pairQuiet+6)*px + px - 1} {
		for _, x := range []int{pairQuiet * px, (pairQuiet+7)*px - 1} {
			if got := img.GrayAt(x, y).Y; got != 0 {
				t.Fatalf("module pixel (%d,%d) is %d, want black", x, y, got)
			}
		}
		if got := img.GrayAt((pairQuiet+7)*px, y).Y; got != 0xff {
			t.Fatalf("pixel (%d,%d) after the finder is %d, want white", (pairQuiet+7)*px, y, got)
		}
	}
	// The quiet zone is white all around.
	for i := 0; i < b.Dx(); i++ {
		for _, y := range []int{0, b.Dy() - 1} {
			if got := img.GrayAt(i, y).Y; got != 0xff {
				t.Fatalf("quiet zone pixel (%d,%d) is %d, want white", i, y, got)
			}
		}
	}
	if bm := pairQR(payload); bm == nil {
		t.Fatal("no bitmap")
	} else if w, h := bm.Size(); w != b.Dx() || h != b.Dy() {
		t.Fatalf("bitmap shown %dx%d, drawn %dx%d", w, h, b.Dx(), b.Dy())
	}
}
