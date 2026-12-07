package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// pairServer is an in-process sync server that follows the pairing part of
// the contract in docs/sync.md: /v1/pair, /v1/pair/:id, approve and deny,
// /auth/pair/claim and the existing /auth/poll.
type pairServer struct {
	mu       sync.Mutex
	token    string // the bearer token the desktop signed in with
	email    string
	made     int // pairing rows made, for the rate limit
	requests map[string]*pairRow
	polled   bool
}

type pairRow struct {
	email     string
	code      string
	poll      string
	device    string
	nonce     string // the phone's, set when it claims
	approved  bool
	expiresMs int64
	issued    bool
}

// deviceName is the server's DEVICE regex: letters, digits, "-", "_", ".",
// 1-64 of them.
var deviceName = regexp.MustCompile(`^[A-Za-z0-9._ -]{1,64}$`)

// nonceHex is the server's NONCE regex: 32 random bytes as lowercase hex.
var nonceHex = regexp.MustCompile(`^[a-f0-9]{64}$`)

func newPairServer() *pairServer {
	return &pairServer{token: "desk-token", email: "owner@example.invalid", requests: map[string]*pairRow{}}
}

func (s *pairServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UnixMilli()
	path := r.URL.Path
	switch {
	case path == "/v1/pair" && r.Method == http.MethodPost:
		if r.Header.Get("Authorization") != "Bearer "+s.token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if s.made >= 10 {
			w.WriteHeader(http.StatusTooManyRequests)
			io.WriteString(w, `{"error":"too many"}`)
			return
		}
		s.made++
		id, poll := "req"+string(rune('0'+s.made)), "poll"+string(rune('0'+s.made))
		s.requests[id] = &pairRow{email: s.email, code: "pair", poll: poll, expiresMs: now + 120000}
		json.NewEncoder(w).Encode(map[string]any{"request_id": id, "poll_token": poll, "expires_ms": now + 120000})

	case strings.HasPrefix(path, "/v1/pair/"):
		if r.Header.Get("Authorization") != "Bearer "+s.token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		rest := strings.TrimPrefix(path, "/v1/pair/")
		id, action, _ := strings.Cut(rest, "/")
		row, ok := s.requests[id]
		if !ok || row.email != s.email {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"status":"invalid"}`)
			return
		}
		expired := row.expiresMs <= now
		switch action {
		case "":
			status := "pending"
			switch {
			case expired:
				status = "expired"
			case row.approved:
				status = "approved"
			case row.device != "":
				status = "claimed"
			}
			// The nonce is handed back only once a phone claimed.
			out := map[string]any{"status": status}
			if row.device != "" && row.nonce != "" {
				out["device"], out["nonce"] = row.device, row.nonce
			}
			json.NewEncoder(w).Encode(out)
		case "approve", "deny":
			if expired || row.device == "" || row.approved {
				w.WriteHeader(http.StatusConflict)
				io.WriteString(w, `{"error":"conflict"}`)
				return
			}
			if action == "approve" {
				row.approved = true
			} else {
				row.expiresMs = now
			}
			io.WriteString(w, `{"status":"ok"}`)
		default:
			http.NotFound(w, r)
		}

	case path == "/auth/pair/claim" && r.Method == http.MethodPost:
		var in struct {
			ID    string `json:"request_id"`
			Poll  string `json:"poll_token"`
			Phone string `json:"device"`
			Nonce string `json:"nonce"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &in)
		row, ok := s.requests[in.ID]
		if !ok || row.poll != in.Poll || row.code != "pair" || row.device != "" || row.expiresMs <= now ||
			!deviceName.MatchString(in.Phone) || !nonceHex.MatchString(in.Nonce) {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"status":"invalid"}`)
			return
		}
		row.device, row.nonce = in.Phone, in.Nonce
		io.WriteString(w, `{"status":"claimed"}`)

	case path == "/auth/poll" && r.Method == http.MethodPost:
		var in struct {
			ID   string `json:"request_id"`
			Poll string `json:"poll_token"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &in)
		row, ok := s.requests[in.ID]
		if !ok || row.poll != in.Poll {
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"status":"invalid"}`)
			return
		}
		switch {
		case row.issued:
			w.WriteHeader(http.StatusNotFound)
			io.WriteString(w, `{"status":"invalid"}`)
		case row.expiresMs <= now:
			io.WriteString(w, `{"status":"expired"}`)
		case !row.approved:
			io.WriteString(w, `{"status":"pending"}`)
		default:
			row.issued = true
			s.polled = true
			json.NewEncoder(w).Encode(map[string]any{"status": "ok", "token": "phone-token", "device_id": "d-phone",
				"user": map[string]string{"id": "u1", "email": s.email}})
		}

	default:
		http.NotFound(w, r)
	}
}

func (s *pairServer) expire(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.requests[id].expiresMs = time.Now().UnixMilli() - 1
}

func pairClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	return New(Config{URL: srv.URL, Device: "desktop", Email: "owner@example.invalid", Token: "desk-token"})
}

// Happy path: the desktop makes a QR, the phone claims it, the desktop
// approves, the phone polls its token once.
func TestPairHappyPath(t *testing.T) {
	srv := httptest.NewServer(newPairServer())
	defer srv.Close()
	c := pairClient(t, srv)
	ctx := context.Background()

	r, err := c.StartPair(ctx)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if r.ID == "" || r.Poll == "" || r.Expires.IsZero() {
		t.Fatalf("start gave %+v", r)
	}
	payload := PairPayload(srv.URL+"/", r)
	want := "orqestra://pair?v=1&s=" + urlQueryEscape(srv.URL) + "&r=" + r.ID + "&p=" + r.Poll
	if payload != want {
		t.Fatalf("payload %q, want %q", payload, want)
	}
	if got := PairCode(r.Poll, testNonce); len(got) != 6 || got != strings.ToUpper(got) {
		t.Fatalf("check code %q", got)
	}
	// The same vector the phone uses (mobile: sha256(poll + ":" + nonce)).
	if got := PairCode("abc", strings.Repeat("0", 64)); got != "C95B16" {
		t.Fatalf("check code %q, want C95B16", got)
	}
	if PairCode("abc", strings.Repeat("0", 64)) == PairCode("abc", strings.Repeat("1", 64)) {
		t.Fatal("the check code does not follow the nonce")
	}

	if p, err := c.Pair(ctx, r.ID); err != nil || p.Status != "pending" || p.Nonce != "" {
		t.Fatalf("pending: %+v %v", p, err)
	}
	// The phone claims it.
	claim(t, srv.URL, r, "Pixel 9")
	p, err := c.Pair(ctx, r.ID)
	if err != nil || p.Status != "claimed" || p.Device != "Pixel 9" {
		t.Fatalf("claimed: %+v %v", p, err)
	}
	if err := c.ApprovePair(ctx, r.ID); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if p, err := c.Pair(ctx, r.ID); err != nil || p.Status != "approved" {
		t.Fatalf("approved: %+v %v", p, err)
	}
	// The phone's own poll hands out the token exactly once.
	tok, _, err := PollLogin(ctx, srv.URL, LoginRequest{ID: r.ID, Poll: r.Poll})
	if err != nil || tok != "phone-token" {
		t.Fatalf("phone poll: %q %v", tok, err)
	}
	if _, _, err := PollLogin(ctx, srv.URL, LoginRequest{ID: r.ID, Poll: r.Poll}); err == nil {
		t.Fatal("the token was handed out twice")
	}
}

// Deny ends the request: the phone never gets a token.
func TestPairDeny(t *testing.T) {
	srv := httptest.NewServer(newPairServer())
	defer srv.Close()
	c := pairClient(t, srv)
	ctx := context.Background()
	r, err := c.StartPair(ctx)
	if err != nil {
		t.Fatal(err)
	}
	claim(t, srv.URL, r, "Pixel 9")
	if err := c.DenyPair(ctx, r.ID); err != nil {
		t.Fatalf("deny: %v", err)
	}
	if p, err := c.Pair(ctx, r.ID); err != nil || p.Status != "expired" {
		t.Fatalf("after deny: %+v %v", p, err)
	}
	if _, _, err := PollLogin(ctx, srv.URL, LoginRequest{ID: r.ID, Poll: r.Poll}); !errors.Is(err, ErrLoginExpired) {
		t.Fatalf("denied phone polled: %v", err)
	}
	if err := c.ApprovePair(ctx, r.ID); !errors.Is(err, ErrPairConflict) {
		t.Fatalf("approve after deny: %v", err)
	}
}

// Approving before any phone claimed it is refused, and an expired QR is
// reported as expired.
func TestPairApproveBeforeClaimAndExpiry(t *testing.T) {
	s := newPairServer()
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := pairClient(t, srv)
	ctx := context.Background()
	r, err := c.StartPair(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.ApprovePair(ctx, r.ID); !errors.Is(err, ErrPairConflict) {
		t.Fatalf("approve before claim: %v", err)
	}
	s.expire(r.ID)
	if p, err := c.Pair(ctx, r.ID); err != nil || p.Status != "expired" {
		t.Fatalf("expired: %+v %v", p, err)
	}
	if err := c.ApprovePair(ctx, r.ID); !errors.Is(err, ErrPairConflict) {
		t.Fatalf("approve expired: %v", err)
	}
}

// A wrong poll token, a second claim, another account and too many QR codes
// are all refused.
func TestPairRefusals(t *testing.T) {
	s := newPairServer()
	srv := httptest.NewServer(s)
	defer srv.Close()
	c := pairClient(t, srv)
	ctx := context.Background()
	r, err := c.StartPair(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Wrong poll token: invalid, same answer as an unknown request.
	claimCode(t, srv.URL, map[string]string{"request_id": r.ID, "poll_token": "nope", "device": "Pixel", "nonce": testNonce}, http.StatusNotFound)
	// A device name the server's regex refuses is refused there too.
	claimCode(t, srv.URL, map[string]string{"request_id": r.ID, "poll_token": r.Poll, "device": "bad name!", "nonce": testNonce}, http.StatusNotFound)
	// A missing or malformed nonce is refused: no code to compare without it.
	claimCode(t, srv.URL, map[string]string{"request_id": r.ID, "poll_token": r.Poll, "device": "Pixel"}, http.StatusNotFound)
	claimCode(t, srv.URL, map[string]string{"request_id": r.ID, "poll_token": r.Poll, "device": "Pixel", "nonce": "ABC"}, http.StatusNotFound)
	if p, err := c.Pair(ctx, r.ID); err != nil || p.Status != "pending" {
		t.Fatalf("after bad claims: %+v %v", p, err)
	}
	claim(t, srv.URL, r, "Pixel 9")
	claimCode(t, srv.URL, map[string]string{"request_id": r.ID, "poll_token": r.Poll, "device": "Pixel 9", "nonce": testNonce}, http.StatusNotFound)

	// Another account cannot read or answer it.
	other := New(Config{URL: srv.URL, Device: "other", Token: "other-token"})
	if _, err := other.Pair(ctx, r.ID); !errors.Is(err, ErrPairGone) && !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("other user read: %v", err)
	}
	if _, err := other.StartPair(ctx); !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("other user start: %v", err)
	}

	// Eleven QR codes in an hour is one too many.
	s.mu.Lock()
	s.made = 10
	s.mu.Unlock()
	if _, err := c.StartPair(ctx); !errors.Is(err, ErrPairRateLimited) {
		t.Fatalf("rate limit: %v", err)
	}
}

// testNonce is the nonce the fake phone picks when it claims: 32 bytes of hex,
// as the contract asks.
const testNonce = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func claim(t *testing.T, base string, r PairRequest, device string) {
	t.Helper()
	claimCode(t, base, map[string]string{"request_id": r.ID, "poll_token": r.Poll, "device": device, "nonce": testNonce}, http.StatusOK)
}

func claimCode(t *testing.T, base string, body map[string]string, want int) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(base+"/auth/pair/claim", "application/json", strings.NewReader(string(b)))
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, res.Body)
	res.Body.Close()
	if res.StatusCode != want {
		t.Fatalf("claim %v: %d, want %d", body, res.StatusCode, want)
	}
}

func urlQueryEscape(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, ":", "%3A"), "/", "%2F")
}
