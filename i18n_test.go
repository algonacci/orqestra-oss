package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Every literal wrapped in T, Tf or N has English, and every English entry is
// still used: a new text without a translation fails here, not in front of
// an English-speaking user.
func TestEveryTextHasEnglish(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	fs := token.NewFileSet()
	used := map[string]bool{}
	var missing []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || strings.HasPrefix(f, "i18n_en") {
			continue
		}
		af, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(af, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) == 0 {
				return true
			}
			id, ok := call.Fun.(*ast.Ident)
			if !ok || (id.Name != "T" && id.Name != "Tf" && id.Name != "N") {
				return true
			}
			s, ok := constString(call.Args[0])
			if !ok {
				return true // a variable: its values are checked where they are written
			}
			used[s] = true
			if _, ok := en[s]; !ok {
				missing = append(missing, fs.Position(call.Args[0].Pos()).String()+": "+strconv.Quote(s))
			}
			return true
		})
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d text(s) without English:\n%s", len(missing), strings.Join(missing, "\n"))
	}
	var unused []string
	for k := range en {
		if !used[k] && !dynamicKeys[k] {
			unused = append(unused, strconv.Quote(k))
		}
	}
	sort.Strings(unused)
	if len(unused) > 0 {
		t.Errorf("%d English entr(ies) no longer used: %s", len(unused), strings.Join(unused, ", "))
	}
	for k, v := range en {
		if strings.Count(k, "%") != strings.Count(v, "%") {
			t.Errorf("format verbs differ: %q → %q", k, v)
		}
	}
}

// constString is a string literal, or literals joined with +.
func constString(e ast.Expr) (string, bool) {
	switch x := e.(type) {
	case *ast.BasicLit:
		if x.Kind != token.STRING {
			return "", false
		}
		s, err := strconv.Unquote(x.Value)
		return s, err == nil
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return "", false
		}
		l, ok1 := constString(x.X)
		r, ok2 := constString(x.Y)
		return l + r, ok1 && ok2
	case *ast.ParenExpr:
		return constString(x.X)
	}
	return "", false
}

// dynamicKeys are translated through a variable (T(label)) rather than a
// literal; they are listed so the unused check keeps them.
var dynamicKeys = map[string]bool{"Indonesia": true, "English": true}

func TestLanguageSwitch(t *testing.T) {
	a, _ := newTestApp(fakeRunner{})
	a.route = route{view: viewSettings}
	tt := ui.NewTester(a.view, 1280, 900)
	if !tt.HasText("Bahasa") {
		t.Fatal("no language setting")
	}
	if err := tt.Click("Bahasa English"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if a.prefs.Language != langEN || !tt.HasText("Language") || tt.HasText("Bahasa") {
		t.Fatalf("English not applied: %v", tt.Texts())
	}
	a.changePrefs(func(s *settings) { s.Language = langID })
	tt.Frame()
	if !tt.HasText("Bahasa") {
		t.Fatal("back to Indonesian")
	}
}
