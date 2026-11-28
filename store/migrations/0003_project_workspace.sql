-- A project's workspace: its context folder (agents load CLAUDE.md /
-- AGENTS.md there; orqestra.json there lists links and read-only checks)
-- and its main (support) chat. Sessions can belong to projects.
ALTER TABLE projects ADD COLUMN context_dir TEXT NOT NULL DEFAULT '';
ALTER TABLE projects ADD COLUMN main_session_id TEXT NOT NULL DEFAULT '';

CREATE TABLE session_projects (
  session_id TEXT NOT NULL REFERENCES agent_sessions(id) ON DELETE CASCADE,
  project_id TEXT NOT NULL REFERENCES projects(id),
  PRIMARY KEY (session_id, project_id)
);
CREATE INDEX session_projects_project ON session_projects(project_id);
