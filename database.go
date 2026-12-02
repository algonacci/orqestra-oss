package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/algonacci/orqestra-oss/store"
)

// The app's sessions live in SQLite (store package) as savedChat documents,
// the same JSON the sync Worker exchanges. This file converts between the
// app's history snapshot and the store, and imports the old chats.json once.

func databasePath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "orqestra", "orqestra.db")
}

func toStoreSessions(h history) (store.Sessions, error) {
	out := store.Sessions{Active: h.Active, Tombstones: map[string]store.Tombstone{}}
	for uid, t := range h.Deleted {
		out.Tombstones[uid] = store.Tombstone{At: t.At, Synced: t.Synced}
	}
	for _, c := range h.Chats {
		if c.UID == "" {
			c.UID = newUID() // archives from before sync
		}
		doc, err := json.Marshal(c)
		if err != nil {
			return out, err
		}
		l := h.Links[c.UID]
		out.List = append(out.List, store.Session{ID: c.UID, LocalID: c.ID, Runtime: c.Agent, Title: c.Title, Dir: c.Dir,
			RuntimeSessionID: c.SessionID, Model: c.Model, Account: c.Account, Status: c.Status, Running: c.Running,
			Turns: c.Turns, CostUSD: c.CostUSD, Updated: c.Updated, Doc: doc, Entities: l.Entities, Domains: l.Domains, Projects: l.Projects, Clients: l.Clients})
	}
	return out, nil
}

func fromStoreSessions(s store.Sessions) (history, error) {
	h := history{Version: 1, Active: s.Active}
	if len(s.Tombstones) > 0 {
		h.Deleted = map[string]tombstone{}
		for uid, t := range s.Tombstones {
			h.Deleted[uid] = tombstone{At: t.At, Synced: t.Synced}
		}
	}
	for _, x := range s.List {
		var c savedChat
		if err := json.Unmarshal(x.Doc, &c); err != nil {
			return h, fmt.Errorf("session %s: %w", x.ID, err)
		}
		c.ID, c.UID = x.LocalID, x.ID
		h.Chats = append(h.Chats, c)
		if len(x.Entities)+len(x.Domains)+len(x.Projects) > 0 {
			if h.Links == nil {
				h.Links = map[string]sessionLinks{}
			}
			h.Links[x.ID] = sessionLinks{Entities: x.Entities, Domains: x.Domains, Projects: x.Projects, Clients: x.Clients}
		}
	}
	if len(h.Chats) > 0 && h.Active == 0 {
		h.Active = h.Chats[0].ID
	}
	return h, nil
}

// saveSessions is the history writer's save function for st.
func saveSessions(st *store.Store) func(history) error {
	return func(h history) error {
		s, err := toStoreSessions(h)
		if err != nil {
			return err
		}
		return st.SaveSessions(s)
	}
}

const importedChatsKey = "import.chats_json"

// importChatsJSON moves the pre-SQLite archive into st once. The file is
// renamed, never deleted; an unreadable file stays in place, the import is
// retried next launch, and the error is returned for the owner to see.
// Sessions already in the database win over the archive's copy (same UID).
func importChatsJSON(st *store.Store, path string, now time.Time) error {
	if path == "" || st.Meta(importedChatsKey) != "" {
		return nil
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return st.SetMeta(importedChatsKey, "none")
	}
	old, err := loadHistory(path)
	if err != nil {
		return fmt.Errorf(T("chats.json lama tidak bisa diimpor (file dibiarkan di %s): %w"), path, err)
	}
	cur, err := st.LoadSessions()
	if err != nil {
		return err
	}
	have, next := map[string]bool{}, 0
	for _, x := range cur.List {
		have[x.ID] = true
		next = max(next, x.LocalID)
	}
	in, err := toStoreSessions(old)
	if err != nil {
		return err
	}
	ids := map[int]bool{}
	for _, x := range cur.List {
		ids[x.LocalID] = true
	}
	for _, x := range in.List {
		if have[x.ID] {
			continue
		}
		if ids[x.LocalID] {
			next++
			if x.LocalID == in.Active {
				in.Active = next
			}
			x.LocalID = next
			// The document's own ID follows the row; restore reads the row's.
		}
		ids[x.LocalID] = true
		cur.List = append(cur.List, x)
	}
	if cur.Active == 0 {
		cur.Active = in.Active
	}
	for uid, t := range in.Tombstones {
		if _, ok := cur.Tombstones[uid]; !ok {
			cur.Tombstones[uid] = t
		}
	}
	if err := st.SaveSessions(cur); err != nil {
		return err
	}
	if err := os.Rename(path, path+".imported"); err != nil {
		return err
	}
	return st.SetMeta(importedChatsKey, now.UTC().Format(time.RFC3339))
}

// openStore imports the old archive if needed, closes what a previous
// process left open, and restores sessions into a. An import failure is
// shown but does not stop the launch; a load failure does.
func (a *app) openStore(st *store.Store, oldArchive string) error {
	if err := importChatsJSON(st, oldArchive, a.now()); err != nil {
		a.importError = err.Error()
	}
	if _, err := st.Recover(); err != nil {
		return err
	}
	s, err := st.LoadSessions()
	if err != nil {
		return err
	}
	h, err := fromStoreSessions(s)
	if err != nil {
		return err
	}
	if err := a.restore(h); err != nil {
		return err
	}
	if err := a.loadOps(st); err != nil {
		return err
	}
	a.loadLinksState(st)
	return nil
}

// recordDone reports a failed non-snapshot write (from the writer goroutine).
func (a *app) recordDone(err error) {
	if err == nil {
		return
	}
	a.host.Update(func() {
		if !a.closed {
			a.historyError = T("Data belum tersimpan: ") + err.Error()
		}
	})
}
