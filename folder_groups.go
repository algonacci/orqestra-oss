package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

type folderGroup struct {
	dir string
	idx []int
}

func cleanDir(dir string) string { return filepath.Clean(expandHome(dir)) }

// pinnedFolder is the deepest pinned folder holding dir, "" for none.
func (a *app) pinnedFolder(dir string) string {
	d, best := cleanDir(dir), ""
	for _, f := range a.prefs.Folders {
		f = cleanDir(f)
		rel, err := filepath.Rel(f, d)
		if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && len(f) > len(best) {
			best = f
		}
	}
	return best
}

func (a *app) folderGroups(rest []int) (groups []folderGroup, loose []int) {
	at := map[string]int{}
	for _, f := range a.prefs.Folders {
		f = cleanDir(f)
		if _, dup := at[f]; !dup {
			at[f] = len(groups)
			groups = append(groups, folderGroup{dir: f})
		}
	}
	for _, i := range rest {
		if f := a.pinnedFolder(a.chats[i].dir); f != "" {
			groups[at[f]].idx = append(groups[at[f]].idx, i)
		} else {
			loose = append(loose, i)
		}
	}
	slices.SortStableFunc(groups, func(x, y folderGroup) int {
		switch {
		case len(x.idx) == 0 || len(y.idx) == 0:
			return len(y.idx) - len(x.idx)
		case a.chats[x.idx[0]].updated.After(a.chats[y.idx[0]].updated):
			return -1
		case a.chats[y.idx[0]].updated.After(a.chats[x.idx[0]].updated):
			return 1
		}
		return 0
	})
	return groups, loose
}

func (a *app) pinFolder(dir string) {
	dir = cleanDir(dir)
	if dir == "." || !isDir(dir) || slices.ContainsFunc(a.prefs.Folders, func(f string) bool { return cleanDir(f) == dir }) {
		return
	}
	a.changePrefs(func(s *settings) { s.Folders = append(slices.Clone(s.Folders), dir) })
}

func (a *app) unpinFolder(dir string) {
	keep := func(list []string) []string {
		return slices.DeleteFunc(slices.Clone(list), func(f string) bool { return cleanDir(f) == dir })
	}
	a.changePrefs(func(s *settings) { s.Folders, s.FoldersCollapsed = keep(s.Folders), keep(s.FoldersCollapsed) })
}

func (a *app) folderCollapsed(dir string) bool {
	return slices.ContainsFunc(a.prefs.FoldersCollapsed, func(f string) bool { return cleanDir(f) == dir })
}

func (a *app) toggleFolderCollapsed(dir string) {
	if a.folderCollapsed(dir) {
		a.changePrefs(func(s *settings) {
			s.FoldersCollapsed = slices.DeleteFunc(slices.Clone(s.FoldersCollapsed), func(f string) bool { return cleanDir(f) == dir })
		})
		return
	}
	a.changePrefs(func(s *settings) { s.FoldersCollapsed = append(slices.Clone(s.FoldersCollapsed), dir) })
}

func (a *app) addFolder() {
	if a.browseFolder == nil {
		a.pinFolder(a.cur().dir)
		return
	}
	pick := a.browseFolder
	start := defaultDir()
	go func() {
		if dir, ok := pick(start); ok {
			a.host.Update(func() { a.pinFolder(dir) })
		}
	}()
}

func (a *app) newSessionIn(dir string) {
	if a.closed || a.quitting {
		return
	}
	a.navigate(route{view: viewSessions})
	ch := a.cur()
	if ch.draft() {
		ch.dir, ch.focus = dir, true
		a.persist()
		return
	}
	a.openChat(a.newSessionAgent(), dir)
}

func (a *app) folderHeader(c *ui.Context, p *palette, g folderGroup) {
	dir := g.dir
	collapsed := a.folderCollapsed(dir)
	ui.Row(c).FillWidth().Padding(12, 4, 2, 4).Gap(2).AlignItems(ui.Center).Children(func() {
		chev := icDown
		if collapsed {
			chev = icRight
		}
		b := ui.ButtonBase(c).Grow(1).MinWidth(0).Height(26).Padding(0, 6).Radius(6).Justify(ui.Start).
			Label(folderLabel(dir)).Tooltip(tildePath(dir))
		b.OnClick(func() { a.toggleFolderCollapsed(dir) })
		b.ContextMenu(func(m *ui.Menu) {
			if m.Item(T("Sesi baru di folder ini")).Chosen() {
				a.newSessionIn(dir)
			}
			if m.Item(T("Lepas dari sidebar")).Chosen() {
				a.unpinFolder(dir)
			}
		})
		if b.Hovered() {
			b.Background(p.hover)
		}
		b.Children(func() {
			ui.Row(c).FillWidth().Gap(6).AlignItems(ui.Center).Children(func() {
				ui.Icon(c, chev).FontSize(10).TextColor(p.faint)
				ui.Icon(c, icFolder).FontSize(12).TextColor(p.accent)
				ui.Text(c, folderLabel(dir)).FontSize(12).FontWeight(600).TextColor(p.text).SingleLine().Grow(1).MinWidth(0)
				ui.Text(c, strconv.Itoa(len(g.idx))).Font(monoFont).FontSize(10).TextColor(p.faint)
			})
		})
		iconButton(c, p, icPlus, Tf("Sesi baru di %s", folderLabel(dir)), func() { a.newSessionIn(dir) }).
			Tooltip(T("Sesi baru di folder ini"))
	})
}
