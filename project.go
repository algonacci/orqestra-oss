package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// Projects: a
// project belongs to one entity, has domains, and a workspace: a context
// folder whose CLAUDE.md / AGENTS.md agents load, a support chat (one fixed
// session), development sessions in the repo folder, and an orqestra.json in
// the context folder listing links and read-only checks. The manifest lives
// in git with the context, not in the app or its database.

const manifestFile = "orqestra.json"

type manifest struct {
	Version     int    `json:"version"`
	Description string `json:"description"`
	DevDir      string `json:"dev_dir"`
	Links       []struct {
		Label string `json:"label"`
		URL   string `json:"url"`
	} `json:"links"`
	Checks []struct {
		Label   string `json:"label"`
		Command string `json:"command"`
	} `json:"checks"`
	Boards []boardDef `json:"boards"` // board.go
}

type checkResult struct {
	out     string
	ok      bool
	at      time.Time
	running bool
}

// projectRT is a project's runtime state: its manifest and check results.
type projectRT struct {
	dir       string // context dir the manifest was read from
	m         *manifest
	err       string
	loading   bool
	devExists bool
	checks    map[string]checkResult
	boards    map[string]*boardState
}

const checkTimeout = 30 * time.Second

func (a *app) projectByID(id string) (store.Project, int) {
	for i, p := range a.ops.projects {
		if p.ID == id {
			return p, i
		}
	}
	return store.Project{}, -1
}

func (a *app) rt(id string) *projectRT {
	if a.projectRTs == nil {
		a.projectRTs = map[string]*projectRT{}
	}
	r := a.projectRTs[id]
	if r == nil {
		r = &projectRT{checks: map[string]checkResult{}}
		a.projectRTs[id] = r
	}
	return r
}

// loadManifest reads the project's orqestra.json off the UI thread.
func (a *app) loadManifest(id string) {
	p, i := a.projectByID(id)
	if i < 0 {
		return
	}
	r := a.rt(id)
	if r.loading {
		return
	}
	dir := expandHome(p.ContextDir)
	if dir == "" {
		r.dir, r.m, r.err = "", nil, ""
		return
	}
	r.loading = true
	read := a.readFile
	go func() {
		var m *manifest
		var errText string
		b, err := read(filepath.Join(dir, manifestFile))
		switch {
		case errors.Is(err, os.ErrNotExist):
			errText = Tf("Belum ada %s di folder konteks.", manifestFile)
		case err != nil:
			errText = err.Error()
		default:
			var v manifest
			if err := json.Unmarshal(b, &v); err != nil {
				errText = Tf("%s tidak valid: %s", manifestFile, err.Error())
			} else {
				m = &v
			}
		}
		devExists := false
		if m != nil && m.DevDir != "" {
			devExists = isDir(expandHome(m.DevDir))
		}
		a.host.Update(func() {
			r.loading, r.dir, r.m, r.err, r.devExists = false, dir, m, errText, devExists
			if a.route.view == viewBoard {
				if pid, _ := splitBoardID(a.route.id); pid == id {
					a.openBoard(a.route.id)
				}
			}
		})
	}()
}

// runChecks runs every check of the manifest at once, each off the UI
// thread with a timeout. The commands come from the owner's own manifest.
func (a *app) runChecks(id string) {
	r := a.rt(id)
	if r.m == nil {
		return
	}
	run := a.runCommand
	for _, c := range r.m.Checks {
		if r.checks[c.Label].running {
			continue
		}
		label, command := c.Label, c.Command
		prev := r.checks[label]
		prev.running = true
		r.checks[label] = prev
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), checkTimeout)
			out, err := run(ctx, command)
			timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
			cancel()
			out = strings.TrimSpace(out)
			if err != nil && out == "" {
				out = err.Error()
			}
			if timedOut {
				out, err = T("timeout setelah ")+checkTimeout.String(), context.DeadlineExceeded
			}
			res := checkResult{out: summary(out, 400), ok: err == nil, at: time.Now()}
			a.host.Update(func() { r.checks[label] = res })
		}()
	}
}

func runShell(ctx context.Context, command string) (string, error) {
	out, err := exec.CommandContext(ctx, "sh", "-c", command).CombinedOutput()
	return string(out), err
}

// saveProject updates the read model and queues the write.
func (a *app) saveProject(p store.Project, kind, summaryText string) error {
	p.Name = strings.TrimSpace(p.Name)
	if p.Name == "" {
		return errors.New(T("nama project kosong"))
	}
	for _, o := range a.ops.projects {
		if o.ID != p.ID && strings.EqualFold(o.Name, p.Name) && !a.mergedDuplicate(o.ID) && !a.mergedDuplicate(p.ID) {
			if !a.projectInScope(o) {
				return errors.New(Tf("project %q sudah ada (milik %s, tersembunyi oleh cakupan)", o.Name, a.entityName(o.Entity)))
			}
			return errors.New(Tf("project %q sudah ada", o.Name))
		}
	}
	if p.Status == "" {
		p.Status = "active"
	}
	if _, i := a.projectByID(p.ID); i >= 0 {
		a.ops.projects[i] = p
	} else {
		a.ops.projects = append(a.ops.projects, p)
		a.ops.counts.ActiveProjects++
	}
	sort.SliceStable(a.ops.projects, func(i, j int) bool {
		return strings.ToLower(a.ops.projects[i].Name) < strings.ToLower(a.ops.projects[j].Name)
	})
	saved := p
	saved.Domains = append([]string(nil), p.Domains...)
	a.write(func(s *store.Store) error { return s.SaveProject(saved) })
	ev := store.Event{ID: store.NewID(), Kind: kind, SubjectKind: "project", SubjectID: p.ID, EntityID: p.Entity,
		Actor: a.ops.owner, Summary: summaryText, At: a.now()}
	a.ops.events = append([]store.Event{ev}, a.ops.events...)
	a.write(func(s *store.Store) error { return s.Append(ev) })
	return nil
}

func (a *app) addProject() {
	name := strings.TrimSpace(a.forms.projectName)
	p := store.Project{ID: store.NewID(), Name: name, Entity: a.forms.projectEntity, Status: "active"}
	if err := a.saveProject(p, "project.created", T("Project dibuat · ")+name); err != nil {
		a.forms.projectErr = err.Error()
		return
	}
	a.forms.projectName, a.forms.projectErr = "", ""
	a.navigate(route{view: viewProject, id: p.ID})
}

func (a *app) setProjectDir(id, dir string) {
	p, i := a.projectByID(id)
	if i < 0 {
		return
	}
	dir = strings.TrimSpace(dir)
	if dir != "" {
		abs := expandHome(dir)
		if !isDir(abs) {
			a.forms.dirErr = T("Folder tidak ada: ") + dir
			return
		}
		dir = filepath.Clean(abs)
	}
	a.forms.dirErr = ""
	if dir == p.ContextDir {
		return
	}
	p.ContextDir = dir
	a.followDir(&p.MainSession, dir)
	_ = a.saveProject(p, "project.context_dir", Tf("Folder konteks %s · %s", p.Name, tildePath(dir)))
	a.forms.entityDir = tildePath(dir)
	a.rt(id).dir = "" // reload
	a.loadManifest(id)
}

// openProjectChat opens the project's support chat (one fixed session in
// the context folder) or, with dev, a new development session in the repo.
func (a *app) openProjectChat(id string, dev bool) {
	if a.closed || a.quitting || a.modal() {
		return
	}
	p, i := a.projectByID(id)
	if i < 0 {
		return
	}
	dir := p.ContextDir
	if dev {
		r := a.rt(id)
		if r.m == nil || r.m.DevDir == "" || !r.devExists {
			return
		}
		dir = expandHome(r.m.DevDir)
	} else {
		if dir == "" {
			a.navigate(route{view: viewProject, id: id})
			return
		}
		// A support chat made before the folder was changed (24 Nov).
		if main := p.MainSession; main != "" {
			a.followDir(&p.MainSession, dir)
			if p.MainSession != main {
				_ = a.saveProject(p, "project.support_chat", T("Chat support lama ditinggal di folder sebelumnya · ")+p.Name)
			}
		}
		if ch, idx := a.chatByUID(p.MainSession); ch != nil {
			a.openSession(idx)
			return
		}
	}
	agentIdx := 0
	for j, r := range a.runners {
		if r.ID() == "claude" {
			agentIdx = j
		}
	}
	a.openChat(agentIdx, dir)
	ch := a.cur()
	ch.projects = []string{id}
	if p.Entity != "" {
		ch.entities = []string{p.Entity}
	}
	ch.domains = append([]string(nil), p.Domains...)
	if !dev {
		p.MainSession = ch.uid
		_ = a.saveProject(p, "project.support_chat", T("Chat support dibuat · ")+p.Name)
	} else {
		a.logChatEvent(ch, "project.dev_session", "session", ch.uid, T("Sesi development · ")+p.Name, a.ops.owner)
	}
	a.persist()
	a.navigate(route{view: viewSessions})
	ch.focus = true
}

func (a *app) projectInScope(p store.Project) bool {
	if _, ok := a.scopeEntity(); !ok {
		return true
	}
	return p.Entity == a.prefs.Scope
}

func (a *app) entityName(id string) string {
	if e, i := a.entityByID(id); i >= 0 {
		return e.Name
	}
	return ""
}

func (a *app) projectSessions(id string) []int {
	var out []int
	for i, ch := range a.chats {
		if contains(ch.projects, id) {
			out = append(out, i)
		}
	}
	return out
}

// projectsView lists projects and creates new ones.
func (a *app) projectsView(c *ui.Context, p *palette) {
	page(c, p, T("Project"), T("Pekerjaan dengan entitas, domain, dan ruang kerja sendiri: chat support, sesi development, status, tautan."), nil, func() {
		card(c, p, T("PROJECT BARU"), func() {
			ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
				in := ui.TextInputBase(c, &a.forms.projectName).Label(T("Nama project baru")).Placeholder(T("mis. Acme HR")).
					FontSize(13).Height(32).Padding(0, 10).Radius(8).Background(p.base).Border(1, p.line).Grow(1)
				in.OnTextKey(func(k ui.TextKey) bool {
					if k.Key == ui.KeyEnter && k.Mods == 0 {
						a.forms.projectName = k.Text()
						a.addProject()
						k.SetText(a.forms.projectName)
						return true
					}
					return false
				})
				primaryButton(c, p, T("Buat project"), a.addProject)
			})
			ui.Text(c, T("Entitas utama")).FontSize(12).FontWeight(600).TextColor(p.text)
			ui.Column(c).FillWidth().Children(func() {
				for _, e := range a.ops.entities {
					if !e.Archived.IsZero() {
						continue
					}
					c.Key("pe:" + e.ID)
					id := e.ID
					toggleRow(c, p, e.Name, a.forms.projectEntity == id, func() {
						if a.forms.projectEntity == id {
							a.forms.projectEntity = ""
						} else {
							a.forms.projectEntity = id
						}
					})
				}
			})
			if a.forms.projectErr != "" {
				ui.Text(c, a.forms.projectErr).FontSize(12).TextColor(p.danger)
			}
		}).FillWidth()
		shown := 0
		card(c, p, T("PROJECT"), func() {
			merged := 0
			for _, pr := range a.ops.projects {
				if a.mergedDuplicate(pr.ID) {
					merged++
					continue
				}
				if !a.projectInScope(pr) {
					continue
				}
				shown++
				c.Key("project:" + pr.ID)
				r := route{view: viewProject, id: pr.ID}
				meta := Tf("%d sesi", len(a.projectSessions(pr.ID)))
				if !pr.Archived.IsZero() {
					meta += T(" · diarsipkan")
				}
				sub := a.entityName(pr.Entity)
				if sub == "" {
					sub = T("tanpa entitas")
				}
				a.activityRow(c, p, "▸", p.accent, sub, pr.Name, meta, func() { a.navigate(r) })
			}
			hidden := len(a.ops.projects) - merged - shown
			switch {
			case hidden > 0:
				name, _ := a.scopeEntity()
				empty(c, p, Tf("%d project tersembunyi oleh cakupan %s", hidden, name),
					T("Cakupan di titlebar hanya menampilkan project milik entitas itu."))
				link(c, p, T("Tampilkan semua entitas"), func() { a.setScope("") })
			case shown == 0:
				empty(c, p, T("Belum ada project"), T("Buat project di atas; ruang kerjanya terbuka setelah folder konteks diatur."))
			}
		}).FillWidth()
	})
}

// projectView is one project's workspace.
func (a *app) projectView(c *ui.Context, p *palette) {
	pr, i := a.projectByID(a.route.id)
	if i < 0 {
		page(c, p, T("Project tidak ditemukan"), T("Project ini dihapus atau berasal dari device lain."), nil, func() {})
		return
	}
	r := a.rt(pr.ID)
	sub := a.entityName(pr.Entity)
	if r.m != nil && r.m.Description != "" {
		if sub != "" {
			sub += " · "
		}
		sub += r.m.Description
	}
	services := c.Services()
	page(c, p, pr.Name, sub, func() {
		if pr.ContextDir != "" {
			label := T("Buka chat support")
			if ch, _ := a.chatByUID(pr.MainSession); ch == nil {
				label = T("Mulai chat support")
			}
			primaryButton(c, p, label, func() { a.openProjectChat(pr.ID, false) })
		}
	}, func() {
		if pr.ContextDir == "" {
			card(c, p, T("RUANG KERJA"), func() {
				empty(c, p, T("Folder konteks belum diatur"),
					Tf("Atur di Inspector (kanan). Agent yang dijalankan di folder itu memuat CLAUDE.md / AGENTS.md-nya, dan %s di sana mengisi tautan dan pemeriksaan halaman ini.", manifestFile))
			}).FillWidth()
		}
		card(c, p, T("KERJA"), func() {
			ui.Row(c).FillWidth().Gap(10).Children(func() {
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, "Support").FontSize(13).FontWeight(600).TextColor(p.text)
					ui.Text(c, T("Satu chat tetap untuk komplain dan pertanyaan: tempel pesan WA, agent menjawab dengan konteks project.")).
						FontSize(12).TextColor(p.muted).Wrap()
				})
				ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
					ui.Text(c, "Development").FontSize(13).FontWeight(600).TextColor(p.text)
					switch {
					case r.m == nil || r.m.DevDir == "":
						ui.Text(c, Tf("Folder repo belum diatur (dev_dir di %s).", manifestFile)).FontSize(12).TextColor(p.muted).Wrap()
					case !r.devExists:
						ui.Text(c, Tf("Repo belum ada di device ini: %s. Clone dulu bila ingin mengembangkan dari sini.", r.m.DevDir)).
							FontSize(12).TextColor(p.warn).Wrap()
					default:
						ui.Text(c, T("Sesi baru di ")+r.m.DevDir).FontSize(12).TextColor(p.muted).Wrap()
						linkButton(c, p, T("Sesi development baru"), func() { a.openProjectChat(pr.ID, true) })
					}
				})
			})
			idx := a.projectSessions(pr.ID)
			for _, i := range idx {
				ch := a.chats[i]
				c.Key("ps:" + ch.uid)
				mark, tone := "○", p.faint
				switch {
				case ch.pending != nil:
					mark, tone = "!", p.warn
				case ch.busy:
					mark, tone = "●", p.accent
				}
				who := a.runnerOf(ch).Name()
				if ch.uid == pr.MainSession {
					who = "support"
				}
				a.activityRow(c, p, mark, tone, who, chatTitle(ch), ago(a.now(), ch.updated), func() { a.openSession(i) })
			}
			if len(idx) == 0 {
				ui.Text(c, T("Belum ada sesi di project ini.")).FontSize(12).TextColor(p.faint)
			}
		}).FillWidth()
		if r.err != "" {
			card(c, p, strings.ToUpper(manifestFile), func() {
				ui.Text(c, r.err).FontSize(12.5).TextColor(p.warn).Wrap()
				linkButton(c, p, T("Muat ulang"), func() { a.loadManifest(pr.ID) })
			}).FillWidth()
		}
		if r.m != nil && len(r.m.Boards) > 0 {
			card(c, p, T("PAPAN"), func() {
				for _, d := range r.m.Boards {
					c.Key("board:" + d.ID)
					br := boardRoute(pr.ID, d.ID)
					meta := ""
					if st := r.boards[d.ID]; st != nil && !st.at.IsZero() {
						meta = T("diperbarui ") + ago(a.now(), st.at)
					}
					a.activityRow(c, p, "▦", p.accent, T("papan"), d.Title, meta, func() { a.navigate(br) })
				}
			}).FillWidth()
		}
		if r.m != nil && len(r.m.Checks) > 0 {
			card(c, p, T("STATUS · pemeriksaan baca-saja dari ")+manifestFile, func() {
				for _, ck := range r.m.Checks {
					res := r.checks[ck.Label]
					c.Key("check:" + ck.Label)
					ui.Row(c).FillWidth().Gap(10).AlignItems(ui.Start).Children(func() {
						mark, tone := "·", p.faint
						switch {
						case res.running:
							mark, tone = "…", p.accent
						case res.at.IsZero():
						case res.ok:
							mark, tone = "✓", p.ok
						default:
							mark, tone = "✗", p.danger
						}
						ui.Text(c, mark).Font(monoFont).FontSize(12).TextColor(tone).Width(12)
						ui.Text(c, ck.Label).FontSize(12.5).FontWeight(600).TextColor(p.text).Width(140).SingleLine()
						out := res.out
						if res.at.IsZero() && !res.running {
							out = T("belum dicek")
						}
						ui.Text(c, out).Font(monoFont).FontSize(11.5).TextColor(p.muted).Wrap().Selectable().Grow(1).MinWidth(0)
						if !res.at.IsZero() {
							ui.Text(c, res.at.Format("15:04")).Font(monoFont).FontSize(10.5).TextColor(p.faint)
						}
					}).Tooltip(ck.Command)
				}
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					ghostButton(c, p, T("Cek sekarang"), func() { a.runChecks(pr.ID) })
					ui.Text(c, Tf("Perintah dijalankan dari device ini, apa adanya dari %s; arahkan kursor ke baris untuk melihatnya.", manifestFile)).
						FontSize(11).TextColor(p.faint).Wrap()
				})
			}).FillWidth()
		}
		if r.m != nil && len(r.m.Links) > 0 {
			card(c, p, T("TAUTAN"), func() {
				for _, l := range r.m.Links {
					c.Key("link:" + l.URL)
					url := l.URL
					b := ui.ButtonBase(c).FillWidth().Padding(5, 8).Radius(8).Label(l.Label)
					b.OnClick(func() { services.OpenURL(url) })
					b.Tooltip(url)
					if b.Hovered() {
						b.Background(p.hover)
					}
					b.Children(func() {
						ui.Row(c).FillWidth().Gap(8).AlignItems(ui.Center).Children(func() {
							ui.Icon(c, icRight).FontSize(12).TextColor(p.accent)
							ui.Text(c, l.Label).FontSize(12.5).TextColor(p.text).SingleLine()
							ui.Text(c, url).Font(monoFont).FontSize(10.5).TextColor(p.faint).SingleLine().Grow(1).MinWidth(0)
						})
					})
				}
			}).FillWidth()
		}
	})
}

func (a *app) projectInspector(c *ui.Context, p *palette, pr store.Project) {
	inspectorTitle(c, p, "PROJECT", pr.Name)
	ent := a.entityName(pr.Entity)
	if ent == "" {
		ent = "—"
	}
	property(c, p, T("ENTITAS UTAMA"), ent)
	property(c, p, "STATUS", pr.Status)
	ui.Divider(c)
	ui.Text(c, T("Domain")).FontSize(12).FontWeight(600).TextColor(p.text)
	ui.Column(c).FillWidth().Children(func() {
		for _, d := range a.ops.domains {
			if !d.Archived.IsZero() && !contains(pr.Domains, d.ID) {
				continue
			}
			c.Key("pd:" + d.ID)
			id := d.ID
			toggleRow(c, p, d.Name, contains(pr.Domains, id), func() {
				q, _ := a.projectByID(pr.ID)
				if contains(q.Domains, id) {
					var kept []string
					for _, v := range q.Domains {
						if v != id {
							kept = append(kept, v)
						}
					}
					q.Domains = kept
				} else {
					q.Domains = append(append([]string(nil), q.Domains...), id)
				}
				_ = a.saveProject(q, "project.updated", T("Domain project diubah · ")+q.Name)
			})
		}
	})
	ui.Divider(c)
	if a.forms.dirFor != "p:"+pr.ID {
		a.forms.dirFor, a.forms.entityDir, a.forms.dirErr = "p:"+pr.ID, tildePath(pr.ContextDir), ""
	}
	ui.Text(c, T("FOLDER KONTEKS")).Font(monoFont).FontSize(10).TextColor(p.faint)
	ui.Text(c, Tf("Folder catatan, bukan repo kode: berisi AGENTS.md/CLAUDE.md dan %s. Repo diatur lewat dev_dir di %s.", manifestFile, manifestFile)).
		FontSize(11.5).TextColor(p.muted).Wrap()
	in := ui.TextInputBase(c, &a.forms.entityDir).Label(T("Folder konteks project")).Placeholder("~/notes/…").
		Font(monoFont).FontSize(11.5).Height(30).Padding(0, 8).Radius(6).Background(p.base).Border(1, p.line).FillWidth()
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEnter && k.Mods == 0 {
			a.forms.entityDir = k.Text()
			a.setProjectDir(pr.ID, a.forms.entityDir)
			return true
		}
		return false
	})
	ui.Row(c).Gap(4).Children(func() {
		linkButton(c, p, T("Simpan folder"), func() { a.setProjectDir(pr.ID, a.forms.entityDir) })
		if a.browseFolder != nil {
			linkButton(c, p, T("Pilih…"), func() {
				start := expandHome(a.forms.entityDir)
				if start == "" {
					start = defaultDir()
				}
				if dir, ok := a.browseFolder(start); ok {
					a.setProjectDir(pr.ID, dir)
				}
			})
		}
	})
	if a.forms.dirErr != "" {
		ui.Text(c, a.forms.dirErr).FontSize(11.5).TextColor(p.danger).Wrap()
	}
	ui.Divider(c)
	if pr.Archived.IsZero() {
		link(c, p, T("Arsipkan project"), func() {
			q, _ := a.projectByID(pr.ID)
			q.Archived = a.now()
			_ = a.saveProject(q, "project.archived", T("Project diarsipkan · ")+q.Name)
		})
	} else {
		link(c, p, T("Pulihkan project"), func() {
			q, _ := a.projectByID(pr.ID)
			q.Archived = time.Time{}
			_ = a.saveProject(q, "project.restored", T("Project dipulihkan · ")+q.Name)
		})
	}
}

// quickProjects are Quick Launch cards to active projects in scope.
func (a *app) quickProjects() []quickCard {
	var cards []quickCard
	for _, pr := range a.ops.projects {
		if !pr.Archived.IsZero() || !a.projectInScope(pr) {
			continue
		}
		r := route{view: viewProject, id: pr.ID}
		meta := Tf("%d sesi", len(a.projectSessions(pr.ID)))
		for _, i := range a.projectSessions(pr.ID) {
			if a.chats[i].pending != nil {
				meta = T("menunggu izin")
			}
		}
		cards = append(cards, quickCard{key: "p:" + pr.ID, title: pr.Name, sub: a.entityName(pr.Entity), meta: meta,
			ic: icLayers, open: func() { a.navigate(r) }})
	}
	return cards
}
