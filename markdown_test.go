package main

import (
	"strings"
	"testing"
	"time"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

const reply = "Ini **tebal** dan `kode`.\n\n- satu\n- dua\n\n```go\nfmt.Println(\"halo\")\n```\n"

func hasPart(texts []string, sub string) bool {
	for _, s := range texts {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// Agent replies render as Markdown: syntax characters disappear, list items
// and code survive as their text, while streaming and once complete.
func TestRepliesRenderMarkdown(t *testing.T) {
	events := []agent.Event{{Kind: agent.Session, SessionID: "s-1"}}
	half := len(reply) / 2
	events = append(events, agent.Event{Kind: agent.TextDelta, Text: reply[:half]})
	a, h := newTestApp(fakeRunner{events: append(events, agent.Event{Kind: agent.TextDelta, Text: reply[half:]}, agent.Event{Kind: agent.Done})})
	ch := a.cur()
	tt := ui.NewTester(a.view, 1120, 760)
	ch.input = "jelaskan"
	a.send()
	h.next(t) // session
	h.next(t) // first half: streaming view
	tt.Frame()
	// Stream reveals text over a few frames; the start is enough here.
	if !ch.busy || ch.streaming == nil || !hasPart(tt.Texts(), "Ini") {
		t.Fatalf("streaming half not shown: %v", tt.Texts())
	}
	for ch.busy {
		h.next(t)
	}
	tt.Advance(2 * time.Second) // let the word-by-word reveal finish
	texts := tt.Texts()
	for _, want := range []string{"tebal", "kode", "satu", "dua", `fmt.Println("halo")`} {
		if !hasPart(texts, want) {
			t.Fatalf("%q missing from %v", want, texts)
		}
	}
	for _, raw := range []string{"**tebal**", "```", "- satu"} {
		if hasPart(texts, raw) {
			t.Fatalf("raw Markdown %q shown: %v", raw, texts)
		}
	}
}

// Each theme has its own options so cached layouts never mix palettes.
func TestMarkdownFollowsTheme(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	a.prefs.Theme = "light"
	light := a.markdown()
	a.prefs.Theme = "dark"
	dark := a.markdown()
	if light == dark || light.Theme.Text != lightPalette.text || dark.Theme.Text != darkPalette.text {
		t.Fatal("markdown options do not follow the theme")
	}
	if a.markdown() != dark {
		t.Fatal("options must be stable across frames")
	}
}
