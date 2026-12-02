// Package store is Orqestra's local SQLite database: the organization,
// workspaces, entities, domains, work items, agent sessions and the
// operational journal. One process owns the file (the app's single-instance
// lock) and one goroutine writes to it (the app's store writer); reads at
// startup fill the app's in-memory model.
package store

import (
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// migrationSource is swapped in tests to add a pending migration.
var migrationSource fs.FS = migrationFS

type migration struct {
	version int
	name    string
	sql     string
}

func migrations() ([]migration, error) {
	files, err := fs.Glob(migrationSource, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	var out []migration
	for i, f := range files {
		base := filepath.Base(f)
		num, name, ok := strings.Cut(strings.TrimSuffix(base, ".sql"), "_")
		v, err := strconv.Atoi(num)
		if !ok || err != nil || v != i+1 {
			return nil, fmt.Errorf("migration %s: expected version %04d", base, i+1)
		}
		b, err := fs.ReadFile(migrationSource, f)
		if err != nil {
			return nil, err
		}
		out = append(out, migration{v, name, string(b)})
	}
	return out, nil
}

// Store is an open database. Its methods are not safe for concurrent use:
// the app calls them from one writer goroutine (and at startup, before it
// starts).
type Store struct {
	db   *sql.DB
	path string
	now  func() time.Time
	// Org, Workspace and Owner are the seeded defaults every record of this
	// phase belongs to.
	Org, Workspace, Owner string
	written               map[string]string // session id -> fingerprint last written
	remap                 map[string]string // local ID -> ID another device gave it (records.go)
}

// NewID returns a random UUID v4 string; IDs are global so records keep
// their identity across workspaces and devices.
func NewID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	h := hex.EncodeToString(b[:])
	return h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
}

// ErrNewerSchema means the file was migrated by a newer Orqestra.
var ErrNewerSchema = errors.New("the database was created by a newer version of Orqestra")

// Open opens (creating if needed) the database at path, backs it up before
// pending migrations, migrates and seeds it.
func Open(path string) (*Store, error) {
	return open(path, time.Now)
}

func open(path string, now func() time.Time) (*Store, error) {
	if path == "" {
		return nil, errors.New("configuration directory not available")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	_, statErr := os.Stat(path)
	existed := statErr == nil
	// Create the file owner-only before SQLite does: its -wal and -shm files
	// take the database file's mode, and they hold the same transcripts.
	if !existed {
		f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return nil, err
		}
		f.Close()
	}
	// The path is escaped: a raw "#" or "?" ends the file name in a URI
	// (a test dir "x#01" opened a database named "x").
	dsn := "file:" + (&url.URL{Path: path}).EscapedPath() + "?_pragma=foreign_keys(1)&_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one connection: pragmas hold and writes never contend
	s := &Store{db: db, path: path, now: now, written: map[string]string{}}
	if err := s.migrate(existed); err != nil {
		db.Close()
		return nil, err
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		_ = os.Chmod(p, 0o600) // also tightens files made by earlier builds
	}
	if err := s.seed(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) ms() int64 { return s.now().UnixMilli() }

// Version is the applied schema version.
func (s *Store) Version() (int, error) {
	var v int
	err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v)
	return v, err
}

func (s *Store) migrate(existed bool) error {
	all, err := migrations()
	if err != nil {
		return err
	}
	cur, err := s.Version()
	if err != nil {
		return err
	}
	if cur > len(all) {
		return fmt.Errorf("%w (skema v%d, app v%d)", ErrNewerSchema, cur, len(all))
	}
	if cur == len(all) {
		return nil
	}
	if existed && cur > 0 {
		backup := fmt.Sprintf("%s.bak-v%d", s.path, cur)
		_ = os.Remove(backup)
		if _, err := s.db.Exec(`VACUUM INTO ?`, backup); err != nil {
			return fmt.Errorf("backup sebelum migrasi: %w", err)
		}
		_ = os.Chmod(backup, 0o600) // a full copy of the data: owner-only like the database
	}
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	for _, m := range all[cur:] {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(m.sql); err != nil {
			tx.Rollback()
			return fmt.Errorf("migrasi %04d_%s: %w", m.version, m.name, err)
		}
		if _, err := tx.Exec(`INSERT INTO schema_migrations(version, name, applied_at) VALUES (?, ?, ?)`, m.version, m.name, s.ms()); err != nil {
			tx.Rollback()
			return err
		}
		if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, m.version)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

// SeedDomains are the eight operational domains a new workspace starts with.
// They are data: the owner renames, reorders, archives or adds to them.
var SeedDomains = []struct{ Key, Name, Description string }{
	{"sales", "Sales", "Pipeline, deals and new customers"},
	{"marketing", "Marketing", "Campaigns, content and brand"},
	{"development", "Development", "Product and software engineering"},
	{"rnd", "Research & Development", "Research, experiments and prototypes"},
	{"finance", "Finance & Accounting", "Finance, accounting and budgets"},
	{"hr", "Human Resources", "People, hiring and culture"},
	{"business_ops", "Business Operations", "Day-to-day operations, infrastructure and processes"},
	{"customer_success", "Customer Success", "Support and customer success"},
}

// seed creates the defaults once. Flags in meta remember it was done, so
// what the owner deletes or renames is never put back.
func (s *Store) seed() error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	get := func(key string) string {
		var v string
		_ = tx.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
		return v
	}
	set := func(key, v string) error {
		_, err := tx.Exec(`INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, v)
		return err
	}
	now := s.ms()
	s.Org, s.Workspace, s.Owner = get("seed.organization"), get("seed.workspace"), get("seed.owner")
	if s.Org == "" {
		s.Org = NewID()
		if _, err := tx.Exec(`INSERT INTO organizations(id, name, created_at, updated_at) VALUES (?, ?, ?, ?)`, s.Org, "Organization", now, now); err != nil {
			return err
		}
		if err := set("seed.organization", s.Org); err != nil {
			return err
		}
	}
	if s.Workspace == "" {
		s.Workspace = NewID()
		if _, err := tx.Exec(`INSERT INTO workspaces(id, organization_id, name, slug, kind, created_at, updated_at) VALUES (?, ?, 'Operations', 'operations', 'shared', ?, ?)`, s.Workspace, s.Org, now, now); err != nil {
			return err
		}
		if err := set("seed.workspace", s.Workspace); err != nil {
			return err
		}
	}
	if s.Owner == "" {
		s.Owner = NewID()
		if _, err := tx.Exec(`INSERT INTO principals(id, organization_id, kind, name, created_at, updated_at) VALUES (?, ?, 'human', 'Owner', ?, ?)`, s.Owner, s.Org, now, now); err != nil {
			return err
		}
		if err := set("seed.owner", s.Owner); err != nil {
			return err
		}
	}
	if get("seed.domains") == "" {
		for i, d := range SeedDomains {
			if _, err := tx.Exec(`INSERT INTO domains(id, workspace_id, key, name, description, position, seeded, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 1, ?, ?)`,
				NewID(), s.Workspace, d.Key, d.Name, d.Description, i, now, now); err != nil {
				return err
			}
		}
		if err := set("seed.domains", "1"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Meta reads one key ("" when missing).
func (s *Store) Meta(key string) string {
	var v string
	_ = s.db.QueryRow(`SELECT value FROM meta WHERE key = ?`, key).Scan(&v)
	return v
}

func (s *Store) SetMeta(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO meta(key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func nullMs(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.UnixMilli()
}

func fromMs(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.UnixMilli(v.Int64)
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}
