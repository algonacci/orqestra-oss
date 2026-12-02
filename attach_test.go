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
	tt.Command("paste") // ⌘V on macOS comes through Edit › Paste, not as a key
	h.next(t)           // stored off the UI thread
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
		if len(req.Images) != 2 || req.Prompt != "See the attachment." {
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

// Key ⌘V still attaches, and text still pastes as text.
func TestPasteKeyAndText(t *testing.T) {
	a, h := newTestApp(fakeRunner{name: "claude"})
	a.attachRoot = t.TempDir()
	tt := ui.NewTester(a.view, 1440, 860)
	tt.Click("Pesan")
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.PNG, pngBytes(t)))))
	tt.Key(ui.Cmd, ui.KeyV)
	h.next(t)
	tt.SetClipboardData(transfer.New(transfer.NewItem(transfer.Bytes(transfer.Text, []byte("halo")))))
	tt.Command("paste")
	tt.Frame()
	if ch := a.cur(); len(ch.attach) != 1 || ch.input != "halo" {
		t.Fatalf("attach %v input %q", ch.attach, ch.input)
	}
}

// Documents go to the agent as paths in the prompt, images as images; the
// transcript keeps the text as typed.
func TestDocumentsGoAsPaths(t *testing.T) {
	reqs := make(chan agent.Request, 2)
	a, h := newTestApp(fakeRunner{name: "claude", reqs: reqs, events: turn("ok", "s-1")})
	a.attachRoot = t.TempDir()
	src := t.TempDir()
	doc := filepath.Join(src, "catatan.txt")
	os.WriteFile(doc, []byte("bukan gambar"), 0o600)
	noext := filepath.Join(src, "layar")
	os.WriteFile(noext, pngBytes(t), 0o600)
	big := filepath.Join(src, "besar.pdf")
	os.WriteFile(big, make([]byte, agent.MaxDocBytes+1), 0o600)
	a.attachFiles(a.cur(), []string{doc, noext, big, src})
	h.next(t)
	ch := a.cur()
	if len(ch.attach) != 2 || !strings.Contains(ch.attachErr, "25 MB") || !strings.Contains(ch.attachErr, "folder") {
		t.Fatalf("%v %q", ch.attach, ch.attachErr)
	}
	ch.input = "cek ini"
	a.send()
	req := <-reqs
	if len(req.Images) != 1 || !strings.HasSuffix(req.Images[0], "layar.png") {
		t.Fatalf("images %v", req.Images)
	}
	if !strings.HasPrefix(req.Prompt, "cek ini\n\n") || strings.Count(req.Prompt, ch.msgs[0].images[0]) != 1 {
		t.Fatalf("prompt %q", req.Prompt)
	}
	if ch.msgs[0].text != "cek ini" {
		t.Fatalf("transcript %q", ch.msgs[0].text)
	}
	h.drain(t, ch)
}
