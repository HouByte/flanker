CREATE TABLE IF NOT EXISTS capability_idempotency (
  workspace_id TEXT NOT NULL,
  principal_hash TEXT NOT NULL,
  capability TEXT NOT NULL,
  key_hash TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  result_json TEXT NOT NULL CHECK (json_valid(result_json)),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  expires_at_ms INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, principal_hash, capability, key_hash),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_capability_idempotency_expires ON capability_idempotency (expires_at_ms);

CREATE TABLE IF NOT EXISTS capability_audit_logs (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NULL,
  request_id TEXT NOT NULL,
  capability TEXT NOT NULL,
  target_type TEXT NOT NULL,
  target_id TEXT NOT NULL,
  actor_type TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  outcome TEXT NOT NULL CHECK (outcome IN ('allowed', 'denied', 'failed')),
  error_code TEXT NOT NULL DEFAULT '',
  replayed INTEGER NOT NULL DEFAULT 0 CHECK (replayed IN (0, 1)),
  duration_ms INTEGER NOT NULL CHECK (duration_ms >= 0),
  created_at_ms INTEGER NOT NULL,
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_capability_audit_workspace_created ON capability_audit_logs (workspace_id, created_at_ms, id);
CREATE INDEX IF NOT EXISTS ix_capability_audit_request ON capability_audit_logs (request_id);
CREATE INDEX IF NOT EXISTS ix_capability_audit_outcome ON capability_audit_logs (capability, outcome, created_at_ms);
