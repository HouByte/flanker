ALTER TABLE model_connections
  ADD COLUMN auth_type TEXT NOT NULL DEFAULT 'auto';
ALTER TABLE model_connections
  ADD COLUMN extra_headers_json TEXT NOT NULL DEFAULT '{}';
ALTER TABLE model_connections
  ADD COLUMN last_verified_at_ms INTEGER NULL;
ALTER TABLE model_connections
  ADD COLUMN last_error_code TEXT NULL;

ALTER TABLE model_bindings
  ADD COLUMN supports_tools INTEGER NOT NULL DEFAULT 0 CHECK (supports_tools IN (0, 1));
ALTER TABLE model_bindings
  ADD COLUMN supports_stream INTEGER NOT NULL DEFAULT 0 CHECK (supports_stream IN (0, 1));
ALTER TABLE model_bindings
  ADD COLUMN supports_vision INTEGER NOT NULL DEFAULT 0 CHECK (supports_vision IN (0, 1));
ALTER TABLE model_bindings
  ADD COLUMN context_window INTEGER NOT NULL DEFAULT 0 CHECK (context_window >= 0);
ALTER TABLE model_bindings
  ADD COLUMN max_output_tokens INTEGER NOT NULL DEFAULT 0 CHECK (max_output_tokens >= 0);
ALTER TABLE model_bindings
  ADD COLUMN last_verified_at_ms INTEGER NULL;

CREATE TABLE IF NOT EXISTS model_verification_runs (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  connection_id TEXT NOT NULL,
  binding_id TEXT NULL,
  upstream_format TEXT NOT NULL,
  status TEXT NOT NULL,
  error_code TEXT NULL,
  latency_ms INTEGER NOT NULL DEFAULT 0 CHECK (latency_ms >= 0),
  checks_json TEXT NOT NULL DEFAULT '[]',
  checked_at_ms INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, connection_id)
    REFERENCES model_connections (workspace_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (workspace_id, binding_id)
    REFERENCES model_bindings (workspace_id, id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_model_verification_runs_binding
  ON model_verification_runs (workspace_id, binding_id, checked_at_ms DESC);
CREATE INDEX IF NOT EXISTS ix_model_verification_runs_connection
  ON model_verification_runs (workspace_id, connection_id, checked_at_ms DESC);

CREATE TABLE IF NOT EXISTS model_provider_catalog_cache (
  workspace_id TEXT NOT NULL,
  connection_id TEXT NOT NULL,
  payload_json TEXT NOT NULL DEFAULT '[]',
  synced_at_ms INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  PRIMARY KEY (workspace_id, connection_id),
  FOREIGN KEY (workspace_id, connection_id)
    REFERENCES model_connections (workspace_id, id) ON DELETE RESTRICT
);

CREATE TABLE IF NOT EXISTS model_usage_records (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  connection_id TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  prompt_tokens INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
  completion_tokens INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
  total_tokens INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
  recorded_at_ms INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, connection_id)
    REFERENCES model_connections (workspace_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (workspace_id, binding_id)
    REFERENCES model_bindings (workspace_id, id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_model_usage_records_binding
  ON model_usage_records (workspace_id, binding_id, recorded_at_ms DESC);
