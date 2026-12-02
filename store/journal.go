package store

import (
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// Run is one agent turn.
type Run struct {
	ID, SessionID, Runtime, Model, Account string
	Status                                 string // running, done, error, stopped, interrupted
	Prompt, Error                          string
	Input, Output, CacheRead, CacheWrite   int
	CostUSD                                float64
	Started, Ended                         time.Time
}

func (s *Store) StartRun(r Run) error {
	_, err := s.db.Exec(`INSERT INTO agent_runs(id, workspace_id, session_id, runtime, model, account, status, prompt, started_at)
		VALUES (?, ?, ?, ?, ?, ?, 'running', ?, ?)`, r.ID, s.Workspace, r.SessionID, r.Runtime, r.Model, r.Account, r.Prompt, r.Started.UnixMilli())
	return err
}

// RunTotals sums the tokens and cost of the finished runs of one session,
// for an agent that reports session totals (opencode) rather than a turn's.
func (s *Store) RunTotals(sessionID string) (Run, error) {
	var r Run
	err := s.db.QueryRow(`SELECT coalesce(sum(input_tokens), 0), coalesce(sum(output_tokens), 0), coalesce(sum(cache_read_tokens), 0),
		coalesce(sum(cache_write_tokens), 0), coalesce(sum(cost_usd), 0) FROM agent_runs WHERE session_id = ? AND ended_at IS NOT NULL`, sessionID).
		Scan(&r.Input, &r.Output, &r.CacheRead, &r.CacheWrite, &r.CostUSD)
	return r, err
}

func (s *Store) FinishRun(r Run) error {
	_, err := s.db.Exec(`UPDATE agent_runs SET status = ?, error = ?, input_tokens = ?, output_tokens = ?, cache_read_tokens = ?,
		cache_write_tokens = ?, cost_usd = ?, ended_at = ? WHERE id = ?`,
		r.Status, r.Error, r.Input, r.Output, r.CacheRead, r.CacheWrite, r.CostUSD, r.Ended.UnixMilli(), r.ID)
	return err
}

// RunsSince lists runs started at or after t, newest first.
func (s *Store) RunsSince(t time.Time) ([]Run, error) {
	rows, err := s.db.Query(`SELECT id, session_id, runtime, model, account, status, prompt, error, input_tokens, output_tokens,
		cache_read_tokens, cache_write_tokens, cost_usd, started_at, ended_at FROM agent_runs
		WHERE workspace_id = ? AND started_at >= ? ORDER BY started_at DESC`, s.Workspace, t.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Run
	for rows.Next() {
		var r Run
		var started int64
		var ended sql.NullInt64
		if err := rows.Scan(&r.ID, &r.SessionID, &r.Runtime, &r.Model, &r.Account, &r.Status, &r.Prompt, &r.Error,
			&r.Input, &r.Output, &r.CacheRead, &r.CacheWrite, &r.CostUSD, &started, &ended); err != nil {
			return nil, err
		}
		r.Started, r.Ended = time.UnixMilli(started), fromMs(ended)
		out = append(out, r)
	}
	return out, rows.Err()
}

// Approval is a request for the owner's permission.
type Approval struct {
	ID, SourceKind, SourceID, SessionID, Tool, Summary string
	Status                                             string // pending, approved, approved_always, denied, expired
	Requested, Decided                                 time.Time
}

func (s *Store) RequestApproval(a Approval) error {
	_, err := s.db.Exec(`INSERT INTO approval_requests(id, workspace_id, source_kind, source_id, session_id, tool, summary, status, requested_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'pending', ?)`, a.ID, s.Workspace, a.SourceKind, a.SourceID, a.SessionID, a.Tool, a.Summary, a.Requested.UnixMilli())
	return err
}

// DecideApproval records the answer; by is empty when nobody answered
// (the run ended first).
func (s *Store) DecideApproval(id, status, by string, at time.Time) error {
	var who any
	if by != "" {
		who = by
	}
	_, err := s.db.Exec(`UPDATE approval_requests SET status = ?, decided_at = ?, decided_by = ? WHERE id = ? AND status = 'pending'`,
		status, at.UnixMilli(), who, id)
	return err
}

// InboxItem is something waiting for the owner.
type InboxItem struct {
	ID, Kind, SubjectKind, SubjectID, SessionID, Title, Body string
	Created, Read, Resolved                                  time.Time
}

func (s *Store) AddInbox(i InboxItem) error {
	_, err := s.db.Exec(`INSERT INTO inbox_items(id, workspace_id, kind, subject_kind, subject_id, session_id, title, body, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, i.ID, s.Workspace, i.Kind, i.SubjectKind, i.SubjectID, i.SessionID, i.Title, i.Body, i.Created.UnixMilli())
	return err
}

func (s *Store) ResolveInbox(id string, at time.Time) error {
	_, err := s.db.Exec(`UPDATE inbox_items SET resolved_at = ?, read_at = coalesce(read_at, ?) WHERE id = ? AND resolved_at IS NULL`, at.UnixMilli(), at.UnixMilli(), id)
	return err
}

// OpenInbox lists unresolved items, newest first.
func (s *Store) OpenInbox() ([]InboxItem, error) {
	rows, err := s.db.Query(`SELECT id, kind, subject_kind, subject_id, session_id, title, body, created_at, read_at FROM inbox_items
		WHERE workspace_id = ? AND resolved_at IS NULL ORDER BY created_at DESC LIMIT 500`, s.Workspace)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []InboxItem
	for rows.Next() {
		var i InboxItem
		var created int64
		var read sql.NullInt64
		if err := rows.Scan(&i.ID, &i.Kind, &i.SubjectKind, &i.SubjectID, &i.SessionID, &i.Title, &i.Body, &created, &read); err != nil {
			return nil, err
		}
		i.Created, i.Read = time.UnixMilli(created), fromMs(read)
		out = append(out, i)
	}
	return out, rows.Err()
}

// Event is one entry of the append-only operational journal.
type Event struct {
	ID, Kind, SubjectKind, SubjectID string
	Actor                            string // principal ID, mobile:<device_id> (MobileActor), or empty = the system
	EntityID, DomainID               string
	Summary                          string
	Data                             map[string]any
	At                               time.Time
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// MobileActor is the prefix of an actor that is a phone of the mobile relay
// (actor mobile:<device_id>). A phone is no principal, and actor_id
// references principals, so its actor is kept in data_json.actor instead.
const MobileActor = "mobile:"

func (s *Store) Append(e Event) error {
	actor := nullStr(e.Actor)
	if strings.HasPrefix(e.Actor, MobileActor) {
		actor = nil
		d := map[string]any{"actor": e.Actor}
		for k, v := range e.Data {
			d[k] = v
		}
		e.Data = d
	}
	data := []byte("{}")
	if len(e.Data) > 0 {
		var err error
		if data, err = json.Marshal(e.Data); err != nil {
			return err
		}
	}
	_, err := s.db.Exec(`INSERT INTO events(id, workspace_id, occurred_at, actor_id, kind, subject_kind, subject_id, entity_id, domain_id, summary, data_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, e.ID, s.Workspace, e.At.UnixMilli(), actor, e.Kind, e.SubjectKind, e.SubjectID,
		nullStr(e.EntityID), nullStr(e.DomainID), e.Summary, string(data))
	return err
}

// RecentEvents lists the newest n events, newest first.
func (s *Store) RecentEvents(n int) ([]Event, error) {
	rows, err := s.db.Query(`SELECT id, kind, subject_kind, subject_id, coalesce(actor_id, json_extract(data_json, '$.actor'), ''), coalesce(entity_id, ''), coalesce(domain_id, ''), summary, occurred_at
		FROM events WHERE workspace_id = ? ORDER BY seq DESC LIMIT ?`, s.Workspace, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at int64
		if err := rows.Scan(&e.ID, &e.Kind, &e.SubjectKind, &e.SubjectID, &e.Actor, &e.EntityID, &e.DomainID, &e.Summary, &at); err != nil {
			return nil, err
		}
		e.At = time.UnixMilli(at)
		out = append(out, e)
	}
	return out, rows.Err()
}

// Recover closes what a previous process left open: runs still "running"
// become interrupted, pending approvals expire (their agent process is gone)
// and their inbox items resolve. It returns how many runs were interrupted.
func (s *Store) Recover() (int, error) {
	now := s.ms()
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE agent_runs SET status = 'interrupted', ended_at = ? WHERE status = 'running'`, now)
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	if _, err := tx.Exec(`UPDATE approval_requests SET status = 'expired', decided_at = ? WHERE status = 'pending'`, now); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE inbox_items SET resolved_at = ? WHERE kind = 'approval' AND resolved_at IS NULL`, now); err != nil {
		return 0, err
	}
	return int(n), tx.Commit()
}
