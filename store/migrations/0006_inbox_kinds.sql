CREATE TABLE inbox_items_next (
  id           TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id),
  kind         TEXT NOT NULL CHECK (kind <> ''),
  subject_kind TEXT NOT NULL,
  subject_id   TEXT NOT NULL,
  session_id   TEXT NOT NULL DEFAULT '',
  title        TEXT NOT NULL,
  body         TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  read_at      INTEGER,
  resolved_at  INTEGER
);

INSERT INTO inbox_items_next (id, workspace_id, kind, subject_kind, subject_id, session_id, title, body, created_at, read_at, resolved_at)
  SELECT id, workspace_id, kind, subject_kind, subject_id, session_id, title, body, created_at, read_at, resolved_at FROM inbox_items;
DROP TABLE inbox_items;
ALTER TABLE inbox_items_next RENAME TO inbox_items;
CREATE INDEX inbox_items_open ON inbox_items(workspace_id, resolved_at, created_at);

CREATE TRIGGER sync_inbox_ins AFTER INSERT ON inbox_items WHEN NOT EXISTS (SELECT 1 FROM sync_applying) AND NEW.kind <> 'approval'
BEGIN INSERT INTO sync_dirty VALUES ('inbox', NEW.id, NEW.created_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_inbox_upd AFTER UPDATE ON inbox_items WHEN NOT EXISTS (SELECT 1 FROM sync_applying) AND NEW.kind <> 'approval'
BEGIN INSERT INTO sync_dirty VALUES ('inbox', NEW.id, max(NEW.created_at, coalesce(NEW.read_at, 0), coalesce(NEW.resolved_at, 0)))
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
