package main

import (
	"path/filepath"
	"strings"

	"github.com/algonacci/orqestra-oss/store"
	"github.com/egoist/mygo/ui"
)

// An entity's main chat: one long-running agent session in the entity's
// context folder, linked to the entity. Agents load the folder's CLAUDE.md /
// AGENTS.md, so the chat starts with the entity's context: one
// place to paste client questions into.

// openEntityChat shows the entity's main chat, creating it in the context
// folder the first time (or again if the old one was deleted).
func (a *app) openEntityChat(id string) {
	if a.closed || a.quitting || a.modal() {
		return
	}
	e, i := a.entityByID(id)
	if i < 0 {
		return
	}
	if e.ContextDir == "" {
		a.forms.selEntity = id
		a.navigate(route{view: viewEntities})
		return
	}
	if main := e.MainSession; main != "" {
		a.followDir(&e.MainSession, e.ContextDir)
		if e.MainSession != main {
			_ = a.saveEntity(e, "entity.main_chat", T("Chat utama lama ditinggal di folder sebelumnya · ")+e.Name)
		}
	}
	if ch, idx := a.chatByUID(e.MainSession); ch != nil {
		a.openSession(idx)
		return
	}
	agentIdx := 0
	for j, r := range a.runners {
		if r.ID() == "claude" {
			agentIdx = j
		}
	}
	a.openChat(agentIdx, e.ContextDir)
	ch := a.cur()
	ch.entities = []string{id}
	e.MainSession = ch.uid
	_ = a.saveEntity(e, "entity.main_chat", T("Chat utama dibuat · ")+e.Name)
	a.persist()
	a.navigate(route{view: viewSessions})
	ch.focus = true
}

// setEntityDir sets (or clears) the entity's context folder.
func (a *app) setEntityDir(id, dir string) {
	e, i := a.entityByID(id)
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
	if dir == e.ContextDir {
		return
	}
	e.ContextDir = dir
	a.followDir(&e.MainSession, dir)
	what := T("dihapus")
	if dir != "" {
		what = tildePath(dir)
	}
	_ = a.saveEntity(e, "entity.context_dir", Tf("Folder konteks %s · %s", e.Name, what))
	a.forms.entityDir = tildePath(dir)
}

// entityChats are the entities with a context folder, for Quick Launch and
// the palette.
func (a *app) entityChats() []store.Entity {
	var out []store.Entity
	for _, e := range a.ops.entities {
		if e.Archived.IsZero() && e.ContextDir != "" {
			out = append(out, e)
		}
	}
	return out
}

// workspaceRows is the Inspector block of an entity: its context folder and
// main chat.
func (a *app) workspaceRows(c *ui.Context, p *palette, e store.Entity) {
	if a.forms.dirFor != e.ID {
		a.forms.dirFor, a.forms.entityDir, a.forms.dirErr = e.ID, tildePath(e.ContextDir), ""
	}
	ui.Text(c, T("CHAT UTAMA")).Font(monoFont).FontSize(10).TextColor(p.faint)
	ui.Text(c, T("Satu chat agent untuk entitas ini, berjalan di folder konteks. Agent memuat CLAUDE.md / AGENTS.md di folder itu.")).
		FontSize(11.5).TextColor(p.muted).Wrap()
	in := ui.TextInputBase(c, &a.forms.entityDir).Label(T("Folder konteks")).Placeholder("~/notes/…").
		Font(monoFont).FontSize(11.5).Height(30).Padding(0, 8).Radius(6).Background(p.base).Border(1, p.line).FillWidth()
	in.OnTextKey(func(k ui.TextKey) bool {
		if k.Key == ui.KeyEnter && k.Mods == 0 {
			a.forms.entityDir = k.Text()
			a.setEntityDir(e.ID, a.forms.entityDir)
			return true
		}
		return false
	})
	ui.Row(c).Gap(4).Children(func() {
		linkButton(c, p, T("Simpan folder"), func() { a.setEntityDir(e.ID, a.forms.entityDir) })
		if a.browseFolder != nil {
			linkButton(c, p, T("Pilih…"), func() {
				start := expandHome(a.forms.entityDir)
				if start == "" {
					start = defaultDir()
				}
				if dir, ok := a.browseFolder(start); ok {
					a.setEntityDir(e.ID, dir)
				}
			})
		}
	})
	if a.forms.dirErr != "" {
		ui.Text(c, a.forms.dirErr).FontSize(11.5).TextColor(p.danger).Wrap()
	}
	if e.ContextDir == "" {
		return
	}
	label := T("Buka chat utama")
	if ch, _ := a.chatByUID(e.MainSession); ch == nil {
		label = T("Mulai chat utama")
	}
	primaryButton(c, p, label, func() { a.openEntityChat(e.ID) })
}

// quickChats is the Quick Launch section of entity main chats.
func (a *app) quickChats() []quickCard {
	var cards []quickCard
	for _, e := range a.entityChats() {
		id := e.ID
		meta := T("belum ada chat")
		if ch, _ := a.chatByUID(e.MainSession); ch != nil {
			meta = ago(a.now(), ch.updated)
			if ch.busy {
				meta = T("agent jalan")
			}
			if ch.pending != nil {
				meta = T("menunggu izin")
			}
		}
		cards = append(cards, quickCard{key: "chat:" + id, title: e.Name, sub: folderLabel(e.ContextDir), meta: meta,
			ic: icChat, open: func() { a.openEntityChat(id) }})
	}
	return cards
}

func entityChatLabel(e store.Entity) string {
	return Tf("Chat utama %s", e.Name)
}

// followDir moves a main chat to a new context folder: an untouched one moves
// along, one that already talked stays where its agent session lives and is
// no longer the main chat (the next open starts a new one in dir).
func (a *app) followDir(main *string, dir string) {
	ch, _ := a.chatByUID(*main)
	if ch == nil || filepath.Clean(expandHome(ch.dir)) == dir {
		return
	}
	if dir != "" && ch.empty() && ch.sessionID == "" && !ch.busy {
		ch.dir = dir
		a.persist()
		return
	}
	*main = ""
}
