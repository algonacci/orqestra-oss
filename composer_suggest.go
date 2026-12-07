package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/algonacci/orqestra-oss/agent"
	"github.com/egoist/mygo/ui"
)

const (
	suggestMax   = 8
	fileIndexMax = 20000
)

type fileIndex struct {
	files   []string
	loading bool
	at      time.Time
}

type suggestion struct {
	insert, label, detail string
}

// Complete the final token, with slash commands only at the start of a prompt.
func composerToken(input string) (kind byte, start int, query string) {
	if strings.HasPrefix(input, "/") && !strings.ContainsFunc(input, unicode.IsSpace) {
		return '/', 0, input[1:]
	}
	if i := strings.LastIndexFunc(input, unicode.IsSpace); i >= 0 {
		_, width := utf8.DecodeRuneInString(input[i:])
		start = i + width
	}
	if tok := input[start:]; strings.HasPrefix(tok, "@") {
		return '@', start, tok[1:]
	}
	return 0, 0, ""
}

func listFiles(ctx context.Context, dir string) []string {
	out, err := agent.CommandContext(ctx, "git", "-C", dir, "ls-files", "-z", "--deduplicate", "--cached", "--others", "--exclude-standard").Output()
	if err == nil {
		files := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00")
		if len(files) > fileIndexMax {
			files = files[:fileIndexMax]
		}
		return slices.DeleteFunc(files, func(s string) bool { return s == "" })
	}
	var files []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil || len(files) >= fileIndexMax {
			return filepath.SkipAll
		}
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(dir, p)
		if d.IsDir() {
			if rel != "." && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules" || strings.Count(rel, string(filepath.Separator)) >= 3) {
				return filepath.SkipDir
			}
			return nil
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	return files
}

func (a *app) refreshSuggestions(ch *chat) {
	ch.suggestOff = ""
	ch.suggestSel = 0
	kind, _, _ := composerToken(ch.input)
	switch kind {
	case '@':
		dir := expandHome(ch.dir)
		if a.fileIndex == nil {
			a.fileIndex = map[string]*fileIndex{}
		}
		index := a.fileIndex[dir]
		if index == nil {
			index = &fileIndex{}
			a.fileIndex[dir] = index
		}
		if index.loading || (!index.at.IsZero() && a.now().Sub(index.at) <= time.Minute) {
			return
		}
		index.loading = true
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			files := listFiles(ctx, dir)
			a.host.Update(func() { index.files, index.loading, index.at = files, false, a.now() })
		}()
	case '/':
		if a.skills != nil || a.skillsLoading || a.home == "" {
			return
		}
		a.skillsLoading = true
		home := a.home
		go func() {
			skills := installedSkills(home)
			a.host.Update(func() { a.skills, a.skillsLoading = skills, false })
		}()
	}
}

func installedSkills(home string) []string {
	seen := map[string]bool{}
	skills := []string{}
	for _, dir := range []string{filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".agents", "skills")} {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			name := entry.Name()
			if !strings.HasPrefix(name, ".") && !seen[name] && isFile(filepath.Join(dir, name, "SKILL.md")) {
				seen[name] = true
				skills = append(skills, name)
			}
		}
	}
	sort.Strings(skills)
	return skills
}

func matchRank(path, q string) int {
	if q == "" {
		return 2
	}
	p, base := strings.ToLower(path), strings.ToLower(filepath.Base(path))
	q = strings.ToLower(q)
	switch {
	case strings.HasPrefix(base, q):
		return 0
	case strings.Contains(base, q):
		return 1
	case strings.Contains(p, q):
		return 2
	}
	return -1
}

func bestMatches(items []string, q string) []string {
	type hit struct {
		s    string
		rank int
	}
	var hits []hit
	for _, s := range items {
		if r := matchRank(s, q); r >= 0 {
			hits = append(hits, hit{s, r})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].rank != hits[j].rank {
			return hits[i].rank < hits[j].rank
		}
		return len(hits[i].s) < len(hits[j].s)
	})
	var out []string
	for i := 0; i < len(hits) && i < suggestMax; i++ {
		out = append(out, hits[i].s)
	}
	return out
}

func (a *app) suggestions(ch *chat) []suggestion {
	if ch.input == ch.suggestOff {
		return nil
	}
	kind, _, q := composerToken(ch.input)
	var out []suggestion
	switch kind {
	case '@':
		index := a.fileIndex[expandHome(ch.dir)]
		if index == nil {
			return nil
		}
		for _, f := range bestMatches(index.files, q) {
			out = append(out, suggestion{insert: "@" + f + " ", label: filepath.Base(f), detail: f})
		}
	case '/':
		for _, s := range bestMatches(a.skills, q) {
			out = append(out, suggestion{insert: "/" + s + " ", label: "/" + s, detail: T("skill")})
		}
	}
	return out
}

func applySuggestion(input string, s suggestion) string {
	_, start, _ := composerToken(input)
	return input[:start] + s.insert
}

func (a *app) suggestKey(ch *chat, k ui.TextKey) bool {
	if k.Text() != ch.input {
		return false
	}
	list := a.suggestions(ch)
	if len(list) == 0 {
		return false
	}
	ch.suggestSel = min(ch.suggestSel, len(list)-1)
	switch {
	case k.Key == ui.KeyDown && k.Mods == 0:
		ch.suggestSel = (ch.suggestSel + 1) % len(list)
	case k.Key == ui.KeyUp && k.Mods == 0:
		ch.suggestSel = (ch.suggestSel + len(list) - 1) % len(list)
	case k.Key == ui.KeyEscape:
		ch.suggestOff = k.Text()
	case (k.Key == ui.KeyTab || k.Key == ui.KeyEnter) && k.Mods == 0:
		ch.input = applySuggestion(k.Text(), list[ch.suggestSel])
		k.SetText(ch.input)
		ch.focus = true
		ch.suggestSel = 0
		a.persistSoon()
	default:
		return false
	}
	return true
}

func (a *app) suggestList(c *ui.Context, p *palette, ch *chat) {
	list := a.suggestions(ch)
	if len(list) == 0 {
		return
	}
	selected := min(ch.suggestSel, len(list)-1)
	ui.Column(c).FillWidth().Gap(1).Padding(4).Radius(8).Background(p.base).Border(1, p.line).Label(T("Saran")).Children(func() {
		for i, s := range list {
			c.Key("suggest:" + s.insert)
			b := ui.ButtonBase(c).FillWidth().Height(26).Padding(0, 8).Radius(6).Justify(ui.Start).Label(s.label)
			b.OnClick(func() {
				ch.input, ch.focus, ch.suggestSel = applySuggestion(ch.input, s), true, 0
				a.persistSoon()
			})
			if i == selected || b.Hovered() {
				b.Background(p.soft)
			}
			b.Children(func() {
				ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
					ui.Text(c, s.label).Font(monoFont).FontSize(12).TextColor(p.text).SingleLine()
					ui.Text(c, s.detail).Font(monoFont).FontSize(10.5).TextColor(p.faint).SingleLine().Grow(1).MinWidth(0)
				})
			})
		}
		ui.Text(c, T("↑↓ pilih · Tab/Enter sisipkan · Esc tutup")).FontSize(10.5).TextColor(p.faint).Padding(2, 8)
	})
}
