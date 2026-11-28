package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Project is a piece of work with one primary entity and any number of
// domains (the first is primary). Projects are the start of phase 2B: only
// what a project workspace needs today is stored.
type Project struct {
	ID, Name, Description string
	Status                string // planned, active, paused, done, cancelled
	Entity                string // primary entity ID ("" = none): the business doing it
	Client                string // client ID ("" = none): who it is done for
	Domains               []string
	ContextDir            string
	MainSession           string
	Archived              time.Time
}

// Projects lists the default workspace's projects by name.
func (s *Store) Projects() ([]Project, error) {
	rows, err := s.db.Query(`SELECT id, name, description, status, context_dir, main_session_id, coalesce(client_id, ''), archived_at FROM projects
		WHERE workspace_id = ? ORDER BY name COLLATE NOCASE`, s.Workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	idx := map[string]int{}
	for rows.Next() {
		var p Project
		var archived sql.NullInt64
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.Status, &p.ContextDir, &p.MainSession, &p.Client, &archived); err != nil {
			return nil, err
		}
		p.Archived = fromMs(archived)
		idx[p.ID] = len(out)
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ents, err := s.db.Query(`SELECT project_id, entity_id FROM project_entities WHERE role = 'primary'`)
	if err != nil {
		return nil, err
	}
	defer ents.Close()
	for ents.Next() {
		var p, e string
		if err := ents.Scan(&p, &e); err != nil {
			return nil, err
		}
		if i, ok := idx[p]; ok {
			out[i].Entity = e
		}
	}
	doms, err := s.db.Query(`SELECT project_id, domain_id FROM project_domains ORDER BY project_id, role = 'participant', domain_id`)
	if err != nil {
		return nil, err
	}
	defer doms.Close()
	for doms.Next() {
		var p, d string
		if err := doms.Scan(&p, &d); err != nil {
			return nil, err
		}
		if i, ok := idx[p]; ok {
			out[i].Domains = append(out[i].Domains, d)
		}
	}
	return out, doms.Err()
}

// SaveProject inserts or updates p and replaces its entity/domain links.
func (s *Store) SaveProject(p Project) error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("nama project kosong")
	}
	if p.Status == "" {
		p.Status = "active"
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.ms()
	if _, err := tx.Exec(`INSERT INTO projects(id, workspace_id, name, description, status, context_dir, main_session_id, client_id, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, description = excluded.description, status = excluded.status,
			context_dir = excluded.context_dir, main_session_id = excluded.main_session_id, client_id = excluded.client_id,
			updated_at = excluded.updated_at, archived_at = excluded.archived_at`,
		p.ID, s.Workspace, p.Name, p.Description, p.Status, p.ContextDir, p.MainSession, nullStr(p.Client), now, now, nullMs(p.Archived)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM project_entities WHERE project_id = ?`, p.ID); err != nil {
		return err
	}
	if p.Entity != "" {
		if _, err := tx.Exec(`INSERT INTO project_entities(project_id, entity_id, role) VALUES (?, ?, 'primary')`, p.ID, p.Entity); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM project_domains WHERE project_id = ?`, p.ID); err != nil {
		return err
	}
	for i, d := range p.Domains {
		role := "participant"
		if i == 0 {
			role = "primary"
		}
		if _, err := tx.Exec(`INSERT INTO project_domains(project_id, domain_id, role) VALUES (?, ?, ?)`, p.ID, d, role); err != nil {
			return err
		}
	}
	return tx.Commit()
}
