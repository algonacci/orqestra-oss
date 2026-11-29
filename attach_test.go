package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"
)

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 3, 3))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A pasted screenshot and a dropped file become attachments (copied,
// owner-only) and go to the agent with the next message; they survive a
// restart in the transcript.
func TestImagesPastedAndDroppedGoToTheAgent(t *testing.T) {
	reqs := make(chan agent.Request, 2)
	a, h := newTestApp(fakeRunner{name: "claude", reqs: reqs, events: turn("terlihat", "s-1")})
	a.attachRoot = t.TempDir()
	src := filepath.Join(t.TempDir(), "screenshot.png")
	if err := os.WriteFile(src, pngBytes(t), 0o644); err != nil {
		t.Fatal(err)
	}
	tt := ui.NewTester(a.view, 1440, 860)
	tt.Click("Pesan")
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngBytes(t)))))
	tt.Key(ui.Cmd, ui.KeyV)
	h.next(t) // stored off the UI thread
	r, ok := tt.Find("Pesan")
	if !ok {
		t.Fatal("no composer")
	}
	if !tt.DropFiles(r.X+5, r.Y+5, src) {
		t.Fatal("composer did not take the drop")
	}
	tt.Frame()
	h.next(t)
	ch := a.cur()
	if len(ch.attach) != 2 || ch.attachErr != "" {
		t.Fatalf("attachments %v %q", ch.attach, ch.attachErr)
	}
	for _, p := range ch.attach {
		st, err := os.Stat(p)
		if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) || !strings.HasPrefix(p, a.attachRoot) {
			t.Fatalf("stored %s: %v %v", p, st, err)
		}
	}
	tt.Frame()
	if !tt.HasText("screenshot.png") {
		t.Fatal("attachment not shown")
	}
	// Images alone can be sent.
	a.send()
	select {
	case req := <-reqs:
		if len(req.Images) != 2 || req.Prompt != "See the attached image." {
			t.Fatalf("request %+v", req)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("not sent")
	}
	h.drain(t, ch)
	if len(ch.attach) != 0 || len(ch.msgs[0].images) != 2 {
		t.Fatal("attachments not moved to the message")
	}
	b, _ := newTestApp(fakeRunner{name: "claude"})
	if err := b.restore(a.snapshot()); err != nil {
		t.Fatal(err)
	}
	if len(b.cur().msgs[0].images) != 2 {
		t.Fatal("images lost on restart")
	}
}

func TestNonImageRejected(t *testing.T) {
	a, h := newTestApp(fakeRunner{name: "claude"})
	a.attachRoot = t.TempDir()
	txt := filepath.Join(t.TempDir(), "catatan.txt")
	os.WriteFile(txt, []byte("bukan gambar"), 0o600)
	a.attachFiles(a.cur(), []string{txt})
	h.next(t)
	if len(a.cur().attach) != 0 || !strings.Contains(a.cur().attachErr, "is not a PNG") {
		t.Fatalf("%v %q", a.cur().attach, a.cur().attachErr)
	}
}
