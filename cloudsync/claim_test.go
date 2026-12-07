package cloudsync

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// claimServer is an in-process sync server before its first owner: it answers
// /auth/status and /auth/claim the way the Worker does (README, "Claim a
// brand-new server").
type claimServer struct {
	mu      sync.Mutex
	claimed bool
	setup   string
	device  string
	code    string
}

func (s *claimServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch r.URL.Path {
	case "/auth/status":
		json.NewEncoder(w).Encode(ServerStatus{Claimed: s.claimed, SetupCodeRequired: s.setup != ""})
	case "/auth/claim":
		var body struct {
			Device    string `json:"device"`
			SetupCode string `json:"setup_code"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		s.device, s.code = body.Device, body.SetupCode
		switch {
		case s.setup != "" && body.SetupCode != s.setup:
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"error":"wrong setup code"}`)
		case s.claimed:
			w.WriteHeader(http.StatusConflict)
			io.WriteString(w, `{"error":"already claimed"}`)
		default:
			s.claimed = true
			io.WriteString(w, `{"status":"ok","token":"owner-token","device_id":"d1",`+
				`"user":{"id":"u1","email":"owner@local"},`+
				`"workspaces":[{"id":"w1","name":"Default","role":"owner"}],`+
				`"devices":[{"id":"d1","name":"desktop"}]}`)
		}
	default:
		http.NotFound(w, r)
	}
}

func TestStatusAndClaim(t *testing.T) {
	s := &claimServer{}
	srv := httptest.NewServer(s)
	defer srv.Close()
	ctx := context.Background()

	st, err := Status(ctx, srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	if st.Claimed || st.SetupCodeRequired {
		t.Fatalf("status %+v", st)
	}

	token, acc, err := Claim(ctx, srv.URL+"/", "desktop", "")
	if err != nil {
		t.Fatal(err)
	}
	if token != "owner-token" || acc.User.Email != "owner@local" || acc.DeviceID != "d1" {
		t.Fatalf("token %q account %+v", token, acc)
	}
	if acc.Workspaces[0].Role != "owner" || len(acc.Devices) != 1 {
		t.Fatalf("account %+v", acc)
	}
	if s.device != "desktop" {
		t.Fatalf("device sent: %q", s.device)
	}

	if _, _, err := Claim(ctx, srv.URL, "laptop", ""); !errors.Is(err, ErrAlreadyClaimed) {
		t.Fatalf("second claim: %v", err)
	}
	if st, err = Status(ctx, srv.URL); err != nil || !st.Claimed {
		t.Fatalf("status after the claim: %+v %v", st, err)
	}
}

func TestClaimSetupCode(t *testing.T) {
	s := &claimServer{setup: "letmein"}
	srv := httptest.NewServer(s)
	defer srv.Close()
	ctx := context.Background()

	if st, err := Status(ctx, srv.URL); err != nil || !st.SetupCodeRequired || st.Claimed {
		t.Fatalf("status %+v %v", st, err)
	}
	if _, _, err := Claim(ctx, srv.URL, "desktop", "nope"); !errors.Is(err, ErrWrongSetupCode) {
		t.Fatalf("wrong code: %v", err)
	}
	if s.claimed {
		t.Fatal("a wrong code claimed the server")
	}
	if _, _, err := Claim(ctx, srv.URL, "desktop", "letmein"); err != nil {
		t.Fatal(err)
	}
	if s.code != "letmein" || !s.claimed {
		t.Fatalf("code sent %q, claimed %v", s.code, s.claimed)
	}
}

// A public host with no SETUP_CODE set refuses the claim with its own message;
// the app must show that, not "wrong setup code".
func TestClaimRefusedOnPublicHost(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		io.WriteString(w, `{"error":"set SETUP_CODE to claim this server"}`)
	}))
	defer srv.Close()
	_, _, err := Claim(context.Background(), srv.URL, "desktop", "")
	if err == nil || errors.Is(err, ErrWrongSetupCode) {
		t.Fatalf("err %v", err)
	}
	if !strings.Contains(err.Error(), "set SETUP_CODE to claim this server") {
		t.Fatalf("err %v", err)
	}
}
