-- An entity's own agent workspace: a context folder (agents load its
-- CLAUDE.md / AGENTS.md) and the session that is its main chat. The session
-- has no foreign key: deleting it leaves the entity to open a new one.
ALTER TABLE entities ADD COLUMN context_dir TEXT NOT NULL DEFAULT '';
ALTER TABLE entities ADD COLUMN main_session_id TEXT NOT NULL DEFAULT '';
