package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func writePNG(t *testing.T, path string, w, h int, noise bool) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if noise { // incompressible, so the file is large
		rand.New(rand.NewSource(1)).Read(img.Pix)
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestImageArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	dir := t.TempDir()
	img := filepath.Join(dir, "shot.png")
	writePNG(t, img, 4, 4, false)
	argsFile := filepath.Join(dir, "args")
	bin := filepath.Join(dir, "agent")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+argsFile+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		runner Runner
		want   string
	}{{Opencode{Bin: bin}, "--file\n" + img + "\n--\nhalo"}, {Pi{Bin: bin}, "--\n@" + img + "\nhalo"}} {
		collect(tc.runner, context.Background(), Request{Dir: dir, Prompt: "halo", Images: []string{img}})
		b, _ := os.ReadFile(argsFile)
		if !strings.HasSuffix(strings.TrimSpace(string(b)), tc.want) {
			t.Fatalf("%s args: %q", tc.runner.ID(), b)
		}
	}
}

// A multi-megabyte image goes in the first stdin message without blocking
// before the child reads it.
func TestClaudeSendsImageBlocks(t *testing.T) {
	bin, dir := askingCLI(t)
	img := filepath.Join(dir, "big.png")
	writePNG(t, img, 900, 900, true)
	if st, _ := os.Stat(img); st.Size() < 2<<20 {
		t.Fatalf("test image too small: %d", st.Size())
	}
	done := make(chan []Event, 1)
	go func() {
		done <- collect(Claude{Bin: bin}, context.Background(), Request{Dir: dir, Prompt: "lihat ini", Images: []string{img},
			Approve: func(context.Context, ApprovalRequest) Approval { return Approval{Allow: true} }})
	}()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("blocked writing a large image")
	}
	b, err := os.ReadFile(filepath.Join(dir, "prompt"))
	if err != nil {
		t.Fatal(err)
	}
	var msg struct {
		Message struct {
			Content []struct {
				Type   string `json:"type"`
				Text   string `json:"text"`
				Source struct {
					MediaType string `json:"media_type"`
					Data      string `json:"data"`
				} `json:"source"`
			} `json:"content"`
		} `json:"message"`
	}
	if err := json.Unmarshal(b, &msg); err != nil {
		t.Fatal(err)
	}
	c := msg.Message.Content
	if len(c) != 2 || c[0].Text != "lihat ini" || c[1].Type != "image" || c[1].Source.MediaType != "image/png" || len(c[1].Source.Data) < 2<<20 {
		t.Fatalf("content: %d blocks", len(c))
	}
}

func TestCheckAttachment(t *testing.T) {
	dir := t.TempDir()
	ok := filepath.Join(dir, "a.png")
	writePNG(t, ok, 2, 2, false)
	if img, err := CheckAttachment(ok); err != nil || !img {
		t.Fatal(img, err)
	}
	txt := filepath.Join(dir, "a.txt")
	os.WriteFile(txt, []byte("halo"), 0o600)
	if img, err := CheckAttachment(txt); err != nil || img {
		t.Fatal("text not a document", img, err)
	}
	big := filepath.Join(dir, "big.png")
	os.WriteFile(big, make([]byte, MaxImageBytes+1), 0o600)
	if _, err := CheckAttachment(big); err == nil || !strings.Contains(err.Error(), "5 MB") {
		t.Fatalf("big: %v", err)
	}
	doc := filepath.Join(dir, "big.pdf")
	os.WriteFile(doc, make([]byte, MaxDocBytes+1), 0o600)
	if _, err := CheckAttachment(doc); err == nil || !strings.Contains(err.Error(), "25 MB") {
		t.Fatalf("big doc: %v", err)
	}
	if _, err := CheckAttachment(dir); err == nil {
		t.Fatal("folder accepted")
	}
}
