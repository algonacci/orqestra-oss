package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// Records are the rows that follow the account between devices when sync is
// set up (migration 0005): domains, entities, projects, tasks, finished runs,
// events and inbox items that are not approvals. Session context (which
// entities/domains/projects a session works for) is a record too, but the
// app owns it: it lives in the app's memory and is saved with the sessions.
//
// Every record is local-ID independent JSON. A device sends what sync_dirty
// lists and applies what the server sends; the newer version by Updated wins
// on both sides.

// Record is one synced item. Updated is its change time in unix ms.
type Record struct {
	Kind    string          `json:"kind"`
	ID      string          `json:"id"`
	Updated int64           `json:"updated_ms"`
	Deleted bool            `json:"deleted,omitempty"`
	Body    json.RawMessage `json:"body"`
}

// Applied says what ApplyRecords changed, for the app to reload, and which
// local IDs now go by another device's ID (the same domain key or entity
// slug created on two devices).
type Applied struct {
	Kinds map[string]bool
	Remap map[string]string // old local ID -> ID from the server
}

type domainBody struct {
	Key         string `json:"key"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Position    int    `json:"position"`
	Seeded      bool   `json:"seeded"`
	Created     int64  `json:"created_at"`
	Archived    int64  `json:"archived_at,omitempty"`
}

type entityBody struct {
	Name        string   `json:"name"`
	Slug        string   `json:"slug"`
	Description string   `json:"description"`
	ContextDir  string   `json:"context_dir"`
	MainSession string   `json:"main_session"`
	Created     int64    `json:"created_at"`
	Archived    int64    `json:"archived_at,omitempty"`
	Domains     []string `json:"domains"`
}

type projectBody struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	ContextDir  string   `json:"context_dir"`
	MainSession string   `json:"main_session"`
	Created     int64    `json:"created_at"`
	Archived    int64    `json:"archived_at,omitempty"`
	Entity      string   `json:"entity"`
	Domains     []string `json:"domains"` // the first is primary
	Client      string   `json:"client,omitempty"`
}

type runBody struct {
	Session    string  `json:"session"`
	Runtime    string  `json:"runtime"`
	Model      string  `json:"model"`
	Account    string  `json:"account"`
	Status     string  `json:"status"`
	Prompt     string  `json:"prompt"`
	Error      string  `json:"error"`
	Input      int     `json:"input_tokens"`
	Output     int     `json:"output_tokens"`
	CacheRead  int     `json:"cache_read_tokens"`
	CacheWrite int     `json:"cache_write_tokens"`
	CostUSD    float64 `json:"cost_usd"`
	Started    int64   `json:"started_at"`
	Ended      int64   `json:"ended_at,omitempty"`
}

type eventBody struct {
	At          int64  `json:"at"`
	Actor       string `json:"actor,omitempty"`
	Kind        string `json:"kind"`
	SubjectKind string `json:"subject_kind"`
	SubjectID   string `json:"subject_id"`
	EntityID    string `json:"entity_id,omitempty"`
	DomainID    string `json:"domain_id,omitempty"`
	Summary     string `json:"summary"`
	Data        string `json:"data"`
}

type inboxBody struct {
	Kind        string `json:"kind"`
	SubjectKind string `json:"subject_kind"`
	SubjectID   string `json:"subject_id"`
	SessionID   string `json:"session_id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Created     int64  `json:"created_at"`
	Read        int64  `json:"read_at,omitempty"`
	Resolved    int64  `json:"resolved_at,omitempty"`
}

// kindOrder applies parents before what refers to them.
var kindOrder = map[string]int{"domain": 0, "entity": 1, "project": 2, "task": 3, "run": 4, "event": 5, "inbox": 6}

// StoreKinds are the record kinds the store sends and applies.
func StoreKinds() []string {
	return []string{"domain", "entity", "project", "task", "run", "event", "inbox"}
}

func ms0(v sql.NullInt64) int64 {
	if v.Valid {
		return v.Int64
	}
	return 0
}

func nullable(v int64) any {
	if v == 0 {
		return nil
	}
	return v
}

// PendingRecords lists up to limit local changes not sent yet, oldest first.
// A change whose row is gone (or is a run still running) is dropped.
func (s *Store) PendingRecords(limit int) ([]Record, error) {
	rows, err := s.db.Query(`SELECT kind, id, changed_at FROM sync_dirty ORDER BY changed_at, kind, id LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	type key struct {
		kind, id string
		at       int64
	}
	var keys []key
	for rows.Next() {
		var k key
		if err := rows.Scan(&k.kind, &k.id, &k.at); err != nil {
			rows.Close()
			return nil, err
		}
		keys = append(keys, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []Record
	for _, k := range keys {
		body, err := s.recordBody(k.kind, k.id)
		if errors.Is(err, sql.ErrNoRows) {
			if _, err := s.db.Exec(`DELETE FROM sync_dirty WHERE kind = ? AND id = ? AND changed_at = ?`, k.kind, k.id, k.at); err != nil {
				return nil, err
			}
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("%s %s: %w", k.kind, k.id, err)
		}
		out = append(out, Record{Kind: k.kind, ID: k.id, Updated: k.at, Body: body})
	}
	return out, nil
}

func (s *Store) recordBody(kind, id string) (json.RawMessage, error) {
	var v any
	switch kind {
	case "domain":
		var b domainBody
		var archived sql.NullInt64
		err := s.db.QueryRow(`SELECT key, name, description, position, seeded, created_at, archived_at FROM domains WHERE id = ?`, id).
			Scan(&b.Key, &b.Name, &b.Description, &b.Position, &b.Seeded, &b.Created, &archived)
		if err != nil {
			return nil, err
		}
		b.Archived = ms0(archived)
		v = b
	case "entity":
		var b entityBody
		var archived sql.NullInt64
		err := s.db.QueryRow(`SELECT name, slug, description, context_dir, main_session_id, created_at, archived_at FROM entities WHERE id = ?`, id).
			Scan(&b.Name, &b.Slug, &b.Description, &b.ContextDir, &b.MainSession, &b.Created, &archived)
		if err != nil {
			return nil, err
		}
		b.Archived = ms0(archived)
		if b.Domains, err = s.ids(`SELECT domain_id FROM entity_domains WHERE entity_id = ? ORDER BY domain_id`, id); err != nil {
			return nil, err
		}
		v = b
	case "project":
		var b projectBody
		var archived sql.NullInt64
		err := s.db.QueryRow(`SELECT name, description, status, context_dir, main_session_id, created_at, archived_at FROM projects WHERE id = ?`, id).
			Scan(&b.Name, &b.Description, &b.Status, &b.ContextDir, &b.MainSession, &b.Created, &archived)
		if err != nil {
			return nil, err
		}
		b.Archived = ms0(archived)
		_ = s.db.QueryRow(`SELECT entity_id FROM project_entities WHERE project_id = ? AND role = 'primary'`, id).Scan(&b.Entity)
		_ = s.db.QueryRow(`SELECT coalesce(client_id, '') FROM projects WHERE id = ?`, id).Scan(&b.Client)
		if b.Domains, err = s.ids(`SELECT domain_id FROM project_domains WHERE project_id = ? ORDER BY role = 'participant', domain_id`, id); err != nil {
			return nil, err
		}
		v = b
	case "task":
		b, err := s.taskBody(id)
		if err != nil {
			return nil, err
		}
		v = b
	case "run":
		var b runBody
		var ended sql.NullInt64
		err := s.db.QueryRow(`SELECT session_id, runtime, model, account, status, prompt, error, input_tokens, output_tokens,
			cache_read_tokens, cache_write_tokens, cost_usd, started_at, ended_at FROM agent_runs WHERE id = ? AND status <> 'running'`, id).
			Scan(&b.Session, &b.Runtime, &b.Model, &b.Account, &b.Status, &b.Prompt, &b.Error, &b.Input, &b.Output,
				&b.CacheRead, &b.CacheWrite, &b.CostUSD, &b.Started, &ended)
		if err != nil {
			return nil, err
		}
		b.Ended = ms0(ended)
		v = b
	case "event":
		var b eventBody
		err := s.db.QueryRow(`SELECT occurred_at, coalesce(actor_id, json_extract(data_json, '$.actor'), ''), kind, subject_kind, subject_id, coalesce(entity_id, ''),
			coalesce(domain_id, ''), summary, data_json FROM events WHERE id = ?`, id).
			Scan(&b.At, &b.Actor, &b.Kind, &b.SubjectKind, &b.SubjectID, &b.EntityID, &b.DomainID, &b.Summary, &b.Data)
		if err != nil {
			return nil, err
		}
		if b.Actor == s.Owner {
			b.Actor = "owner" // each device has its own owner principal
		}
		v = b
	case "inbox":
		var b inboxBody
		var read, resolved sql.NullInt64
		err := s.db.QueryRow(`SELECT kind, subject_kind, subject_id, session_id, title, body, created_at, read_at, resolved_at
			FROM inbox_items WHERE id = ? AND kind <> 'approval'`, id).
			Scan(&b.Kind, &b.SubjectKind, &b.SubjectID, &b.SessionID, &b.Title, &b.Body, &b.Created, &read, &resolved)
		if err != nil {
			return nil, err
		}
		b.Read, b.Resolved = ms0(read), ms0(resolved)
		v = b
	default:
		return nil, sql.ErrNoRows
	}
	return json.Marshal(v)
}

func (s *Store) ids(q string, arg string) ([]string, error) {
	rows, err := s.db.Query(q, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ClearPending forgets sent changes; one changed again since stays.
func (s *Store) ClearPending(sent []Record) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, r := range sent {
		if _, err := tx.Exec(`DELETE FROM sync_dirty WHERE kind = ? AND id = ? AND changed_at <= ?`, r.Kind, r.ID, r.Updated); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MarkAllPending queues every syncable row, for a device's first sync with
// an account (after it applied what the server already had).
func (s *Store) MarkAllPending() error {
	_, err := s.db.Exec(`
		INSERT INTO sync_dirty SELECT 'domain', id, updated_at FROM domains WHERE workspace_id = ?1 ON CONFLICT DO NOTHING;
		INSERT INTO sync_dirty SELECT 'entity', id, updated_at FROM entities WHERE organization_id = ?2 ON CONFLICT DO NOTHING;
		INSERT INTO sync_dirty SELECT 'project', id, updated_at FROM projects WHERE workspace_id = ?1 ON CONFLICT DO NOTHING;
		INSERT INTO sync_dirty SELECT 'task', id, updated_at FROM tasks WHERE workspace_id = ?1 ON CONFLICT DO NOTHING;
		INSERT INTO sync_dirty SELECT 'run', id, coalesce(ended_at, started_at) FROM agent_runs WHERE workspace_id = ?1 AND status <> 'running' ON CONFLICT DO NOTHING;
		INSERT INTO sync_dirty SELECT 'event', id, occurred_at FROM events WHERE workspace_id = ?1 ON CONFLICT DO NOTHING;
		INSERT INTO sync_dirty SELECT 'inbox', id, max(created_at, coalesce(read_at, 0), coalesce(resolved_at, 0)) FROM inbox_items WHERE workspace_id = ?1 AND kind <> 'approval' ON CONFLICT DO NOTHING;`,
		s.Workspace, s.Org)
	return err
}

// PendingCount is how many local changes wait to be sent.
func (s *Store) PendingCount() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT count(*) FROM sync_dirty`).Scan(&n)
	return n, err
}

// ApplyRecords writes records from the server in one transaction. A record
// older than a local change not sent yet is skipped: the local one is newer
// and will be sent. portable maps a folder from another device onto this one.
func (s *Store) ApplyRecords(recs []Record, portable func(string) string) (Applied, error) {
	out := Applied{Kinds: map[string]bool{}, Remap: map[string]string{}}
	if portable == nil {
		portable = func(d string) string { return d }
	}
	recs = append([]Record(nil), recs...)
	sort.SliceStable(recs, func(i, j int) bool { return kindOrder[recs[i].Kind] < kindOrder[recs[j].Kind] })
	tx, err := s.db.Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`PRAGMA defer_foreign_keys = ON`); err != nil {
		return out, err
	}
	if _, err := tx.Exec(`INSERT INTO sync_applying(one) VALUES (1)`); err != nil {
		return out, err
	}
	a := applier{s: s, tx: tx, portable: portable, out: &out}
	for _, r := range recs {
		if _, ok := kindOrder[r.Kind]; !ok || r.Deleted {
			continue // an unknown kind is a newer build's; nothing is deleted
		}
		var local sql.NullInt64
		if err := tx.QueryRow(`SELECT changed_at FROM sync_dirty WHERE kind = ? AND id = ?`, r.Kind, r.ID).Scan(&local); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return out, err
		}
		if local.Valid && local.Int64 > r.Updated {
			continue
		}
		if err := a.apply(r); err != nil {
			return out, fmt.Errorf("%s %s: %w", r.Kind, r.ID, err)
		}
		if _, err := tx.Exec(`DELETE FROM sync_dirty WHERE kind = ? AND id = ?`, r.Kind, r.ID); err != nil {
			return out, err
		}
		out.Kinds[r.Kind] = true
	}
	if _, err := tx.Exec(`DELETE FROM sync_applying`); err != nil {
		return out, err
	}
	// A merged row's own pending change is gone with its old ID. Rows that
	// refer to it go out again with the server's ID (including ones that
	// just arrived naming the old ID: a device pulls its own records too).
	for old, id := range out.Remap {
		if _, err := tx.Exec(`DELETE FROM sync_dirty WHERE id = ?`, old); err != nil {
			return out, err
		}
		rows, err := tx.Query(`SELECT 'entity', e.id, e.updated_at FROM entities e JOIN entity_domains d ON d.entity_id = e.id WHERE d.domain_id = ?1
			UNION SELECT 'project', p.id, p.updated_at FROM projects p
			WHERE p.id IN (SELECT project_id FROM project_domains WHERE domain_id = ?1 UNION SELECT project_id FROM project_entities WHERE entity_id = ?1)`, id)
		if err != nil {
			return out, err
		}
		var refs []Record
		for rows.Next() {
			var r Record
			if err := rows.Scan(&r.Kind, &r.ID, &r.Updated); err != nil {
				rows.Close()
				return out, err
			}
			refs = append(refs, r)
		}
		rows.Close()
		// The rewritten links are a change of their own: a newer time, or
		// the server would keep its copy with the old ID.
		now := s.ms()
		for _, r := range refs {
			at := max(now, r.Updated+1)
			table := map[string]string{"entity": "entities", "project": "projects"}[r.Kind]
			if _, err := tx.Exec(`UPDATE `+table+` SET updated_at = ? WHERE id = ?`, at, r.ID); err != nil {
				return out, err
			}
			if _, err := tx.Exec(`INSERT INTO sync_dirty VALUES (?, ?, ?) ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at)`, r.Kind, r.ID, at); err != nil {
				return out, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return out, err
	}
	for old, id := range out.Remap {
		if s.remap == nil {
			s.remap = map[string]string{}
		}
		s.remap[old] = id
	}
	return out, nil
}

type applier struct {
	s        *Store
	tx       *sql.Tx
	portable func(string) string
	out      *Applied
}

// id follows merges made in this batch or before.
func (a applier) id(v string) string {
	if n, ok := a.out.Remap[v]; ok {
		return n
	}
	return a.s.Remapped(v)
}

func (a applier) exists(table, id string) (bool, error) {
	var one int
	err := a.tx.QueryRow(`SELECT 1 FROM `+table+` WHERE id = ?`, id).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// remap renames a local row to the server's ID and follows every reference.
// Events keep the old ID: they are append-only.
func (a applier) remap(table, old, id string, refs [][2]string) error {
	if _, err := a.tx.Exec(`UPDATE `+table+` SET id = ? WHERE id = ?`, id, old); err != nil {
		return err
	}
	for _, r := range refs {
		if _, err := a.tx.Exec(`UPDATE OR IGNORE `+r[0]+` SET `+r[1]+` = ? WHERE `+r[1]+` = ?`, id, old); err != nil {
			return err
		}
		if _, err := a.tx.Exec(`DELETE FROM `+r[0]+` WHERE `+r[1]+` = ?`, old); err != nil {
			return err
		}
	}
	a.out.Remap[old] = id
	return nil
}

// Two devices that made the same domain key (or entity slug) under
// different IDs settle on the smaller ID, whichever syncs first: the larger
// one is merged into it on every device, and never the other way round.
// keepLocal is the case where the local ID is the smaller: the server's
// record is ignored, references to its ID (a session link from that device)
// land on the local row, and the local row goes out so other devices merge.
func (a applier) keepLocal(kind, id, theirs string) error {
	a.out.Remap[theirs] = id
	_, err := a.tx.Exec(`INSERT INTO sync_dirty SELECT ?, id, updated_at FROM `+map[string]string{"domain": "domains", "entity": "entities"}[kind]+` WHERE id = ?
		ON CONFLICT(kind, id) DO NOTHING`, kind, id)
	return err
}

var domainRefs = [][2]string{{"entity_domains", "domain_id"}, {"project_domains", "domain_id"}, {"task_domains", "domain_id"}, {"session_domains", "domain_id"}}
var entityRefs = [][2]string{{"entity_domains", "entity_id"}, {"project_entities", "entity_id"}, {"task_entities", "entity_id"},
	{"session_entities", "entity_id"}}

func (a applier) apply(r Record) error {
	tx, s := a.tx, a.s
	switch r.Kind {
	case "domain":
		var b domainBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return err
		}
		have, err := a.exists("domains", r.ID)
		if err != nil {
			return err
		}
		if !have {
			var other string
			if err := tx.QueryRow(`SELECT id FROM domains WHERE workspace_id = ? AND key = ?`, s.Workspace, b.Key).Scan(&other); err == nil {
				if other < r.ID {
					return a.keepLocal("domain", other, r.ID)
				}
				if err := a.remap("domains", other, r.ID, domainRefs); err != nil {
					return err
				}
			}
		}
		var clash int
		if err := tx.QueryRow(`SELECT count(*) FROM domains WHERE workspace_id = ? AND key = ? AND id <> ?`, s.Workspace, b.Key, r.ID).Scan(&clash); err != nil {
			return err
		}
		if clash > 0 {
			b.Key += "_" + strings.SplitN(r.ID, "-", 2)[0]
		}
		_, err = tx.Exec(`INSERT INTO domains(id, workspace_id, key, name, description, position, seeded, created_at, updated_at, archived_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET key = excluded.key, name = excluded.name, description = excluded.description,
				position = excluded.position, seeded = excluded.seeded, updated_at = excluded.updated_at, archived_at = excluded.archived_at`,
			r.ID, s.Workspace, b.Key, b.Name, b.Description, b.Position, b2i(b.Seeded), b.Created, r.Updated, nullable(b.Archived))
		return err
	case "entity":
		var b entityBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return err
		}
		have, err := a.exists("entities", r.ID)
		if err != nil {
			return err
		}
		if !have {
			var other string
			if err := tx.QueryRow(`SELECT id FROM entities WHERE organization_id = ? AND slug = ?`, s.Org, b.Slug).Scan(&other); err == nil {
				if other < r.ID {
					return a.keepLocal("entity", other, r.ID)
				}
				if err := a.remap("entities", other, r.ID, entityRefs); err != nil {
					return err
				}
			}
		}
		slug := b.Slug
		var clash int
		if err := tx.QueryRow(`SELECT count(*) FROM entities WHERE organization_id = ? AND slug = ? AND id <> ?`, s.Org, slug, r.ID).Scan(&clash); err != nil {
			return err
		}
		if clash > 0 {
			slug += "-" + strings.SplitN(r.ID, "-", 2)[0]
		}
		if _, err := tx.Exec(`INSERT INTO entities(id, organization_id, home_workspace_id, name, slug, description, context_dir, main_session_id, created_at, updated_at, archived_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET name = excluded.name, slug = excluded.slug, description = excluded.description,
				context_dir = excluded.context_dir, main_session_id = excluded.main_session_id,
				updated_at = excluded.updated_at, archived_at = excluded.archived_at`,
			r.ID, s.Org, s.Workspace, b.Name, slug, b.Description, a.portable(b.ContextDir), b.MainSession, b.Created, r.Updated, nullable(b.Archived)); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM entity_domains WHERE entity_id = ?`, r.ID); err != nil {
			return err
		}
		for _, d := range b.Domains {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO entity_domains(entity_id, domain_id, created_at) SELECT ?, id, ? FROM domains WHERE id = ?`, r.ID, r.Updated, a.id(d)); err != nil {
				return err
			}
		}
		return nil
	case "project":
		var b projectBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return err
		}
		if b.Status == "" {
			b.Status = "active"
		}
		if _, err := tx.Exec(`INSERT INTO projects(id, workspace_id, name, description, status, context_dir, main_session_id, created_at, updated_at, archived_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET name = excluded.name, description = excluded.description, status = excluded.status,
				context_dir = excluded.context_dir, main_session_id = excluded.main_session_id,
				updated_at = excluded.updated_at, archived_at = excluded.archived_at`,
			r.ID, s.Workspace, b.Name, b.Description, b.Status, a.portable(b.ContextDir), b.MainSession, b.Created, r.Updated, nullable(b.Archived)); err != nil {
			return err
		}
		// Clients do not sync: a client this device does not have is left
		// out rather than refused.
		if _, err := tx.Exec(`UPDATE projects SET client_id = (SELECT id FROM clients WHERE id = ?) WHERE id = ?`, b.Client, r.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM project_entities WHERE project_id = ?`, r.ID); err != nil {
			return err
		}
		if b.Entity != "" {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO project_entities(project_id, entity_id, role) SELECT ?, id, 'primary' FROM entities WHERE id = ?`, r.ID, a.id(b.Entity)); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`DELETE FROM project_domains WHERE project_id = ?`, r.ID); err != nil {
			return err
		}
		primary := true
		for _, d := range b.Domains {
			role := "participant"
			if primary {
				role = "primary"
			}
			res, err := tx.Exec(`INSERT OR IGNORE INTO project_domains(project_id, domain_id, role) SELECT ?, id, ? FROM domains WHERE id = ?`, r.ID, role, a.id(d))
			if err != nil {
				return err
			}
			if n, _ := res.RowsAffected(); n > 0 {
				primary = false
			}
		}
		return nil
	case "task":
		var b taskBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return err
		}
		project := b.Project
		if project != "" {
			project = a.id(project)
		}
		return s.applyTask(tx, r.ID, r.Updated, b, project)
	case "run":
		var b runBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return err
		}
		if b.Status == "running" {
			return nil
		}
		_, err := tx.Exec(`INSERT INTO agent_runs(id, workspace_id, session_id, runtime, model, account, status, prompt, error, input_tokens, output_tokens,
				cache_read_tokens, cache_write_tokens, cost_usd, started_at, ended_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET status = excluded.status, error = excluded.error, input_tokens = excluded.input_tokens,
				output_tokens = excluded.output_tokens, cache_read_tokens = excluded.cache_read_tokens,
				cache_write_tokens = excluded.cache_write_tokens, cost_usd = excluded.cost_usd, ended_at = excluded.ended_at`,
			r.ID, s.Workspace, b.Session, b.Runtime, b.Model, b.Account, b.Status, b.Prompt, b.Error, b.Input, b.Output,
			b.CacheRead, b.CacheWrite, b.CostUSD, b.Started, nullable(b.Ended))
		return err
	case "event":
		var b eventBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return err
		}
		actor := any(nil)
		if b.Actor == "owner" {
			actor = s.Owner
		} else if b.Actor != "" {
			if ok, err := a.exists("principals", b.Actor); err != nil {
				return err
			} else if ok {
				actor = b.Actor
			}
		}
		if b.Data == "" {
			b.Data = "{}"
		}
		_, err := tx.Exec(`INSERT OR IGNORE INTO events(id, workspace_id, occurred_at, actor_id, kind, subject_kind, subject_id, entity_id, domain_id, summary, data_json)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, s.Workspace, b.At, actor, b.Kind, b.SubjectKind, b.SubjectID,
			nullStr(b.EntityID), nullStr(b.DomainID), b.Summary, b.Data)
		return err
	case "inbox":
		var b inboxBody
		if err := json.Unmarshal(r.Body, &b); err != nil {
			return err
		}
		if b.Kind == "approval" {
			return nil
		}
		_, err := tx.Exec(`INSERT INTO inbox_items(id, workspace_id, kind, subject_kind, subject_id, session_id, title, body, created_at, read_at, resolved_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET title = excluded.title, body = excluded.body,
				read_at = coalesce(inbox_items.read_at, excluded.read_at), resolved_at = coalesce(inbox_items.resolved_at, excluded.resolved_at)`,
			r.ID, s.Workspace, b.Kind, b.SubjectKind, b.SubjectID, b.SessionID, b.Title, b.Body, b.Created, nullable(b.Read), nullable(b.Resolved))
		return err
	}
	return nil
}

// Remapped is the ID another device's record gave a local row, or id.
func (s *Store) Remapped(id string) string {
	if v, ok := s.remap[id]; ok {
		return v
	}
	return id
}

// ForgetSyncState drops the pending changes and the records cursor of a
// device that does not sync: without it sync_dirty would only grow. The
// next first sync queues every row again (MarkAllPending).
func (s *Store) ForgetSyncState() error {
	_, err := s.db.Exec(`DELETE FROM sync_dirty; DELETE FROM meta WHERE key IN ('sync.records.rev', 'sync.records.ws')`)
	return err
}
