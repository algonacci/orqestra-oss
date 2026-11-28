-- Clients and tasks.
--
-- A client is an outside party projects are done for. Clients are added
-- and removed in Pekerjaan → Klien.
CREATE TABLE clients (
  id           TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL REFERENCES workspaces(id),
  name         TEXT NOT NULL CHECK (name <> ''),
  context_dir  TEXT NOT NULL DEFAULT '',
  created_at   INTEGER NOT NULL,
  updated_at   INTEGER NOT NULL
);

-- A project for a client; its primary entity is the business doing it.
ALTER TABLE projects ADD COLUMN client_id TEXT REFERENCES clients(id);
CREATE INDEX projects_client ON projects(client_id);

-- A task without a project can still belong to a client.
ALTER TABLE tasks ADD COLUMN client_id TEXT REFERENCES clients(id);
CREATE INDEX tasks_client ON tasks(client_id);

CREATE TABLE session_clients (
  session_id TEXT NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE,
  client_id  TEXT NOT NULL REFERENCES clients(id),
  PRIMARY KEY (session_id, client_id)
);
CREATE INDEX session_clients_client ON session_clients(client_id);
