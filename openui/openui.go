// Package openui parses the subset of OpenUI Lang that Orqestra renders natively.
package openui

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
)

type Kind int

const (
	Str Kind = iota
	Num
	Bool
	List
	Call
	Ref
	Pending // a reference to a name not written (yet)
	Err
)

type Value struct {
	Kind Kind
	Str  string  // Str text, Ref/Call/Pending name, Err message
	Num  float64 // Num
	B    bool    // Bool
	Args []Value // List items, Call arguments
	Line string  // the source line of a Call that failed to resolve, for Err
}

// Doc is a parsed block.
type Doc struct {
	Defs  map[string]Value
	Lines map[string]string // the source line of each name
	Order []string          // names in the order written
	Bad   []string          // lines that did not parse
}

// Parse defers an unfinished final line until the stream completes.
func Parse(src string, complete bool) Doc {
	d := Doc{Defs: map[string]Value{}, Lines: map[string]string{}}
	lines := strings.Split(src, "\n")
	if !complete && len(lines) > 0 {
		lines = lines[:len(lines)-1]
	}
	for _, ln := range lines {
		ln = strings.TrimSpace(ln)
		if ln == "" || strings.HasPrefix(ln, "//") || strings.HasPrefix(ln, "#") {
			continue
		}
		name, expr, ok := strings.Cut(ln, "=")
		name = strings.TrimSpace(name)
		if !ok || !isIdent(name) {
			d.Bad = append(d.Bad, ln)
			continue
		}
		p := &parser{s: []rune(strings.TrimSpace(expr))}
		v, err := p.expr(0)
		if err == nil {
			p.space()
			if p.i < len(p.s) {
				err = fmt.Errorf("sisa teks setelah ekspresi")
			}
		}
		if err != nil {
			d.Bad = append(d.Bad, ln)
			continue
		}
		if _, dup := d.Defs[name]; !dup {
			d.Order = append(d.Order, name)
		}
		d.Defs[name] = v
		d.Lines[name] = ln
	}
	return d
}

// Root falls back to the first assignment when the block omits root.
func (d Doc) Root(budget int) (Value, bool) {
	name := "root"
	if _, ok := d.Defs[name]; !ok {
		if len(d.Order) == 0 {
			return Value{}, false
		}
		name = d.Order[0]
	}
	r := resolver{d: d, left: budget, on: map[string]bool{}}
	return r.ref(name), true
}

type resolver struct {
	d    Doc
	left int // nodes still allowed: shared references cannot blow up the tree
	on   map[string]bool
}

func (r *resolver) ref(name string) Value {
	v, ok := r.d.Defs[name]
	if !ok {
		return Value{Kind: Pending, Str: name}
	}
	if r.on[name] {
		return Value{Kind: Err, Str: "referensi melingkar: " + name}
	}
	r.on[name] = true
	defer delete(r.on, name)
	out := r.val(v)
	if out.Kind == Call {
		out.Line = r.d.Lines[name]
	}
	return out
}

func (r *resolver) val(v Value) Value {
	if r.left--; r.left < 0 {
		return Value{Kind: Err, Str: "blok terlalu besar"}
	}
	switch v.Kind {
	case Ref:
		return r.ref(v.Str)
	case List, Call:
		out := v
		out.Args = make([]Value, 0, min(len(v.Args), r.left+1))
		for _, a := range v.Args {
			out.Args = append(out.Args, r.val(a))
			if r.left < 0 {
				break
			}
		}
		return out
	}
	return v
}

const maxDepth = 32

type parser struct {
	s []rune
	i int
}

func (p *parser) space() {
	for p.i < len(p.s) && unicode.IsSpace(p.s[p.i]) {
		p.i++
	}
}

func (p *parser) expr(depth int) (Value, error) {
	if depth > maxDepth {
		return Value{}, fmt.Errorf("terlalu dalam")
	}
	p.space()
	if p.i >= len(p.s) {
		return Value{}, fmt.Errorf("ekspresi kosong")
	}
	switch c := p.s[p.i]; {
	case c == '"':
		s, err := p.str()
		return Value{Kind: Str, Str: s}, err
	case c == '[':
		p.i++
		items, err := p.list(']', depth)
		return Value{Kind: List, Args: items}, err
	case c == '-' || c == '.' || unicode.IsDigit(c):
		j := p.i + 1
		for j < len(p.s) && (unicode.IsDigit(p.s[j]) || p.s[j] == '.' || p.s[j] == 'e' || p.s[j] == 'E' || p.s[j] == '-' || p.s[j] == '+') {
			j++
		}
		n, err := strconv.ParseFloat(string(p.s[p.i:j]), 64)
		p.i = j
		return Value{Kind: Num, Num: n}, err
	case isStart(c):
		j := p.i
		for j < len(p.s) && isPart(p.s[j]) {
			j++
		}
		name := string(p.s[p.i:j])
		p.i = j
		p.space()
		if p.i < len(p.s) && p.s[p.i] == '(' {
			p.i++
			args, err := p.list(')', depth)
			return Value{Kind: Call, Str: name, Args: args}, err
		}
		switch name {
		case "true", "false":
			return Value{Kind: Bool, B: name == "true"}, nil
		case "null":
			return Value{Kind: Str}, nil
		}
		return Value{Kind: Ref, Str: name}, nil
	}
	return Value{}, fmt.Errorf("karakter tak terduga %q", p.s[p.i])
}

func (p *parser) list(end rune, depth int) ([]Value, error) {
	var out []Value
	for {
		p.space()
		if p.i >= len(p.s) {
			return out, fmt.Errorf("kurang %q", end)
		}
		if p.s[p.i] == end {
			p.i++
			return out, nil
		}
		v, err := p.expr(depth + 1)
		if err != nil {
			return out, err
		}
		out = append(out, v)
		p.space()
		if p.i < len(p.s) && p.s[p.i] == ',' {
			p.i++
		}
	}
}

func (p *parser) str() (string, error) {
	p.i++ // opening quote
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		p.i++
		switch c {
		case '"':
			return b.String(), nil
		case '\\':
			if p.i >= len(p.s) {
				return "", fmt.Errorf("string tidak ditutup")
			}
			e := p.s[p.i]
			p.i++
			switch e {
			case 'n':
				b.WriteRune('\n')
			case 't':
				b.WriteRune('\t')
			default:
				b.WriteRune(e)
			}
		default:
			b.WriteRune(c)
		}
	}
	return "", fmt.Errorf("string tidak ditutup")
}

func isStart(c rune) bool { return c == '_' || unicode.IsLetter(c) }
func isPart(c rune) bool  { return c == '_' || unicode.IsLetter(c) || unicode.IsDigit(c) }

func isIdent(s string) bool {
	if s == "" {
		return false
	}
	for i, c := range s {
		if i == 0 && !isStart(c) || i > 0 && !isPart(c) {
			return false
		}
	}
	return true
}
