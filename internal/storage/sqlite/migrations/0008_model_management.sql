CREATE TABLE IF NOT EXISTS model_connections (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  provider_key TEXT NOT NULL,
  variant_key TEXT NOT NULL,
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  name_key TEXT NOT NULL,
  name_locked INTEGER NOT NULL DEFAULT 0 CHECK (name_locked IN (0, 1)),
  endpoint_url TEXT NOT NULL,
  credential_ref TEXT NULL,
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  verify_status TEXT NOT NULL DEFAULT 'unverified',
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  deleted_at_ms INTEGER NULL,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_model_connections_name
  ON model_connections (workspace_id, name_key) WHERE deleted_at_ms IS NULL;
CREATE INDEX IF NOT EXISTS ix_model_connections_workspace
  ON model_connections (workspace_id, created_at_ms, id);

CREATE TABLE IF NOT EXISTS model_bindings (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  connection_id TEXT NOT NULL,
  remote_model_id TEXT NOT NULL,
  display_name TEXT NOT NULL CHECK (length(trim(display_name)) > 0),
  alias TEXT NULL,
  native_formats_json TEXT NOT NULL DEFAULT '[]',
  recommended_format TEXT NULL,
  upstream_format TEXT NULL,
  resolved_base_url TEXT NULL,
  capabilities_json TEXT NOT NULL DEFAULT '[]',
  verify_status TEXT NOT NULL DEFAULT 'unverified',
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  deleted_at_ms INTEGER NULL,
  UNIQUE (workspace_id, id),
  FOREIGN KEY (workspace_id, connection_id)
    REFERENCES model_connections (workspace_id, id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_model_bindings_remote
  ON model_bindings (workspace_id, connection_id, remote_model_id) WHERE deleted_at_ms IS NULL;
CREATE INDEX IF NOT EXISTS ix_model_bindings_connection
  ON model_bindings (workspace_id, connection_id, created_at_ms, id);

CREATE TABLE IF NOT EXISTS model_slot_assignments (
  workspace_id TEXT NOT NULL,
  slot_key TEXT NOT NULL,
  connection_id TEXT NULL,
  model_binding_id TEXT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  updated_at_ms INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, slot_key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT,
  FOREIGN KEY (workspace_id, connection_id)
    REFERENCES model_connections (workspace_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (workspace_id, model_binding_id)
    REFERENCES model_bindings (workspace_id, id) ON DELETE RESTRICT
);
