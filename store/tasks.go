package store

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Task is a piece of work, for a project and/or a client. It starts without
// anyone on it and is tagged once discussed; Assignees are principal IDs:
// the owner, or an agent as "agent:<runtime>" (AgentPrincipal).
type Task struct {
	ID, Title, Description string
	Status                 string // backlog, todo, in_progress, blocked, in_review, done, cancelled
	Priority               int    // 0 none … 4 urgent
	Project, Client        string // "" = none
	Due                    time.Time
	Assignees              []string
	Created, Updated       time.Time
	Completed, Archived    time.Time
}

// TaskStatuses are the board's columns, in order.
var TaskStatuses = []string{"backlog", "todo", "in_progress", "blocked", "in_review", "done", "cancelled"}

func validStatus(s string) bool {
	for _, v := range TaskStatuses {
		if v == s {
			return true
		}
	}
	return false
}

// AgentPrincipal is the principal ID that stands for an agent runtime on a
// task.
func AgentPrincipal(runtime string) string { return "agent:" + runtime }

// Tasks lists the workspace's tasks that are not archived, newest first.
func (s *Store) Tasks() ([]Task, error) {
	rows, err := s.db.Query(`SELECT id, title, description, status, priority, coalesce(project_id, ''), coalesce(client_id, ''),
		due_at, created_at, updated_at, completed_at FROM tasks WHERE workspace_id = ? AND archived_at IS NULL ORDER BY created_at DESC, id`, s.Workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Task
	idx := map[string]int{}
	for rows.Next() {
		var t Task
		var due, completed sql.NullInt64
		var created, updated int64
		if err := rows.Scan(&t.ID, &t.Title, &t.Description, &t.Status, &t.Priority, &t.Project, &t.Client, &due, &created, &updated, &completed); err != nil {
			return nil, err
		}
		t.Due, t.Completed = fromMs(due), fromMs(completed)
		t.Created, t.Updated = time.UnixMilli(created), time.UnixMilli(updated)
		idx[t.ID] = len(out)
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	as, err := s.db.Query(`SELECT task_id, principal_id FROM task_assignees WHERE role = 'assignee' ORDER BY assigned_at, principal_id`)
	if err != nil {
		return nil, err
	}
	defer as.Close()
	for as.Next() {
		var t, p string
		if err := as.Scan(&t, &p); err != nil {
			return nil, err
		}
		if i, ok := idx[t]; ok {
			out[i].Assignees = append(out[i].Assignees, p)
		}
	}
	return out, as.Err()
}

// SaveTask inserts or updates t and replaces its assignees. An agent
// assignee gets its principal row on first use.
func (s *Store) SaveTask(t Task) error {
	if strings.TrimSpace(t.Title) == "" {
		return errors.New("judul task kosong")
	}
	if t.Status == "" {
		t.Status = "todo"
	}
	if !validStatus(t.Status) {
		return errors.New("status task tidak dikenal: " + t.Status)
	}
	t.Priority = min(max(t.Priority, 0), 4)
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := s.ms()
	if err := s.saveTask(tx, t, now, now); err != nil {
		return err
	}
	return tx.Commit()
}

// saveTask writes t in tx; created applies to a new row only.
func (s *Store) saveTask(tx *sql.Tx, t Task, created, updated int64) error {
	completed := nullMs(t.Completed)
	if t.Status == "done" && t.Completed.IsZero() {
		completed = updated
	}
	if t.Status != "done" {
		completed = nil
	}
	if _, err := tx.Exec(`INSERT INTO tasks(id, workspace_id, project_id, client_id, title, description, status, priority, due_at, created_at, updated_at, completed_at, archived_at)
		VALUES (?, ?, (SELECT id FROM projects WHERE id = ?), (SELECT id FROM clients WHERE id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET project_id = excluded.project_id, client_id = excluded.client_id, title = excluded.title,
			description = excluded.description, status = excluded.status, priority = excluded.priority, due_at = excluded.due_at,
			updated_at = excluded.updated_at, completed_at = excluded.completed_at, archived_at = excluded.archived_at`,
		t.ID, s.Workspace, t.Project, t.Client, t.Title, t.Description, t.Status, t.Priority, nullMs(t.Due),
		created, updated, completed, nullMs(t.Archived)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM task_assignees WHERE task_id = ? AND role = 'assignee'`, t.ID); err != nil {
		return err
	}
	for _, p := range t.Assignees {
		if rt, ok := strings.CutPrefix(p, "agent:"); ok {
			if _, err := tx.Exec(`INSERT OR IGNORE INTO principals(id, organization_id, kind, name, created_at, updated_at) VALUES (?, ?, 'agent', ?, ?, ?)`,
				p, s.Org, rt, updated, updated); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT OR IGNORE INTO agents(principal_id, runtime) VALUES (?, ?)`, p, rt); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO task_assignees(task_id, principal_id, role, assigned_at) SELECT ?, id, 'assignee', ? FROM principals WHERE id = ?`,
			t.ID, updated, p); err != nil {
			return err
		}
	}
	return nil
}

// taskBody is a task as a sync record. The owner principal differs per
// device and travels as "owner".
type taskBody struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Priority    int      `json:"priority"`
	Project     string   `json:"project,omitempty"`
	Client      string   `json:"client,omitempty"`
	Due         int64    `json:"due_at,omitempty"`
	Created     int64    `json:"created_at"`
	Completed   int64    `json:"completed_at,omitempty"`
	Archived    int64    `json:"archived_at,omitempty"`
	Assignees   []string `json:"assignees,omitempty"`
}

func (s *Store) taskBody(id string) (taskBody, error) {
	var b taskBody
	var due, completed, archived sql.NullInt64
	err := s.db.QueryRow(`SELECT title, description, status, priority, coalesce(project_id, ''), coalesce(client_id, ''), due_at, created_at, completed_at, archived_at
		FROM tasks WHERE id = ?`, id).Scan(&b.Title, &b.Description, &b.Status, &b.Priority, &b.Project, &b.Client, &due, &b.Created, &completed, &archived)
	if err != nil {
		return b, err
	}
	b.Due, b.Completed, b.Archived = ms0(due), ms0(completed), ms0(archived)
	as, err := s.ids(`SELECT principal_id FROM task_assignees WHERE task_id = ? AND role = 'assignee' ORDER BY assigned_at, principal_id`, id)
	if err != nil {
		return b, err
	}
	for _, p := range as {
		if p == s.Owner {
			p = "owner"
		}
		b.Assignees = append(b.Assignees, p)
	}
	return b, nil
}

// applyTask writes a task record from another device.
func (s *Store) applyTask(tx *sql.Tx, id string, updated int64, b taskBody, project string) error {
	t := Task{ID: id, Title: b.Title, Description: b.Description, Status: b.Status, Priority: b.Priority, Project: project, Client: b.Client,
		Due: fromMs(sql.NullInt64{Int64: b.Due, Valid: b.Due != 0}), Completed: fromMs(sql.NullInt64{Int64: b.Completed, Valid: b.Completed != 0}),
		Archived: fromMs(sql.NullInt64{Int64: b.Archived, Valid: b.Archived != 0})}
	if !validStatus(t.Status) || strings.TrimSpace(t.Title) == "" {
		return nil // a newer build's status, or a broken record: skipped, not fatal
	}
	for _, p := range b.Assignees {
		if p == "owner" {
			p = s.Owner
		}
		t.Assignees = append(t.Assignees, p)
	}
	return s.saveTask(tx, t, b.Created, updated)
}
