package main

import (
	"time"

	"github.com/egoist/mygo/ui"
)

// Deleting a chat removes Orqestra's transcript on every synced device. The
// agent's own session on this device (Claude jsonl, opencode database) is
// left alone: it belongs to the agent, which may list it elsewhere.
//
// A deleted chat leaves a tombstone: locally, so a pull that still carries
// an older copy does not bring it back, and on the server, as a tiny chat
// body with "deleted": true and a newer updated_ms, so the other devices
// drop their copies. Last writer wins: a turn run on another device after the
// deletion brings the chat back, which is the safer way to be wrong.

const tombstoneKeep = 90 * 24 * time.Hour

type tombstone struct {
	At     time.Time `json:"at"`
	Synced bool      `json:"synced"` // the server has it; until then every pull retries
}

// askDelete opens the confirmation for one chat. A running chat cannot be
// deleted: its turn would write into a chat that no longer exists.
func (a *app) askDelete(id int) {
	if a.closed || a.quitting || a.modal() {
		return
	}
	for _, ch := range a.chats {
		if ch.id == id && !ch.busy {
			a.deleteID, a.deleting = id, true
		}
	}
}

func (a *app) deleteChat(id int) {
	a.deleting = false
	idx := -1
	for i, ch := range a.chats {
		if ch.id == id {
			idx = i
		}
	}
	if idx < 0 || a.chats[idx].busy || a.quitting {
		return
	}
	ch := a.chats[idx]
	a.chats = append(a.chats[:idx:idx], a.chats[idx+1:]...)
	switch {
	case len(a.chats) == 0:
		a.openChat(ch.agent, ch.dir) // there is always a chat to type into
	case idx < a.active || a.active >= len(a.chats):
		a.active = max(0, a.active-1)
	}
	a.cur().focus = true
	if ch.uid != "" && !ch.empty() {
		if a.deleted == nil {
			a.deleted = map[string]tombstone{}
		}
		a.deleted[ch.uid] = tombstone{At: a.now().UTC()}
	}
	a.logChatEvent(ch, "session.deleted", "session", ch.uid, T("Sesi dihapus · ")+chatTitle(ch), a.ops.owner)
	a.persist()
}

// pruneTombstones forgets deletions after tombstoneKeep.
func (a *app) pruneTombstones() {
	for uid, t := range a.deleted {
		if a.now().Sub(t.At) > tombstoneKeep {
			delete(a.deleted, uid)
		}
	}
}

func (a *app) deleteDialog(c *ui.Context, p *palette) {
	ui.DialogBase(c, &a.deleting, func(backdrop, panel ui.Element) {
		a.dialogPanel(c, backdrop, panel, 440)
		title := T("chat ini")
		for _, ch := range a.chats {
			if ch.id == a.deleteID && ch.title != "" {
				title = "“" + summary(ch.title, 40) + "”"
			}
		}
		ui.Text(c, Tf("Hapus %s?", title)).FontWeight(700).TextColor(p.text).Wrap()
		note := T("Transcript-nya hilang dari Orqestra.")
		ui.Text(c, note+T(" Sesi agent di device ini tidak disentuh.")).FontSize(13).TextColor(p.muted).Wrap()
		ui.Row(c).Gap(8).Justify(ui.End).FillWidth().Children(func() {
			ghostButton(c, p, T("Batal"), func() { a.deleting = false }).AutoFocus()
			primaryButton(c, p, T("Hapus"), func() { a.deleteChat(a.deleteID) })
		})
	})
}
