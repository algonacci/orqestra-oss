package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

// Boards are a project's own dashboards. The project's orqestra.json lists them; each
// names a command that prints a panel document (panel.go) on stdout. The
// numbers come from that command, typically a read-only query, never from
// an agent's reply: an agent writes and changes the command, Orqestra runs
// it. Since the manifest lives in git with the project's context, a board
// follows to every device that has the folder and the command's access.
//
//	"boards": [{"id": "bisnis", "title": "Analitik bisnis",
//	  "command": "sh ~/…/boards/ai-plan.sh", "refresh_minutes": 60}]
//
// The last good result is kept in the data folder (0600), so a board shows
// at once and refreshes in the background when it is older than its
// refresh interval.

type boardDef struct {
	ID             string `json:"id"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	Command        string `json:"command"`
	RefreshMinutes int    `json:"refresh_minutes"`
}

type boardState struct {
	doc       *panelDoc
	at        time.Time // when doc was made
	err       string
	running   bool
	cacheRead bool
}

const (
	boardTimeout        = 2 * time.Minute
	boardDefaultRefresh = 60 * time.Minute
	boardOutputLimit    = 4 << 20
)

// boardRoute is the route of a project's board.
func boardRoute(projectID, boardID string) route {
	return route{view: viewBoard, id: projectID + "/" + boardID}
}

func splitBoardID(id string) (project, board string) {
	project, board, _ = strings.Cut(id, "/")
	return project, board
}

func (r *projectRT) board(id string) *boardState {
	if r.boards == nil {
		r.boards = map[string]*boardState{}
	}
	b := r.boards[id]
	if b == nil {
		b = &boardState{}
		r.boards[id] = b
	}
	return b
}

func (a *app) boardDef(route string) (projectIdx int, def boardDef, ok bool) {
	pid, bid := splitBoardID(route)
	_, i := a.projectByID(pid)
	if i < 0 {
		return -1, boardDef{}, false
	}
	r := a.rt(pid)
	if r.m == nil {
		return i, boardDef{}, false
	}
	for _, d := range r.m.Boards {
		if d.ID == bid {
			return i, d, true
		}
	}
	return i, boardDef{}, false
}

// loadManifests reads the manifest of every project with a context folder,
// for the boards in the sidebar.
func (a *app) loadManifests() {
	for _, p := range a.ops.projects {
		if p.ContextDir != "" && p.Archived.IsZero() && a.rt(p.ID).m == nil {
			a.loadManifest(p.ID)
		}
	}
}

// boardNav lists the boards of the projects in scope.
func (a *app) boardNav() []navItem {
	var out []navItem
	for _, p := range a.ops.projects {
		if !p.Archived.IsZero() || !a.projectInScope(p) {
			continue
		}
		r := a.projectRTs[p.ID]
		if r == nil || r.m == nil {
			continue
		}
		for _, d := range r.m.Boards {
			label := d.Title
			if label == "" {
				label = d.ID
			}
			out = append(out, navItem{r: boardRoute(p.ID, d.ID), label: p.Name + " · " + label, ic: icChart})
		}
	}
	return out
}

func boardCachePath(dbPath, projectID, boardID string) string {
	if dbPath == "" {
		return ""
	}
	safe := func(s string) string {
		return strings.Map(func(r rune) rune {
			if r == '/' || r == '\\' || r == '.' || r == os.PathSeparator {
				return '_'
			}
			return r
		}, s)
	}
	return filepath.Join(filepath.Dir(dbPath), "boards", safe(projectID)+"-"+safe(boardID)+".json")
}

type boardCache struct {
	At  int64           `json:"at_ms"`
	Doc json.RawMessage `json:"doc"`
}

// openBoard shows the cached result, then refreshes when it is stale.
func (a *app) openBoard(route string) {
	pid, bid := splitBoardID(route)
	_, def, ok := a.boardDef(route)
	if !ok {
		a.loadManifest(pid)
		return
	}
	b := a.rt(pid).board(bid)
	if b.cacheRead || b.running {
		a.refreshIfStale(pid, def, b)
		return
	}
	b.cacheRead = true
	path := boardCachePath(a.dbPath, pid, bid)
	read := a.readFile
	go func() {
		var doc *panelDoc
		var at time.Time
		if path != "" {
			if raw, err := read(path); err == nil {
				var c boardCache
				if json.Unmarshal(raw, &c) == nil {
					if d, err := parsePanels(string(c.Doc)); err == nil {
						doc, at = &d, time.UnixMilli(c.At)
					}
				}
			}
		}
		a.host.Update(func() {
			if doc != nil && b.doc == nil {
				b.doc, b.at = doc, at
			}
			a.refreshIfStale(pid, def, b)
		})
	}()
}

func (a *app) refreshIfStale(pid string, def boardDef, b *boardState) {
	every := boardDefaultRefresh
	if def.RefreshMinutes > 0 {
		every = time.Duration(def.RefreshMinutes) * time.Minute
	}
	if !b.running && b.err == "" && (b.doc == nil || a.now().Sub(b.at) > every) {
		a.refreshBoard(pid, def)
	}
}

// refreshBoard runs the board's command off the UI thread, in the project's
// context folder, and keeps the result when it is a valid panel document.
func (a *app) refreshBoard(pid string, def boardDef) {
	pr, i := a.projectByID(pid)
	if i < 0 || def.Command == "" {
		return
	}
	b := a.rt(pid).board(def.ID)
	if b.running {
		return
	}
	b.running, b.err = true, ""
	run := a.runBoard
	dir := expandHome(pr.ContextDir)
	path := boardCachePath(a.dbPath, pid, def.ID)
	command := def.Command
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), boardTimeout)
		out, errOut, err := run(ctx, command, dir)
		timedOut := errors.Is(ctx.Err(), context.DeadlineExceeded)
		cancel()
		var doc *panelDoc
		var msg string
		switch {
		case timedOut:
			msg = T("timeout setelah ") + boardTimeout.String()
		case err != nil:
			msg = strings.TrimSpace(summary(strings.TrimSpace(errOut+"\n"+err.Error()), 600))
		default:
			d, perr := parsePanels(out)
			if perr != nil {
				msg = T("keluaran bukan panel orq-panel: ") + perr.Error()
				if t := strings.TrimSpace(errOut); t != "" {
					msg += " · stderr: " + summary(t, 300)
				}
			} else {
				doc = &d
				if path != "" {
					if b, err := json.Marshal(boardCache{At: time.Now().UnixMilli(), Doc: json.RawMessage(strings.TrimSpace(out))}); err == nil {
						if err := os.MkdirAll(filepath.Dir(path), 0o700); err == nil {
							_ = os.WriteFile(path, b, 0o600)
						}
					}
				}
			}
		}
		a.host.Update(func() {
			b.running = false
			if doc != nil {
				b.doc, b.at, b.err = doc, a.now(), ""
			} else {
				b.err = msg
			}
		})
	}()
}

// runBoardCommand runs command with sh in dir and returns stdout and
// stderr apart: a board's JSON is on stdout, an ssh warning on stderr must
// not break it.
func runBoardCommand(ctx context.Context, command, dir string) (string, string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	if dir != "" {
		cmd.Dir = dir
	}
	var out, errOut bytes.Buffer
	cmd.Stdout = &limitWriter{w: &out, n: boardOutputLimit}
	cmd.Stderr = &limitWriter{w: &errOut, n: 64 << 10}
	err := cmd.Run()
	return out.String(), errOut.String(), err
}

type limitWriter struct {
	w *bytes.Buffer
	n int
}

func (l *limitWriter) Write(p []byte) (int, error) {
	if room := l.n - l.w.Len(); room > 0 {
		if len(p) > room {
			l.w.Write(p[:room])
		} else {
			l.w.Write(p)
		}
	}
	return len(p), nil
}

// editBoardWithAgent opens a Claude session in the project's context folder,
// linked to the project, with a draft that tells the agent what the board
// is made of. The owner finishes the sentence.
func (a *app) editBoardWithAgent(pid string, def boardDef) {
	pr, i := a.projectByID(pid)
	if i < 0 || pr.ContextDir == "" || a.modal() {
		return
	}
	agentIdx := 0
	for j, r := range a.runners {
		if r.ID() == "claude" {
			agentIdx = j
		}
	}
	a.openChat(agentIdx, pr.ContextDir)
	ch := a.cur()
	ch.projects = []string{pid}
	if pr.Entity != "" {
		ch.entities = []string{pr.Entity}
	}
	ch.domains = append([]string(nil), pr.Domains...)
	ch.input = Tf("Papan %q di project %s dibuat oleh perintah di %s (boards, id %q):\n\n    %s\n\n"+
		"Perintah itu mencetak satu dokumen orq-panel JSON ke stdout; Orqestra menjalankannya dan menggambar hasilnya. "+
		"Angka harus dari query baca-saja, bukan karangan. Setelah mengubah, jalankan perintahnya dan cek JSON-nya valid.\n\nYang ingin saya ubah: ",
		def.Title, pr.Name, manifestFile, def.ID, def.Command)
	a.persist()
	a.navigate(route{view: viewSessions})
	ch.focus = true
}

func (a *app) boardView(c *ui.Context, p *palette) {
	pid, bid := splitBoardID(a.route.id)
	pi, def, ok := a.boardDef(a.route.id)
	if !ok {
		sub := Tf("Papan ini tidak ada di %s project-nya.", manifestFile)
		if pi >= 0 && a.rt(pid).loading {
			sub = Tf("Memuat %s…", manifestFile)
		}
		page(c, p, T("Papan tidak ditemukan"), sub, nil, func() {})
		return
	}
	pr := a.ops.projects[pi]
	b := a.rt(pid).board(bid)
	title := def.Title
	if b.doc != nil && b.doc.Title != "" {
		title = b.doc.Title
	}
	var sub []string
	if b.doc != nil && b.doc.Subtitle != "" {
		sub = append(sub, b.doc.Subtitle)
	} else if def.Description != "" {
		sub = append(sub, def.Description)
	}
	switch {
	case b.running:
		sub = append(sub, T("memperbarui…"))
	case !b.at.IsZero():
		sub = append(sub, T("diperbarui ")+b.at.Format("2 Jan 15:04")+" ("+ago(a.now(), b.at)+")")
	}
	w, _ := c.Size()
	page(c, p, title, strings.Join(sub, " · "), func() {
		ghostButton(c, p, T("Ubah dengan agent"), func() { a.editBoardWithAgent(pid, def) })
		label := T("Perbarui")
		if b.running {
			label = T("Memperbarui…")
		}
		primaryButton(c, p, label, func() { a.refreshBoard(pid, def) })
	}, func() {
		if b.err != "" {
			card(c, p, T("GAGAL MEMPERBARUI"), func() {
				ui.Text(c, b.err).Font(monoFont).FontSize(11.5).TextColor(p.danger).Wrap().Selectable()
				msg := Tf("Perintah: %s · dijalankan dari %s di device ini.", def.Command, tildePath(expandHome(pr.ContextDir)))
				if b.doc != nil {
					msg += T(" Di bawah ini hasil terakhir yang berhasil.")
				}
				ui.Text(c, msg).FontSize(11.5).TextColor(p.muted).Wrap().Selectable()
			}).FillWidth()
		}
		if b.doc == nil {
			if b.err == "" {
				empty(c, p, T("Menjalankan perintah papan…"), def.Command)
			}
			return
		}
		a.panels(c, p, b.doc.Panels, a.mainWidth(w)-56)
		ui.Text(c, T("Sumber: ")+def.Command).Font(monoFont).FontSize(10.5).TextColor(p.faint).Wrap().Selectable()
	})
}
