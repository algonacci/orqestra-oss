package store

import (
	"errors"
	"strings"
)

// Client is an outside party work is done for. Clients are added and
// removed in the app (Pekerjaan → Klien).
type Client struct {
	ID, Name, ContextDir string
}

// Clients lists the clients by name.
func (s *Store) Clients() ([]Client, error) {
	rows, err := s.db.Query(`SELECT id, name, context_dir FROM clients WHERE workspace_id = ? ORDER BY name COLLATE NOCASE`, s.Workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Client
	for rows.Next() {
		var c Client
		if err := rows.Scan(&c.ID, &c.Name, &c.ContextDir); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveClient adds c or renames it.
func (s *Store) SaveClient(c Client) error {
	if strings.TrimSpace(c.Name) == "" || c.ID == "" {
		return errors.New("klien tanpa ID atau nama")
	}
	now := s.ms()
	_, err := s.db.Exec(`INSERT INTO clients(id, workspace_id, name, context_dir, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, context_dir = excluded.context_dir, updated_at = excluded.updated_at`,
		c.ID, s.Workspace, c.Name, c.ContextDir, now, now)
	return err
}

// DeleteClient removes a client; its projects, tasks and sessions stay,
// without it.
func (s *Store) DeleteClient(id string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM session_clients WHERE client_id = ?`,
		`UPDATE projects SET client_id = NULL WHERE client_id = ?`,
		`UPDATE tasks SET client_id = NULL WHERE client_id = ?`,
		`DELETE FROM clients WHERE id = ?`,
	} {
		if _, err := tx.Exec(q, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
