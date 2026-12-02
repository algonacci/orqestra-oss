-- Data that follows the account when sync is set up (docs/sync.md):
-- entities, domains, projects, tasks, finished runs, events and inbox items
-- sync between devices as records (the sync server's /v1/records).
-- Triggers note every local change in sync_dirty, so no write path can
-- forget to; the sync loop sends those and deletes them. Changes applied
-- from the server happen while sync_applying has a row, and are not noted
-- (they would echo back). Without sync, sync_dirty only fills up; it is
-- small (one row per changed record) and the first sync sends it.
-- changed_at is the record's own time (updated_at, ended_at, ...): the server
-- keeps the newer of two versions by it.
-- Additive only: two new tables and triggers, no existing row changes.
CREATE TABLE sync_dirty (
  kind       TEXT NOT NULL,
  id         TEXT NOT NULL,
  changed_at INTEGER NOT NULL,
  PRIMARY KEY (kind, id)
);

CREATE TABLE sync_applying (
  one INTEGER PRIMARY KEY CHECK (one = 1)
);

CREATE TRIGGER sync_domains_ins AFTER INSERT ON domains WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('domain', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_domains_upd AFTER UPDATE ON domains WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('domain', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;

CREATE TRIGGER sync_entities_ins AFTER INSERT ON entities WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('entity', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_entities_upd AFTER UPDATE ON entities WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('entity', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
-- SaveEntity rewrites the links in the same transaction as the entity row,
-- whose updated_at is the change time.
CREATE TRIGGER sync_entity_domains_ins AFTER INSERT ON entity_domains WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'entity', id, updated_at FROM entities WHERE id = NEW.entity_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_entity_domains_del AFTER DELETE ON entity_domains WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'entity', id, updated_at FROM entities WHERE id = OLD.entity_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;

CREATE TRIGGER sync_projects_ins AFTER INSERT ON projects WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('project', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_projects_upd AFTER UPDATE ON projects WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('project', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_project_entities_ins AFTER INSERT ON project_entities WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'project', id, updated_at FROM projects WHERE id = NEW.project_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_project_entities_del AFTER DELETE ON project_entities WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'project', id, updated_at FROM projects WHERE id = OLD.project_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_project_domains_ins AFTER INSERT ON project_domains WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'project', id, updated_at FROM projects WHERE id = NEW.project_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_project_domains_del AFTER DELETE ON project_domains WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'project', id, updated_at FROM projects WHERE id = OLD.project_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;

-- A run is sent once it ended (a running one belongs to the device running
-- it; Recover would otherwise mark another device's run interrupted).
CREATE TRIGGER sync_runs_upd AFTER UPDATE ON agent_runs WHEN NOT EXISTS (SELECT 1 FROM sync_applying) AND NEW.status <> 'running'
BEGIN INSERT INTO sync_dirty VALUES ('run', NEW.id, coalesce(NEW.ended_at, NEW.started_at))
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;

CREATE TRIGGER sync_events_ins AFTER INSERT ON events WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('event', NEW.id, NEW.occurred_at)
  ON CONFLICT(kind, id) DO NOTHING; END;

-- Approval items answer a live agent process on one device: they stay there.
CREATE TRIGGER sync_inbox_ins AFTER INSERT ON inbox_items WHEN NOT EXISTS (SELECT 1 FROM sync_applying) AND NEW.kind <> 'approval'
BEGIN INSERT INTO sync_dirty VALUES ('inbox', NEW.id, NEW.created_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_inbox_upd AFTER UPDATE ON inbox_items WHEN NOT EXISTS (SELECT 1 FROM sync_applying) AND NEW.kind <> 'approval'
BEGIN INSERT INTO sync_dirty VALUES ('inbox', NEW.id, max(NEW.created_at, coalesce(NEW.read_at, 0), coalesce(NEW.resolved_at, 0)))
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;

-- Tasks and their assignees sync as records, as projects do.
CREATE TRIGGER sync_tasks_ins AFTER INSERT ON tasks WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('task', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_tasks_upd AFTER UPDATE ON tasks WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty VALUES ('task', NEW.id, NEW.updated_at)
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_task_assignees_ins AFTER INSERT ON task_assignees WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'task', id, updated_at FROM tasks WHERE id = NEW.task_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
CREATE TRIGGER sync_task_assignees_del AFTER DELETE ON task_assignees WHEN NOT EXISTS (SELECT 1 FROM sync_applying)
BEGIN INSERT INTO sync_dirty SELECT 'task', id, updated_at FROM tasks WHERE id = OLD.task_id
  ON CONFLICT(kind, id) DO UPDATE SET changed_at = max(changed_at, excluded.changed_at); END;
