package cloudsync

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestClaudeSlug(t *testing.T) {
	if got := ClaudeSlug("/nonexistent/me/work/notes-repo"); got != "-nonexistent-me-work-notes-repo" {
		t.Fatalf("slug %q", got)
	}
	if got := ClaudeSlug("/nonexistent/a.b_c"); got != "-nonexistent-a-b-c" {
		t.Fatalf("slug %q", got)
	}
}

func TestRestoreClaudeSessionKeepsLocalCopy(t *testing.T) {
	cfg, work := t.TempDir(), t.TempDir()
	p, err := RestoreClaudeSession(cfg, work, "s-1", []byte("remote\n"))
	if err != nil || filepath.Base(filepath.Dir(p)) != ClaudeSlug(work) {
		t.Fatalf("%v %s", err, p)
	}
	// A second restore (e.g. another folder) finds the existing file and keeps it.
	os.WriteFile(p, []byte("local newer\n"), 0o600)
	q, err := RestoreClaudeSession(cfg, t.TempDir(), "s-1", []byte("remote old\n"))
	b, _ := os.ReadFile(q)
	if err != nil || q != p || string(b) != "local newer\n" {
		t.Fatalf("local copy replaced: %s %q", q, b)
	}
}

func TestConfigRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if Load(dir).Enabled() {
		t.Fatal("empty dir enabled")
	}
	if err := Save(dir, Config{URL: "https://x.workers.dev/", Device: "macbook", Token: "t0k"}); err != nil {
		t.Fatal(err)
	}
	c := Load(dir)
	if !c.Enabled() || c.URL != "https://x.workers.dev" || c.Token != "t0k" {
		t.Fatalf("%+v", c)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "sync.json"))
	if string(b) == "" || contains(string(b), "t0k") {
		t.Fatal("token leaked into sync.json")
	}
	st, _ := os.Stat(filepath.Join(dir, "sync-token"))
	if runtime.GOOS != "windows" && st.Mode().Perm() != 0o600 {
		t.Fatalf("token mode %v", st.Mode())
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

// TestWorker runs against a real sync server (wrangler dev or deployed):
// ORQESTRA_SYNC_URL=http://localhost:8799 ORQESTRA_SYNC_TOKEN=... go test ./cloudsync -run Worker
func TestWorker(t *testing.T) {
	base, token := os.Getenv("ORQESTRA_SYNC_URL"), os.Getenv("ORQESTRA_SYNC_TOKEN")
	if base == "" {
		t.Skip("set ORQESTRA_SYNC_URL and ORQESTRA_SYNC_TOKEN")
	}
	ctx := context.Background()
	a := New(Config{URL: base, Device: "dev-a", Token: token})
	b := New(Config{URL: base, Device: "dev-b", Token: token})
	uid := "a1b2c3d4-0000-4000-8000-" + time.Now().Format("150405000000")
	now := time.Now()
	if err := a.PutChat(ctx, uid, now, []byte(`{"title":"x"}`)); err != nil {
		t.Fatal(err)
	}
	if err := b.PutChat(ctx, uid, now.Add(-time.Second), []byte(`{}`)); !errors.Is(err, ErrStale) {
		t.Fatalf("older write: %v", err)
	}
	entries, next, err := b.Changes(ctx, now.UnixMilli()-1)
	if err != nil || next == 0 || len(entries) == 0 || entries[len(entries)-1].Device != "dev-a" {
		t.Fatalf("changes %+v %v", entries, err)
	}
	if body, err := b.GetChat(ctx, uid); err != nil || string(body) != `{"title":"x"}` {
		t.Fatalf("body %q %v", body, err)
	}
	if err := a.PutSession(ctx, uid, "claude", "s-1", []byte("l1\nl2\n")); err != nil {
		t.Fatal(err)
	}
	if s, err := b.GetSession(ctx, uid, "claude", "s-1"); err != nil || string(s) != "l1\nl2\n" {
		t.Fatalf("session %q %v", s, err)
	}
	if err := a.Lease(ctx, uid, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	var held *HeldError
	if err := b.Lease(ctx, uid, time.Minute); !errors.As(err, &held) || held.Device != "dev-a" {
		t.Fatalf("lease b: %v", err)
	}
	if ch, err := b.Pull(ctx, now.UnixMilli()); err != nil || !hasLease(ch.Leases, uid, "dev-a") {
		t.Fatalf("pull does not show the lease: %+v %v", ch.Leases, err)
	}
	if err := a.Release(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if err := b.Lease(ctx, uid, time.Minute); err != nil {
		t.Fatalf("after release: %v", err)
	}
	b.Release(ctx, uid)
	if err := a.DeleteSessions(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err := b.GetSession(ctx, uid, "claude", "s-1"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("session after delete: %v", err)
	}
	if _, _, err := New(Config{URL: base, Device: "x", Token: "wrong"}).Changes(ctx, 0); err == nil {
		t.Fatal("wrong token accepted")
	}
}

func hasLease(ls []Lease, uid, device string) bool {
	for _, l := range ls {
		if l.UID == uid && l.Device == device {
			return true
		}
	}
	return false
}

func TestPiSlug(t *testing.T) {
	if got := PiSlug("/nonexistent/x/work"); got != "--nonexistent-x-work--" {
		t.Fatalf("slug %q", got)
	}
	if got := PiSlug(`C:\Users\me\repo`); got != "--C--Users-me-repo--" {
		t.Fatalf("windows slug %q", got)
	}
}

func TestRestorePiSessionRewritesCwd(t *testing.T) {
	agentDir, work := t.TempDir(), t.TempDir()
	data := []byte(`{"type":"session","version":3,"id":"s-9","timestamp":"2026-11-23T12:58:54.754Z","cwd":"/elsewhere"}` + "\n" + `{"type":"message"}` + "\n")
	p, err := RestorePiSession(agentDir, work, "s-9", data)
	if err != nil || filepath.Base(filepath.Dir(p)) != PiSlug(work) || filepath.Base(p) != "2026-11-23T12-58-54-754Z_s-9.jsonl" {
		t.Fatalf("%v %s", err, p)
	}
	b, _ := os.ReadFile(p)
	real, _ := filepath.EvalSymlinks(work)
	if !contains(string(b), `"cwd":"`+real+`"`) || !contains(string(b), `{"type":"message"}`) {
		t.Fatalf("restored %s", b)
	}
	os.WriteFile(p, []byte("local newer\n"), 0o600)
	if q, _ := RestorePiSession(agentDir, t.TempDir(), "s-9", data); q != p {
		t.Fatalf("local copy not kept: %s", q)
	}
}
