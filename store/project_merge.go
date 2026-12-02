package store

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"sort"
	"strings"
)

// Duplicate projects: two devices that each made a project of the same name
// before their first records pull end up with two copies once records sync
// spreads them. The copies are merged here into the earliest one, on every
// device the same way, so all devices settle on the same project.

// StableID is a UUID (v5 layout, SHA-1) derived from parts: every device
// computes the same ID for the same parts.
func StableID(parts ...string) string {
	h := sha1.Sum([]byte("orqestra\x00" + strings.Join(parts, "\x00")))
	b := h[:16]
	b[6], b[8] = b[6]&0x0f|0x50, b[8]&0x3f|0x80
	x := hex.EncodeToString(b)
	return x[:8] + "-" + x[8:12] + "-" + x[12:16] + "-" + x[16:20] + "-" + x[20:]
}

// ProjectMerge is one group of same-name projects merged into Canonical.
type ProjectMerge struct {
	Name, Entity, Canonical string
	Duplicates              []string
}

// ProjectMerges says what MergeDuplicateProjects did.
type ProjectMerges struct {
	Merged []ProjectMerge
	// Remap is every merged duplicate (now or earlier, here or on another
	// device) to the project it went into: references that arrive later
	// with the old ID are followed.
	Remap map[string]string
	// Skipped are names whose active copies belong to different entities.
	Skipped []string
	// Changed is true when anything was written.
	Changed bool
}

type mergeRow struct {
	id, name, entity, dir, main string
	created, updated            int64
	archived                    bool
}

// MergeDuplicateProjects merges active projects whose names match
// (ignoring case) and that belong to the same entity: the earliest by
// created_at (then the smallest ID) is kept, the others are archived, never
// deleted, with an event each. Tasks and session links move to the kept
// project. Changes go out through sync_dirty like any other. With nothing
// to merge it writes nothing. summary formats the event's text.
func (s *Store) MergeDuplicateProjects(summary func(name string) string) (ProjectMerges, error) {
	out := ProjectMerges{Remap: map[string]string{}}
	tx, err := s.db.Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT p.id, p.name, coalesce(e.entity_id, ''), p.context_dir, p.main_session_id, p.created_at, p.updated_at, p.archived_at IS NOT NULL
		FROM projects p LEFT JOIN project_entities e ON e.project_id = p.id AND e.role = 'primary' WHERE p.workspace_id = ?`, s.Workspace)
	if err != nil {
		return out, err
	}
	groups := map[string][]*mergeRow{}
	for rows.Next() {
		r := &mergeRow{}
		if err := rows.Scan(&r.id, &r.name, &r.entity, &r.dir, &r.main, &r.created, &r.updated, &r.archived); err != nil {
			rows.Close()
			return out, err
		}
		if !r.archived {
			k := strings.ToLower(strings.TrimSpace(r.name))
			groups[k] = append(groups[k], r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	keys := make([]string, 0, len(groups))
	for k, g := range groups {
		if len(g) > 1 {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	now := s.ms()
	bump := func(updated int64) int64 { return max(now, updated+1) }
	for _, k := range keys {
		g := groups[k]
		sort.Slice(g, func(i, j int) bool {
			if g[i].created != g[j].created {
				return g[i].created < g[j].created
			}
			return g[i].id < g[j].id
		})
		same := true
		for _, r := range g[1:] {
			same = same && r.entity == g[0].entity
		}
		if !same {
			out.Skipped = append(out.Skipped, g[0].name)
			continue
		}
		canon := g[0]
		m := ProjectMerge{Name: canon.name, Entity: canon.entity, Canonical: canon.id}
		dir, main := canon.dir, canon.main
		for _, d := range g[1:] {
			if dir == "" && d.dir != "" {
				dir = d.dir
			}
			if main == "" && d.main != "" {
				main = d.main
			}
			if _, err := tx.Exec(`UPDATE projects SET archived_at = ?, updated_at = ? WHERE id = ?`, now, bump(d.updated), d.id); err != nil {
				return out, err
			}
			data, _ := json.Marshal(map[string]string{"into": canon.id})
			if _, err := tx.Exec(`INSERT OR IGNORE INTO events(id, workspace_id, occurred_at, actor_id, kind, subject_kind, subject_id, entity_id, domain_id, summary, data_json)
				VALUES (?, ?, ?, ?, 'project.merged', 'project', ?, ?, NULL, ?, ?)`,
				StableID("project.merged", d.id), s.Workspace, now, nullStr(s.Owner), d.id, nullStr(canon.entity), summary(canon.name), string(data)); err != nil {
				return out, err
			}
			m.Duplicates = append(m.Duplicates, d.id)
		}
		if dir != canon.dir || main != canon.main {
			if _, err := tx.Exec(`UPDATE projects SET context_dir = ?, main_session_id = ?, updated_at = ? WHERE id = ?`, dir, main, bump(canon.updated), canon.id); err != nil {
				return out, err
			}
		}
		out.Merged = append(out.Merged, m)
		out.Changed = true
	}

	// Every duplicate ever merged, from the events (they sync too).
	rows, err = tx.Query(`SELECT ev.subject_id, json_extract(ev.data_json, '$.into') FROM events ev
		JOIN projects d ON d.id = ev.subject_id AND d.archived_at IS NOT NULL
		JOIN projects c ON c.id = json_extract(ev.data_json, '$.into')
		WHERE ev.kind = 'project.merged' AND ev.workspace_id = ?`, s.Workspace)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var dup, into string
		if err := rows.Scan(&dup, &into); err != nil {
			rows.Close()
			return out, err
		}
		out.Remap[dup] = into
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	for dup, into := range out.Remap {
		// A duplicate merged into another one that was merged later.
		for i := 0; i < 8; i++ {
			next, ok := out.Remap[into]
			if !ok {
				break
			}
			into = next
		}
		out.Remap[dup] = into
	}
	for dup, into := range out.Remap {
		res, err := tx.Exec(`UPDATE tasks SET project_id = ?, updated_at = max(?, updated_at + 1) WHERE project_id = ?`, into, now, dup)
		if err != nil {
			return out, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			out.Changed = true
		}
		if _, err := tx.Exec(`UPDATE OR IGNORE session_projects SET project_id = ? WHERE project_id = ?`, into, dup); err != nil {
			return out, err
		}
		res, err = tx.Exec(`DELETE FROM session_projects WHERE project_id = ?`, dup)
		if err != nil {
			return out, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			out.Changed = true
		}
	}
	if !out.Changed {
		return out, nil
	}
	return out, tx.Commit()
}
