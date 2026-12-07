package main

import (
	"context"
	"encoding/json"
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
		if ch.id == id && !ch.busy && !ch.moving {
			a.deleteID, a.deleting = id, true
		}
	}
}

func (a *app) deleteChat(id int) {
	a.deleting = false
	if a.removeChat(id) {
		a.pushTombstones()
		a.persist()
	}
}

func (a *app) removeChat(id int) bool {
	idx := -1
	for i, ch := range a.chats {
		if ch.id == id {
			idx = i
		}
	}
	if idx < 0 || a.chats[idx].busy || a.chats[idx].moving || a.quitting {
		return false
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
	return true
}

func (a *app) idleSessionIDs() []int {
	var ids []int
	for _, ch := range a.chats {
		if !ch.empty() && !ch.busy && !ch.moving {
			ids = append(ids, ch.id)
		}
	}
	return ids
}

func (a *app) deleteConfirmedChats() {
	removed := false
	for _, id := range a.deleteIDs {
		removed = a.removeChat(id) || removed
	}
	if removed {
		a.pushTombstones()
		a.persist()
	}
}

func (a *app) deleteAllDialog(c *ui.Context) {
	if !a.deletingAll {
		return
	}
	note := T("Transcript-nya hilang dari Orqestra.")
	if a.sync != nil {
		note = T("Transcript-nya hilang dari Orqestra di semua device yang sinkron, begitu juga salinan sesinya di server.")
	}
	note += T(" Sesi yang sedang jalan dilewati.") + T(" Sesi agent di device ini tidak disentuh.")
	if confirmed(c, &a.deletingAll, Tf("Hapus %d sesi?", len(a.deleteIDs)), note, T("Hapus semua")) {
		a.deleteConfirmedChats()
	}
	if !a.deletingAll {
		a.deleteIDs = nil
	}
}

// pushTombstones sends the deletions the server does not have yet.
func (a *app) pushTombstones() {
	if a.sync == nil {
		return
	}
	client := a.sync
	for uid, t := range a.deleted {
		if t.Synced {
			continue
		}
		body, _ := json.Marshal(savedChat{UID: uid, Updated: t.At, Deleted: true})
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			err := client.PutChat(ctx, uid, t.At, body)
			if err == nil {
				err = client.DeleteSessions(ctx, uid)
			}
			a.host.Update(func() {
				if err == nil {
					if cur, ok := a.deleted[uid]; ok && cur.At.Equal(t.At) {
						cur.Synced = true
						a.deleted[uid] = cur
						a.persist()
					}
				}
				a.syncResult(err)
			})
		}()
	}
}

// pruneTombstones forgets deletions after tombstoneKeep. With sync set up,
// only the ones the server has: until then they still have to be sent.
func (a *app) pruneTombstones() {
	for uid, t := range a.deleted {
		if (t.Synced || !a.syncCfg.Enabled()) && a.now().Sub(t.At) > tombstoneKeep {
			delete(a.deleted, uid)
		}
	}
}

func (a *app) deleteDialog(c *ui.Context) {
	title := T("chat ini")
	for _, ch := range a.chats {
		if ch.id == a.deleteID && ch.title != "" {
			title = "“" + summary(ch.title, 40) + "”"
		}
	}
	note := T("Transcript-nya hilang dari Orqestra.")
	if a.sync != nil {
		note = T("Transcript-nya hilang dari Orqestra di semua device yang sinkron, begitu juga salinan sesinya di server.")
	}
	if confirmed(c, &a.deleting, Tf("Hapus %s?", title), note+T(" Sesi agent di device ini tidak disentuh."), T("Hapus")) {
		a.deleteChat(a.deleteID)
	}
}
