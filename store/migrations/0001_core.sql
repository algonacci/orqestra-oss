-- Orqestra core schema v1. Forward-only: never edit after release; add a new file.
-- Times are unix milliseconds UTC. IDs are global text UUIDs so records keep
-- their identity when they move between workspaces (entity promotion).

CREATE TABLE meta (
  key   TEXT PRIMARY KEY,
  value TEXT NOT NULL
);

-- Organization: the owner identity. Entities belong here, not to a workspace.
CREATE TABLE organizations (
  id         TEXT PRIMARY KEY,
  name       TEXT NOT NULL CHECK (name <> ''),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

-- Workspace: an operational boundary. "shared" is where entities start;
-- "entity" is one created by promoting an entity.
CREATE TABLE workspaces (
  id                      TEXT PRIMARY KEY,
  organization_id         TEXT NOT NULL REFERENCES organizations(id),
  name                    TEXT NOT NULL CHECK (name <> ''),
  slug                    TEXT NOT NULL CHECK (slug <> ''),
  kind                    TEXT NOT NULL CHECK (kind IN ('shared', 'entity')),
  promoted_from_entity_id TEXT REFERENCES entities(id),
  created_at              INTEGER NOT NULL,
  updated_at              INTEGER NOT NULL,
  archived_at             INTEGER,
  UNIQUE (organization_id, slug)
);

-- Entity: a business identity (a company, venture, product line). It is
-- neither a workspace nor a department; home_workspace_id is where it
-- operates today and changes on promotion.
CREATE TABLE entities (
  id                TEXT PRIMARY KEY,
  organization_id   TEXT NOT NULL REFERENCES organizations(id),
  home_workspace_id TEXT NOT NULL REFERENCES workspaces(id),
  name              TEXT NOT NULL CHECK (name <> ''),
  slug              TEXT NOT NULL CHECK (slug <> ''),
  description       TEXT NOT NULL DEFAULT '',
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL,
  archived_at       INTEGER,
  UNIQUE (organization_id, slug)
);

-- Operational domain: a function of the business (Sales, Finance, ...),
-- configured per workspace. Seeded once, then fully owner-editable.
CREATE TABLE domains (
  id           TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id),
  key          TEXT NOT NULL CHECK (key <> ''),
  name         TEXT NOT NULL CHECK (name <> ''),
  description  TEXT NOT NULL DEFAULT '',
  position     INTEGER NOT NULL,
  seeded       INTEGER NOT NULL DEFAULT 0,
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL,
  archived_at  INTEGER,
  UNIQUE (workspace_id, key)
);

CREATE TABLE entity_domains (
  entity_id  TEXT NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
  domain_id  TEXT NOT NULL REFERENCES domains(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  PRIMARY KEY (entity_id, domain_id)
);

-- Principal: anything work can be assigned to, human or AI agent.
CREATE TABLE principals (
  id              TEXT PRIMARY KEY,
  organization_id TEXT NOT NULL REFERENCES organizations(id),
  kind            TEXT NOT NULL CHECK (kind IN ('human', 'agent')),
  name            TEXT NOT NULL CHECK (name <> ''),
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL,
  archived_at     INTEGER
);

-- Agent profile. Not owned by a domain or entity: what it may touch is
-- decided by the execution context and its permission policy (phase 3).
CREATE TABLE agents (
  principal_id     TEXT PRIMARY KEY REFERENCES principals(id) ON DELETE CASCADE,
  runtime          TEXT NOT NULL CHECK (runtime <> ''),
  model            TEXT NOT NULL DEFAULT '',
  account          TEXT NOT NULL DEFAULT '',
  permissions_json TEXT NOT NULL DEFAULT '{}',
  instructions     TEXT NOT NULL DEFAULT ''
);

CREATE TABLE projects (
  id                 TEXT PRIMARY KEY,
  workspace_id       TEXT NOT NULL REFERENCES workspaces(id),
  name               TEXT NOT NULL CHECK (name <> ''),
  description        TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT 'planned'
                     CHECK (status IN ('planned', 'active', 'paused', 'done', 'cancelled')),
  owner_principal_id TEXT REFERENCES principals(id),
  start_on           TEXT,
  due_on             TEXT,
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL,
  archived_at        INTEGER
);

-- A project has one primary entity/domain and any number of participants.
CREATE TABLE project_entities (
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  entity_id  TEXT NOT NULL REFERENCES entities(id),
  role       TEXT NOT NULL CHECK (role IN ('primary', 'participant')),
  PRIMARY KEY (project_id, entity_id)
);
CREATE UNIQUE INDEX project_entities_one_primary ON project_entities(project_id) WHERE role = 'primary';
CREATE INDEX project_entities_entity ON project_entities(entity_id);

CREATE TABLE project_domains (
  project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  domain_id  TEXT NOT NULL REFERENCES domains(id),
  role       TEXT NOT NULL CHECK (role IN ('primary', 'participant')),
  PRIMARY KEY (project_id, domain_id)
);
CREATE UNIQUE INDEX project_domains_one_primary ON project_domains(project_id) WHERE role = 'primary';
CREATE INDEX project_domains_domain ON project_domains(domain_id);

CREATE TABLE tasks (
  id             TEXT PRIMARY KEY,
  workspace_id   TEXT NOT NULL REFERENCES workspaces(id),
  project_id     TEXT REFERENCES projects(id) ON DELETE SET NULL,
  parent_task_id TEXT REFERENCES tasks(id) ON DELETE SET NULL,
  title          TEXT NOT NULL CHECK (title <> ''),
  description    TEXT NOT NULL DEFAULT '',
  status         TEXT NOT NULL DEFAULT 'todo'
                 CHECK (status IN ('backlog', 'todo', 'in_progress', 'blocked', 'in_review', 'done', 'cancelled')),
  priority       INTEGER NOT NULL DEFAULT 0 CHECK (priority BETWEEN 0 AND 4),
  due_at         INTEGER,
  created_at     INTEGER NOT NULL,
  updated_at     INTEGER NOT NULL,
  completed_at   INTEGER,
  archived_at    INTEGER
);
CREATE INDEX tasks_project ON tasks(project_id);
CREATE INDEX tasks_status ON tasks(workspace_id, status);

CREATE TABLE task_entities (
  task_id   TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  entity_id TEXT NOT NULL REFERENCES entities(id),
  role      TEXT NOT NULL CHECK (role IN ('primary', 'participant')),
  PRIMARY KEY (task_id, entity_id)
);
CREATE UNIQUE INDEX task_entities_one_primary ON task_entities(task_id) WHERE role = 'primary';
CREATE INDEX task_entities_entity ON task_entities(entity_id);

CREATE TABLE task_domains (
  task_id   TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  domain_id TEXT NOT NULL REFERENCES domains(id),
  role      TEXT NOT NULL CHECK (role IN ('primary', 'participant')),
  PRIMARY KEY (task_id, domain_id)
);
CREATE UNIQUE INDEX task_domains_one_primary ON task_domains(task_id) WHERE role = 'primary';
CREATE INDEX task_domains_domain ON task_domains(domain_id);

-- Humans and agents are assigned the same way.
CREATE TABLE task_assignees (
  task_id      TEXT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  principal_id TEXT NOT NULL REFERENCES principals(id),
  role         TEXT NOT NULL DEFAULT 'assignee' CHECK (role IN ('assignee', 'reviewer')),
  assigned_at  INTEGER NOT NULL,
  PRIMARY KEY (task_id, principal_id, role)
);
CREATE INDEX task_assignees_principal ON task_assignees(principal_id);

-- An agent session (formerly "chat"). doc is the savedChat JSON the app and
-- sync exchange; the other columns are copies of it for queries.
CREATE TABLE agent_sessions (
  id                 TEXT PRIMARY KEY,
  workspace_id       TEXT NOT NULL REFERENCES workspaces(id),
  local_id           INTEGER NOT NULL UNIQUE,
  position           INTEGER NOT NULL,
  runtime            TEXT NOT NULL,
  agent_principal_id TEXT REFERENCES principals(id),
  title              TEXT NOT NULL DEFAULT '',
  dir                TEXT NOT NULL DEFAULT '',
  runtime_session_id TEXT NOT NULL DEFAULT '',
  model              TEXT NOT NULL DEFAULT '',
  account            TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT '',
  running            INTEGER NOT NULL DEFAULT 0,
  turns              INTEGER NOT NULL DEFAULT 0,
  cost_usd           REAL NOT NULL DEFAULT 0,
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL,
  doc                TEXT NOT NULL
);

-- Session context: which entities/domains a session works for. Local only in
-- phase 1 (entities are not synced yet).
CREATE TABLE session_entities (
  session_id TEXT NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE,
  entity_id  TEXT NOT NULL REFERENCES entities(id),
  PRIMARY KEY (session_id, entity_id)
);
CREATE INDEX session_entities_entity ON session_entities(entity_id);

CREATE TABLE session_domains (
  session_id TEXT NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE,
  domain_id  TEXT NOT NULL REFERENCES domains(id),
  PRIMARY KEY (session_id, domain_id)
);
CREATE INDEX session_domains_domain ON session_domains(domain_id);

-- Deleted sessions, so an older copy pulled from another device stays gone.
CREATE TABLE session_tombstones (
  session_id TEXT PRIMARY KEY,
  deleted_at INTEGER NOT NULL,
  synced     INTEGER NOT NULL DEFAULT 0
);

-- One agent turn. No foreign key to the session: runs are an audit trail
-- and outlive a deleted session. cost_usd is this run's own cost.
CREATE TABLE agent_runs (
  id                 TEXT PRIMARY KEY,
  workspace_id       TEXT NOT NULL REFERENCES workspaces(id),
  session_id         TEXT NOT NULL,
  runtime            TEXT NOT NULL,
  model              TEXT NOT NULL DEFAULT '',
  account            TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL CHECK (status IN ('running', 'done', 'error', 'stopped', 'interrupted')),
  prompt             TEXT NOT NULL DEFAULT '',
  error              TEXT NOT NULL DEFAULT '',
  input_tokens       INTEGER NOT NULL DEFAULT 0,
  output_tokens      INTEGER NOT NULL DEFAULT 0,
  cache_read_tokens  INTEGER NOT NULL DEFAULT 0,
  cache_write_tokens INTEGER NOT NULL DEFAULT 0,
  cost_usd           REAL NOT NULL DEFAULT 0,
  started_at         INTEGER NOT NULL,
  ended_at           INTEGER
);
CREATE INDEX agent_runs_started ON agent_runs(workspace_id, started_at);
CREATE INDEX agent_runs_session ON agent_runs(session_id);

CREATE TABLE approval_requests (
  id                 TEXT PRIMARY KEY,
  workspace_id       TEXT NOT NULL REFERENCES workspaces(id),
  source_kind        TEXT NOT NULL CHECK (source_kind IN ('agent_run', 'workflow')),
  source_id          TEXT NOT NULL,
  session_id         TEXT NOT NULL DEFAULT '',
  tool               TEXT NOT NULL DEFAULT '',
  summary            TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL
                     CHECK (status IN ('pending', 'approved', 'approved_always', 'denied', 'expired')),
  requested_at       INTEGER NOT NULL,
  decided_at         INTEGER,
  decided_by         TEXT REFERENCES principals(id)
);
CREATE INDEX approval_requests_status ON approval_requests(workspace_id, status);

-- What waits for the owner. resolved_at closes it (an approval answered);
-- read_at only marks it seen.
CREATE TABLE inbox_items (
  id           TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id),
  kind         TEXT NOT NULL CHECK (kind IN ('approval', 'run_failed', 'run_done')),
  subject_kind TEXT NOT NULL,
  subject_id   TEXT NOT NULL,
  session_id   TEXT NOT NULL DEFAULT '',
  title        TEXT NOT NULL,
  body         TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  read_at      INTEGER,
  resolved_at  INTEGER
);
CREATE INDEX inbox_items_open ON inbox_items(workspace_id, resolved_at, created_at);

-- Append-only operational journal and audit log. Rows keep the workspace
-- they happened in; entity history is read through entity_id.
CREATE TABLE events (
  seq          INTEGER PRIMARY KEY AUTOINCREMENT,
  id           TEXT NOT NULL UNIQUE,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id),
  occurred_at  INTEGER NOT NULL,
  actor_id     TEXT REFERENCES principals(id),
  kind         TEXT NOT NULL,
  subject_kind TEXT NOT NULL DEFAULT '',
  subject_id   TEXT NOT NULL DEFAULT '',
  entity_id    TEXT,
  domain_id    TEXT,
  summary      TEXT NOT NULL DEFAULT '',
  data_json    TEXT NOT NULL DEFAULT '{}'
);
CREATE INDEX events_recent ON events(workspace_id, occurred_at);
CREATE INDEX events_entity ON events(entity_id, occurred_at);

CREATE TRIGGER events_no_update BEFORE UPDATE ON events
BEGIN SELECT RAISE(ABORT, 'events are append-only'); END;
CREATE TRIGGER events_no_delete BEFORE DELETE ON events
BEGIN SELECT RAISE(ABORT, 'events are append-only'); END;
