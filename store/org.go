package store

import (
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
)

type Entity struct {
	ID, Name, Slug, Description string
	HomeWorkspace               string
	Domains                     []string // domain IDs the entity participates in
	// ContextDir is the folder its agent sessions run in (agents load the
	// CLAUDE.md / AGENTS.md there); MainSession is the UID of its main chat.
	ContextDir, MainSession string
	CreatedAt, UpdatedAt    time.Time
	Archived                time.Time
}

type Domain struct {
	ID, Workspace, Key, Name, Description string
	Position                              int
	Seeded                                bool
	Archived                              time.Time
}

var nonSlug = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns a name into a URL/file-safe key.
func Slug(name string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if s == "" {
		s = "x"
	}
	return s
}

var ErrDuplicate = errors.New("name already in use")

// Entities lists entities of the organization, archived ones included, by name.
func (s *Store) Entities() ([]Entity, error) {
	rows, err := s.db.Query(`SELECT id, name, slug, description, home_workspace_id, context_dir, main_session_id, created_at, updated_at, archived_at FROM entities WHERE organization_id = ? ORDER BY name COLLATE NOCASE`, s.Org)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Entity
	for rows.Next() {
		var e Entity
		var created, updated int64
		var archived sql.NullInt64
		if err := rows.Scan(&e.ID, &e.Name, &e.Slug, &e.Description, &e.HomeWorkspace, &e.ContextDir, &e.MainSession, &created, &updated, &archived); err != nil {
			return nil, err
		}
		e.CreatedAt, e.UpdatedAt, e.Archived = time.UnixMilli(created), time.UnixMilli(updated), fromMs(archived)
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	links, err := s.db.Query(`SELECT entity_id, domain_id FROM entity_domains`)
	if err != nil {
		return nil, err
	}
	defer links.Close()
	idx := map[string]int{}
	for i, e := range out {
		idx[e.ID] = i
	}
	for links.Next() {
		var e, d string
		if err := links.Scan(&e, &d); err != nil {
			return nil, err
		}
		if i, ok := idx[e]; ok {
			out[i].Domains = append(out[i].Domains, d)
		}
	}
	return out, links.Err()
}

// SaveEntity inserts or updates e (by ID) in the default workspace and
// replaces its domain participation.
func (s *Store) SaveEntity(e Entity) error {
	if strings.TrimSpace(e.Name) == "" {
		return errors.New("nama entity kosong")
	}
	if e.Slug == "" {
		e.Slug = Slug(e.Name)
	}
	home := e.HomeWorkspace
	if home == "" {
		home = s.Workspace
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.ms()
	_, err = tx.Exec(`INSERT INTO entities(id, organization_id, home_workspace_id, name, slug, description, context_dir, main_session_id, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, slug = excluded.slug, description = excluded.description,
			context_dir = excluded.context_dir, main_session_id = excluded.main_session_id,
			updated_at = excluded.updated_at, archived_at = excluded.archived_at`,
		e.ID, s.Org, home, e.Name, e.Slug, e.Description, e.ContextDir, e.MainSession, now, now, nullMs(e.Archived))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return ErrDuplicate
		}
		return err
	}
	if _, err := tx.Exec(`DELETE FROM entity_domains WHERE entity_id = ?`, e.ID); err != nil {
		return err
	}
	for _, d := range e.Domains {
		if _, err := tx.Exec(`INSERT INTO entity_domains(entity_id, domain_id, created_at) VALUES (?, ?, ?)`, e.ID, d, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Domains lists the default workspace's domains in their order.
func (s *Store) Domains() ([]Domain, error) {
	rows, err := s.db.Query(`SELECT id, workspace_id, key, name, description, position, seeded, archived_at FROM domains WHERE workspace_id = ? ORDER BY position, name`, s.Workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Domain
	for rows.Next() {
		var d Domain
		var archived sql.NullInt64
		if err := rows.Scan(&d.ID, &d.Workspace, &d.Key, &d.Name, &d.Description, &d.Position, &d.Seeded, &archived); err != nil {
			return nil, err
		}
		d.Archived = fromMs(archived)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SaveDomain inserts or updates d (by ID). A new domain's key comes from its
// name; renaming keeps the key so references and seeds stay stable.
func (s *Store) SaveDomain(d Domain) error {
	if strings.TrimSpace(d.Name) == "" {
		return errors.New("nama domain kosong")
	}
	if d.Key == "" {
		d.Key = strings.ReplaceAll(Slug(d.Name), "-", "_")
	}
	now := s.ms()
	_, err := s.db.Exec(`INSERT INTO domains(id, workspace_id, key, name, description, position, seeded, created_at, updated_at, archived_at)
		VALUES (?, ?, ?, ?, ?, ?, 0, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, description = excluded.description,
			position = excluded.position, updated_at = excluded.updated_at, archived_at = excluded.archived_at`,
		d.ID, s.Workspace, d.Key, d.Name, d.Description, d.Position, now, now, nullMs(d.Archived))
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return ErrDuplicate
	}
	return err
}

// Counts are the work-management numbers the Command Center shows.
type Counts struct {
	ActiveProjects, OpenTasks, OverdueTasks int
}

func (s *Store) Counts() (Counts, error) {
	var c Counts
	err := s.db.QueryRow(`SELECT
		(SELECT count(*) FROM projects WHERE workspace_id = ?1 AND archived_at IS NULL AND status IN ('planned','active')),
		(SELECT count(*) FROM tasks WHERE workspace_id = ?1 AND archived_at IS NULL AND status NOT IN ('done','cancelled')),
		(SELECT count(*) FROM tasks WHERE workspace_id = ?1 AND archived_at IS NULL AND status NOT IN ('done','cancelled') AND due_at IS NOT NULL AND due_at < ?2)`,
		s.Workspace, s.ms()).Scan(&c.ActiveProjects, &c.OpenTasks, &c.OverdueTasks)
	return c, err
}
