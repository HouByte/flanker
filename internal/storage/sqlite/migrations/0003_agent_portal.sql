CREATE TABLE IF NOT EXISTS sessions (
  id TEXT PRIMARY KEY,
  channel TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '',
  publication_id TEXT NULL,
  visitor_key TEXT NULL,
  visitor_ip TEXT NULL,
  status TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  deleted_at_ms INTEGER NULL
);

CREATE TABLE IF NOT EXISTS agent_publications (
  id TEXT PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE,
  portal_name TEXT NOT NULL,
  portal_desc TEXT NOT NULL DEFAULT '',
  prompt_text TEXT NOT NULL,
  prompt_sha256 TEXT NOT NULL,
  knowledge_dirs_json TEXT NOT NULL DEFAULT '[]',
  visibility TEXT NOT NULL,
  model_binding_id TEXT NOT NULL,
  reasoning_effort TEXT NOT NULL,
  quick_links_json TEXT NOT NULL DEFAULT '[]',
  status TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  deleted_at_ms INTEGER NULL
);

CREATE INDEX IF NOT EXISTS ix_sessions_channel ON sessions (channel, updated_at_ms DESC, id DESC);
CREATE INDEX IF NOT EXISTS ix_sessions_visitor ON sessions (visitor_key, updated_at_ms DESC, id DESC);
CREATE INDEX IF NOT EXISTS ix_agent_publications_status ON agent_publications (status, updated_at_ms DESC, id DESC);
