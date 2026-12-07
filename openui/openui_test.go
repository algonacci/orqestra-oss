package openui

import (
	"testing"
	"time"
)

func TestParseAndResolve(t *testing.T) {
	src := `root = Stack([title, pick])
title = Heading("Pendapatan \"Nov\"")
pick = Choices("Lanjut?", ["A", "B"])
oops = Stack([
`
	d := Parse(src, true)
	if len(d.Bad) != 1 || len(d.Order) != 3 { // OUI-002: one broken line, the rest parse
		t.Fatalf("bad %v order %v", d.Bad, d.Order)
	}
	r, _ := d.Root(500)
	if r.Kind != Call || r.Str != "Stack" || len(r.Args[0].Args) != 2 || r.Args[0].Args[0].Args[0].Str != `Pendapatan "Nov"` {
		t.Fatalf("root %+v", r)
	}
	// OUI-005: streaming without the half-written last line gives the same tree.
	s := Parse("root = Stack([title, pick])\ntitle = Heading(\"x\")\npick = Choi", false)
	sr, _ := s.Root(500)
	if sr.Args[0].Args[1].Kind != Pending {
		t.Fatalf("streaming %+v", sr)
	}
}

// OUI-001: cycles, shared references and junk end quickly without panic.
func TestHostileInput(t *testing.T) {
	cases := []string{
		"a = Stack([a])",
		"a = Stack([b, b, b, b])\nb = Stack([c, c, c, c])\nc = Stack([d, d, d, d])\nd = Stack([e, e, e, e])\ne = Stack([f, f, f, f])\nf = Text(\"x\")",
		"a = " + string(make([]byte, 2000)),
		"a = [[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[[]]]",
		"= = =\n\"\n(",
	}
	for _, src := range cases {
		done := make(chan struct{})
		go func() {
			defer close(done)
			d := Parse(src, true)
			d.Root(500)
		}()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatalf("hang on %q", src[:min(len(src), 40)])
		}
	}
}

func FuzzParse(f *testing.F) {
	f.Add("root = Stack([a])\na = Text(\"x\")")
	f.Fuzz(func(t *testing.T, s string) {
		d := Parse(s, false)
		d.Root(500)
	})
}
