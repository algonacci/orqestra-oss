package store

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// Session is one agent session row. Doc is the app's own JSON document of
// the session (transcript, draft, permissions); the store copies a few
// fields out of it for queries but never interprets it.
type Session struct {
	ID               string
	LocalID          int
	Runtime          string
	Title, Dir       string
	RuntimeSessionID string
	Model, Account   string
	Status           string
	Running          bool
	Turns            int
	CostUSD          float64
	Updated          time.Time
	Doc              []byte
	Entities         []string
	Domains          []string
	Projects         []string
	Clients          []string
}

type Tombstone struct {
	At     time.Time
	Synced bool
}

// Sessions is the whole set of sessions, in display order (newest first),
// plus which one is selected and which were deleted.
type Sessions struct {
	List       []Session
	Active     int // LocalID of the selected session
	Tombstones map[string]Tombstone
}

func (x Session) fingerprint(pos int) string {
	h := sha256.New()
	h.Write(x.Doc)
	h.Write([]byte{0})
	h.Write([]byte(strings.Join(x.Entities, ",") + "|" + strings.Join(x.Domains, ",") + "|" + strings.Join(x.Projects, ",") + "|" + strings.Join(x.Clients, ",")))
	h.Write([]byte{byte(pos), byte(pos >> 8), byte(x.LocalID), byte(x.LocalID >> 8)})
	return hex.EncodeToString(h.Sum(nil))
}

// LoadSessions reads every session in display order.
func (s *Store) LoadSessions() (Sessions, error) {
	out := Sessions{Tombstones: map[string]Tombstone{}}
	rows, err := s.db.Query(`SELECT id, local_id, position, runtime, title, dir, runtime_session_id, model, account, status, running, turns, cost_usd, updated_at, doc
		FROM agent_sessions WHERE workspace_id = ? ORDER BY position`, s.Workspace)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	idx := map[string]int{}
	var positions []int
	for rows.Next() {
		var x Session
		var pos int
		var updated int64
		var doc string
		if err := rows.Scan(&x.ID, &x.LocalID, &pos, &x.Runtime, &x.Title, &x.Dir, &x.RuntimeSessionID, &x.Model, &x.Account,
			&x.Status, &x.Running, &x.Turns, &x.CostUSD, &updated, &doc); err != nil {
			return out, err
		}
		x.Updated, x.Doc = time.UnixMilli(updated), []byte(doc)
		idx[x.ID] = len(out.List)
		out.List = append(out.List, x)
		positions = append(positions, pos)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	link := func(q string, add func(*Session, string)) error {
		r, err := s.db.Query(q)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var sid, id string
			if err := r.Scan(&sid, &id); err != nil {
				return err
			}
			if i, ok := idx[sid]; ok {
				add(&out.List[i], id)
			}
		}
		return r.Err()
	}
	if err := link(`SELECT session_id, entity_id FROM session_entities ORDER BY entity_id`, func(x *Session, id string) { x.Entities = append(x.Entities, id) }); err != nil {
		return out, err
	}
	if err := link(`SELECT session_id, domain_id FROM session_domains ORDER BY domain_id`, func(x *Session, id string) { x.Domains = append(x.Domains, id) }); err != nil {
		return out, err
	}
	if err := link(`SELECT session_id, project_id FROM session_projects ORDER BY project_id`, func(x *Session, id string) { x.Projects = append(x.Projects, id) }); err != nil {
		return out, err
	}
	if err := link(`SELECT session_id, client_id FROM session_clients ORDER BY client_id`, func(x *Session, id string) { x.Clients = append(x.Clients, id) }); err != nil {
		return out, err
	}
	for i, x := range out.List {
		s.written[x.ID] = x.fingerprint(positions[i])
	}
	t, err := s.db.Query(`SELECT session_id, deleted_at, synced FROM session_tombstones`)
	if err != nil {
		return out, err
	}
	defer t.Close()
	for t.Next() {
		var id string
		var at int64
		var synced bool
		if err := t.Scan(&id, &at, &synced); err != nil {
			return out, err
		}
		out.Tombstones[id] = Tombstone{At: time.UnixMilli(at).UTC(), Synced: synced}
	}
	if v := s.Meta("ui.active_session"); v != "" {
		for _, x := range out.List {
			if x.ID == v {
				out.Active = x.LocalID
			}
		}
	}
	return out, t.Err()
}

// SaveSessions makes the table match snap in one transaction. Sessions whose
// document, links and position did not change since the last save are not
// rewritten: a save during streaming touches one row, not the archive.
func (s *Store) SaveSessions(snap Sessions) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	keep := map[string]bool{}
	written := map[string]string{}
	activeID := ""
	// local_id is unique; clear moved IDs first so a reorder cannot collide.
	for pos, x := range snap.List {
		keep[x.ID] = true
		if x.LocalID == snap.Active {
			activeID = x.ID
		}
		fp := x.fingerprint(pos)
		written[x.ID] = fp
		if s.written[x.ID] == fp {
			continue
		}
		upd := x.Updated.UnixMilli()
		if _, err := tx.Exec(`DELETE FROM agent_sessions WHERE local_id = ? AND id <> ?`, x.LocalID, x.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO agent_sessions(id, workspace_id, local_id, position, runtime, title, dir, runtime_session_id, model, account,
				status, running, turns, cost_usd, created_at, updated_at, doc)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET local_id = excluded.local_id, position = excluded.position, runtime = excluded.runtime,
				title = excluded.title, dir = excluded.dir, runtime_session_id = excluded.runtime_session_id, model = excluded.model,
				account = excluded.account, status = excluded.status, running = excluded.running, turns = excluded.turns,
				cost_usd = excluded.cost_usd, updated_at = excluded.updated_at, doc = excluded.doc`,
			x.ID, s.Workspace, x.LocalID, pos, x.Runtime, x.Title, x.Dir, x.RuntimeSessionID, x.Model, x.Account,
			x.Status, b2i(x.Running), x.Turns, x.CostUSD, upd, upd, string(x.Doc)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM session_entities WHERE session_id = ?`, x.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM session_domains WHERE session_id = ?`, x.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM session_projects WHERE session_id = ?`, x.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM session_clients WHERE session_id = ?`, x.ID); err != nil {
			return err
		}
		for _, cl := range x.Clients {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO session_clients(session_id, client_id) SELECT ?, id FROM clients WHERE id = ?`, x.ID, cl); err != nil {
				return err
			}
		}
		// Links to rows that are not here (yet) are skipped rather than
		// failing the save: another device's entity can arrive after the
		// session, and an ID merged by sync goes by its new name.
		for _, pr := range x.Projects {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO session_projects(session_id, project_id) SELECT ?, id FROM projects WHERE id = ?`, x.ID, s.Remapped(pr)); err != nil {
				return err
			}
		}
		for _, e := range x.Entities {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO session_entities(session_id, entity_id) SELECT ?, id FROM entities WHERE id = ?`, x.ID, s.Remapped(e)); err != nil {
				return err
			}
		}
		for _, d := range x.Domains {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO session_domains(session_id, domain_id) SELECT ?, id FROM domains WHERE id = ?`, x.ID, s.Remapped(d)); err != nil {
				return err
			}
		}
	}
	for id := range s.written {
		if !keep[id] {
			if _, err := tx.Exec(`DELETE FROM agent_sessions WHERE id = ?`, id); err != nil {
				return err
			}
		}
	}
	if _, err := tx.Exec(`DELETE FROM session_tombstones`); err != nil {
		return err
	}
	for id, t := range snap.Tombstones {
		if _, err := tx.Exec(`INSERT INTO session_tombstones(session_id, deleted_at, synced) VALUES (?, ?, ?)`, id, t.At.UnixMilli(), b2i(t.Synced)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO meta(key, value) VALUES ('ui.active_session', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, activeID); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.written = written
	return nil
}
