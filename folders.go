package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
)

// The working folder is the agent's cwd: it decides which repo CLAUDE.md /
// AGENTS.md the agent reads, where its tools run, and under which folder its
// session is stored. Left at ~/Documents/GitHub an agent only has the global
// instructions and must find the repo itself, so choosing a folder has to be
// one click: recent folders first, then every repo under ~/Documents/GitHub
// (one level of grouping folders such as GUI-Desktop-Apps included), then
// the native dialog for anything else.

type folderState struct {
	open    bool
	query   string
	repos   []string // absolute paths, sorted by their path under the root
	loading bool
}

// loadRepos scans the repo root off the UI thread.
func (a *app) loadRepos() {
	if a.folders.loading {
		return
	}
	a.folders.loading = true
	root := defaultDir()
	go func() {
		repos := scanRepos(root)
		a.host.Update(func() {
			a.folders.loading = false
			a.folders.repos = repos
		})
	}()
}

// scanRepos lists git checkouts directly under root, and those one level
// down inside folders that are not repos themselves.
func scanRepos(root string) []string {
	var out []string
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		dir := filepath.Join(root, e.Name())
		if isDir(filepath.Join(dir, ".git")) || isFile(filepath.Join(dir, ".git")) {
			out = append(out, dir)
			continue
		}
		subs, _ := os.ReadDir(dir)
		for _, s := range subs {
			sub := filepath.Join(dir, s.Name())
			if s.IsDir() && !strings.HasPrefix(s.Name(), ".") && (isDir(filepath.Join(sub, ".git")) || isFile(filepath.Join(sub, ".git"))) {
				out = append(out, sub)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i]) < strings.ToLower(out[j]) })
	return out
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// recentDirs are the folders of the chats, most recent first, without the
// repo root itself and without folders that no longer exist here.
func (a *app) recentDirs(limit int) []string {
	root := filepath.Clean(defaultDir())
	seen := map[string]bool{root: true}
	var out []string
	for _, ch := range a.chats { // newest first
		d := filepath.Clean(expandHome(ch.dir))
		if seen[d] || !isDir(d) {
			continue
		}
		seen[d] = true
		out = append(out, d)
		if len(out) == limit {
			break
		}
	}
	return out
}

// folderLabel shows a folder by its path under the repo root, else with ~.
func folderLabel(dir string) string {
	root := defaultDir()
	if rel, err := filepath.Rel(root, dir); err == nil && !strings.HasPrefix(rel, "..") && rel != "." {
		return filepath.ToSlash(rel)
	}
	if home, err := os.UserHomeDir(); err == nil && strings.HasPrefix(dir, home) {
		return "~" + strings.TrimPrefix(dir, home)
	}
	return dir
}

type folderChoice struct {
	section string
	dir     string
}

func (a *app) folderChoices() []folderChoice {
	q := strings.ToLower(strings.TrimSpace(a.folders.query))
	match := func(d string) bool { return q == "" || strings.Contains(strings.ToLower(folderLabel(d)), q) }
	var out []folderChoice
	recent := map[string]bool{}
	for _, d := range a.recentDirs(6) {
		if match(d) {
			out = append(out, folderChoice{T("TERAKHIR"), d})
			recent[d] = true
		}
	}
	for _, d := range a.folders.repos {
		if !recent[d] && match(d) {
			out = append(out, folderChoice{T("REPO DI ") + strings.ToUpper(folderLabel(defaultDir())), d})
		}
	}
	return out
}

// chooseDir points the current chat at dir. A chat that already talked to
// its agent keeps its folder (its session lives there) and a new chat opens
// in dir with the same agent, model and account.
func (a *app) chooseDir(dir string) {
	a.folders.open = false
	ch := a.cur()
	if a.quitting || ch.busy || dir == "" {
		return
	}
	if filepath.Clean(expandHome(ch.dir)) == filepath.Clean(dir) {
		ch.focus = true
		return
	}
	if ch.empty() && ch.sessionID == "" {
		ch.dir = dir
		ch.focus = true
		a.persist()
		return
	}
	model, account := ch.model, ch.account
	a.openChat(ch.agent, dir)
	a.cur().model, a.cur().account = model, account
	a.persist()
}

func (a *app) toggleFolders() {
	if a.closed || a.quitting || a.cur().busy {
		return
	}
	a.folders.open, a.folders.query = !a.folders.open, ""
	if a.folders.open {
		a.loadRepos()
	}
}

// browseFolder opens the native folder dialog (main.go sets it; nil in tests).
func (a *app) browse() {
	if a.browseFolder == nil {
		return
	}
	a.folders.open = false
	start := expandHome(a.cur().dir)
	pick := a.browseFolder
	go func() {
		if dir, ok := pick(start); ok {
			a.host.Update(func() { a.chooseDir(dir) })
		}
	}()
}

// folderPicker is the title bar's folder control: the current folder as a
// button that opens the list, and the path field for typing one.
func (a *app) folderPicker(c *ui.Context, p *palette) {
	ch := a.cur()
	ui.Row(c).Grow(1).MinWidth(0).MaxWidth(560).Height(30).Padding(0, 4, 0, 4).Gap(4).AlignItems(ui.Center).
		Radius(8).Background(p.base).Border(1, p.line).Children(func() {
		btn := ui.ButtonBase(c).Height(24).Padding(0, 6).Radius(6).Label(T("Pilih folder kerja")).
			Disabled(ch.busy || a.quitting)
		btn.OnClick(a.toggleFolders)
		btn.Tooltip(T("Pilih folder kerja") + " · " + shortcutHint("O"))
		if btn.Hovered() || a.folders.open {
			btn.Background(p.hover)
		}
		btn.Children(func() {
			ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, icFolder).FontSize(13).TextColor(p.accent)
				ui.Icon(c, icDown).FontSize(10).TextColor(p.faint)
			})
		})
		ui.TextInputBase(c, &ch.dir).Label(T("Folder kerja")).Font(monoFont).FontSize(12).
			TextColor(p.text).Grow(1).MinWidth(0).Disabled(ch.busy || a.quitting).OnChange(a.persistSoon)
		ui.PopoverBase(c, btn, &a.folders.open, func(panel ui.Element) {
			panel.AttachTo(btn, ui.AnchorBottomLeft, ui.AnchorTopLeft).MarginY(6).
				Width(420).Padding(6).Gap(2).Radius(12).Background(p.raised).Border(1, p.line).
				Shadow(0, 12, 32, 0, ui.RGBA(0, 0, 0, 0.28))
			in := ui.TextInputBase(c, &a.folders.query).Label(T("Cari folder")).Placeholder(T("Cari repo…")).FontSize(13).
				Height(32).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).FillWidth().AutoFocus()
			choices := a.folderChoices()
			in.OnTextKey(func(k ui.TextKey) bool {
				if k.Key == ui.KeyEnter && k.Mods == 0 && len(choices) > 0 {
					a.chooseDir(choices[0].dir)
					return true
				}
				return false
			})
			ui.Scroll(c).MaxHeight(420).FillWidth().Children(func() {
				ui.Column(c).FillWidth().Gap(1).Padding(4, 0).Children(func() {
					last := ""
					for _, fc := range choices {
						if fc.section != last {
							last = fc.section
							ui.Text(c, fc.section).Font(monoFont).FontSize(10.5).TextColor(p.faint).Padding(8, 8, 4, 8)
						}
						c.Key(fc.section + fc.dir)
						a.folderRow(c, p, fc.dir)
					}
					switch {
					case len(choices) == 0 && a.folders.loading:
						ui.Text(c, T("Memindai repo…")).FontSize(12.5).TextColor(p.muted).Padding(8)
					case len(choices) == 0:
						ui.Text(c, T("Tidak ada folder yang cocok")).FontSize(12.5).TextColor(p.muted).Padding(8)
					}
				})
			})
			if a.browseFolder != nil {
				b := ui.ButtonBase(c).FillWidth().Height(32).Padding(0, 8).Radius(8).Label(T("Pilih folder lain…"))
				b.OnClick(a.browse)
				if b.Hovered() {
					b.Background(p.hover)
				}
				b.Children(func() {
					ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, icFolder).FontSize(13).TextColor(p.muted)
						ui.Text(c, T("Pilih folder lain…")).FontSize(12.5).TextColor(p.text)
					})
				})
			}
			if !a.cur().empty() {
				ui.Text(c, T("Chat ini sudah punya sesi di foldernya; folder lain membuka chat baru.")).
					FontSize(11).TextColor(p.faint).Wrap().Padding(4, 8)
			}
		})
	})
}

func (a *app) folderRow(c *ui.Context, p *palette, dir string) {
	label := folderLabel(dir)
	name, parent := filepath.Base(dir), filepath.Dir(label)
	current := filepath.Clean(expandHome(a.cur().dir)) == dir
	b := ui.ButtonBase(c).FillWidth().Height(32).Padding(0, 8).Radius(8).Label("Folder " + label)
	b.OnClick(func() { a.chooseDir(dir) })
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.Children(func() {
		ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, name).FontSize(13).TextColor(p.text).SingleLine()
			if parent != "." && parent != "" {
				ui.Text(c, parent).Font(monoFont).FontSize(10.5).TextColor(p.faint).SingleLine().MinWidth(0)
			}
			ui.Spacer(c)
			if current {
				ui.Icon(c, icCheck).FontSize(14).TextColor(p.accent)
			}
		})
	})
}

// tildePath shows a path under home with ~, as the owner types it.
func tildePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" && (p == home || strings.HasPrefix(p, home+string(filepath.Separator))) {
		return "~" + strings.TrimPrefix(p, home)
	}
	return p
}
