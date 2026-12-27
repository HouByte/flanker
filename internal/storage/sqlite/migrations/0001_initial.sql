-- Flanker baseline schema.
--
-- This file is the single source of truth for a fresh SQLite database. The
-- project has no released users yet, so the schema is defined as one baseline
-- instead of a chain of migrations: every later change adds a new numbered
-- migration on top of it.

CREATE TABLE schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  checksum TEXT NOT NULL,
  applied_at_ms INTEGER NOT NULL
);
CREATE TABLE users (
  id TEXT PRIMARY KEY,
  display_name TEXT NOT NULL,
  primary_email TEXT NULL,
  email_key TEXT NULL,
  timezone TEXT NULL,
  locale TEXT NOT NULL,
  status TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  deleted_at_ms INTEGER NULL
);
CREATE UNIQUE INDEX ux_users_email_key ON users (email_key) WHERE email_key IS NOT NULL;
CREATE INDEX ix_users_status ON users (status);
CREATE TABLE todos (
  id TEXT PRIMARY KEY,
  owner_user_id TEXT NULL,
  title TEXT NOT NULL CHECK (length(trim(title)) > 0),
  note TEXT NULL,
  next_action TEXT NULL,
  acceptance_criteria TEXT NULL,
  status TEXT NOT NULL,
  status_label_id TEXT NULL,
  status_reason TEXT NULL,
  priority TEXT NULL,
  due_kind TEXT NOT NULL DEFAULT 'none',
  due_day INTEGER NULL,
  due_at_ms INTEGER NULL,
  remind_at_ms INTEGER NULL,
  source_type TEXT NOT NULL,
  source_id TEXT NULL,
  created_by_type TEXT NOT NULL,
  created_by_id TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  closed_at_ms INTEGER NULL,
  deleted_at_ms INTEGER NULL,
  CHECK (
    (due_kind = 'none' AND due_day IS NULL AND due_at_ms IS NULL) OR
    (due_kind = 'date' AND due_day IS NOT NULL AND due_at_ms IS NULL) OR
    (due_kind = 'datetime' AND due_day IS NULL AND due_at_ms IS NOT NULL)
  )
);
CREATE TABLE tags (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  normalized_key TEXT NOT NULL UNIQUE,
  category_name TEXT NULL,
  category_key TEXT NULL,
  color TEXT NOT NULL DEFAULT '#3F7FD9'
    CHECK (color GLOB '#[0-9A-F][0-9A-F][0-9A-F][0-9A-F][0-9A-F][0-9A-F]'),
  sort_order INTEGER NOT NULL DEFAULT 0 CHECK (sort_order >= 0),
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL
);
CREATE TABLE todo_tags (
  todo_id TEXT NOT NULL,
  tag_id TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL,
  PRIMARY KEY (todo_id, tag_id),
  FOREIGN KEY (todo_id) REFERENCES todos (id) ON DELETE CASCADE,
  FOREIGN KEY (tag_id) REFERENCES tags (id) ON DELETE CASCADE
);
CREATE TABLE todo_links (
  id TEXT PRIMARY KEY,
  todo_id TEXT NOT NULL,
  relation TEXT NOT NULL,
  target_type TEXT NOT NULL,
  target_id TEXT NOT NULL,
  target_revision INTEGER NULL,
  label_snapshot TEXT NULL,
  created_by_type TEXT NOT NULL,
  created_by_id TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL,
  UNIQUE (todo_id, relation, target_type, target_id),
  FOREIGN KEY (todo_id) REFERENCES todos (id) ON DELETE CASCADE
);
CREATE TABLE todo_activities (
  id TEXT PRIMARY KEY,
  todo_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  actor_type TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  body TEXT NULL,
  data TEXT NULL,
  created_at_ms INTEGER NOT NULL,
  FOREIGN KEY (todo_id) REFERENCES todos (id) ON DELETE CASCADE
);
CREATE TABLE todo_statuses (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  normalized_key TEXT NOT NULL UNIQUE,
  bucket TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  archived_at_ms INTEGER NULL
);
CREATE TABLE outbox_events (
  sequence INTEGER NOT NULL,
  id TEXT PRIMARY KEY,
  topic TEXT NOT NULL,
  aggregate_type TEXT NOT NULL,
  aggregate_id TEXT NOT NULL,
  payload TEXT NOT NULL,
  event_version INTEGER NOT NULL DEFAULT 1 CHECK (event_version >= 1),
  status TEXT NOT NULL DEFAULT 'pending',
  attempts INTEGER NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  occurred_at_ms INTEGER NOT NULL,
  available_at_ms INTEGER NOT NULL,
  published_at_ms INTEGER NULL,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL
);
CREATE TABLE todo_reminders (
  id TEXT PRIMARY KEY,
  todo_id TEXT NOT NULL,
  remind_at_ms INTEGER NOT NULL,
  status TEXT NOT NULL,
  fired_at_ms INTEGER NULL,
  outbox_event_id TEXT NULL,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  UNIQUE (todo_id, remind_at_ms),
  FOREIGN KEY (todo_id) REFERENCES todos (id) ON DELETE CASCADE,
  FOREIGN KEY (outbox_event_id) REFERENCES outbox_events (id) ON DELETE SET NULL
);
CREATE TABLE tag_order_state (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  updated_at_ms INTEGER NOT NULL
);
CREATE TABLE ui_event_consumers (
  consumer_id TEXT PRIMARY KEY,
  last_sequence INTEGER NOT NULL CHECK (last_sequence > 0),
  updated_at_ms INTEGER NOT NULL
);
CREATE TABLE capability_idempotency (
  principal_hash TEXT NOT NULL,
  capability TEXT NOT NULL,
  key_hash TEXT NOT NULL,
  request_hash TEXT NOT NULL,
  result_json TEXT NOT NULL CHECK (json_valid(result_json)),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  expires_at_ms INTEGER NOT NULL,
  PRIMARY KEY (principal_hash, capability, key_hash)
);
CREATE TABLE capability_audit_logs (
  id TEXT PRIMARY KEY,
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
  created_at_ms INTEGER NOT NULL
);
CREATE TABLE model_connections (
  id TEXT PRIMARY KEY,
  provider_key TEXT NOT NULL,
  variant_key TEXT NOT NULL,
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  name_key TEXT NOT NULL,
  name_locked INTEGER NOT NULL DEFAULT 0 CHECK (name_locked IN (0, 1)),
  endpoint_url TEXT NOT NULL,
  credential_ref TEXT NULL,
  auth_type TEXT NOT NULL DEFAULT 'auto',
  extra_headers_json TEXT NOT NULL DEFAULT '{}',
  enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
  verify_status TEXT NOT NULL DEFAULT 'unverified',
  last_verified_at_ms INTEGER NULL,
  last_error_code TEXT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  deleted_at_ms INTEGER NULL
);
CREATE TABLE model_bindings (
  id TEXT PRIMARY KEY,
  connection_id TEXT NOT NULL,
  remote_model_id TEXT NOT NULL,
  display_name TEXT NOT NULL CHECK (length(trim(display_name)) > 0),
  alias TEXT NULL,
  native_formats_json TEXT NOT NULL DEFAULT '[]',
  recommended_format TEXT NULL,
  upstream_format TEXT NULL,
  resolved_base_url TEXT NULL,
  capabilities_json TEXT NOT NULL DEFAULT '[]',
  supports_tools INTEGER NOT NULL DEFAULT 0 CHECK (supports_tools IN (0, 1)),
  supports_stream INTEGER NOT NULL DEFAULT 0 CHECK (supports_stream IN (0, 1)),
  supports_vision INTEGER NOT NULL DEFAULT 0 CHECK (supports_vision IN (0, 1)),
  context_window INTEGER NOT NULL DEFAULT 0 CHECK (context_window >= 0),
  max_output_tokens INTEGER NOT NULL DEFAULT 0 CHECK (max_output_tokens >= 0),
  verify_status TEXT NOT NULL DEFAULT 'unverified',
  last_verified_at_ms INTEGER NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  deleted_at_ms INTEGER NULL,
  FOREIGN KEY (connection_id) REFERENCES model_connections (id) ON DELETE RESTRICT
);
CREATE TABLE model_slot_assignments (
  slot_key TEXT PRIMARY KEY,
  connection_id TEXT NULL,
  model_binding_id TEXT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  updated_at_ms INTEGER NOT NULL,
  FOREIGN KEY (connection_id) REFERENCES model_connections (id) ON DELETE RESTRICT,
  FOREIGN KEY (model_binding_id) REFERENCES model_bindings (id) ON DELETE RESTRICT
);
CREATE TABLE model_verification_runs (
  id TEXT PRIMARY KEY,
  connection_id TEXT NOT NULL,
  binding_id TEXT NULL,
  upstream_format TEXT NOT NULL,
  status TEXT NOT NULL,
  error_code TEXT NULL,
  latency_ms INTEGER NOT NULL DEFAULT 0 CHECK (latency_ms >= 0),
  checks_json TEXT NOT NULL DEFAULT '[]',
  checked_at_ms INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  FOREIGN KEY (connection_id) REFERENCES model_connections (id) ON DELETE RESTRICT,
  FOREIGN KEY (binding_id) REFERENCES model_bindings (id) ON DELETE RESTRICT
);
CREATE TABLE model_provider_catalog_cache (
  connection_id TEXT PRIMARY KEY,
  payload_json TEXT NOT NULL DEFAULT '[]',
  synced_at_ms INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  FOREIGN KEY (connection_id) REFERENCES model_connections (id) ON DELETE RESTRICT
);
CREATE TABLE model_usage_records (
  id TEXT PRIMARY KEY,
  connection_id TEXT NOT NULL,
  binding_id TEXT NOT NULL,
  prompt_tokens INTEGER NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
  completion_tokens INTEGER NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
  total_tokens INTEGER NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
  recorded_at_ms INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  FOREIGN KEY (connection_id) REFERENCES model_connections (id) ON DELETE RESTRICT,
  FOREIGN KEY (binding_id) REFERENCES model_bindings (id) ON DELETE RESTRICT
);
CREATE INDEX ix_todos_due ON todos (deleted_at_ms, status, due_at_ms);
CREATE INDEX ix_todos_due_day ON todos (due_day);
CREATE INDEX ix_todos_owner ON todos (owner_user_id, deleted_at_ms, status);
CREATE INDEX ix_todos_updated ON todos (status, updated_at_ms, id);
CREATE INDEX ix_todos_active_updated ON todos (deleted_at_ms, updated_at_ms, id);
CREATE INDEX ix_todos_source ON todos (source_type, source_id);
CREATE INDEX ix_todos_remind ON todos (deleted_at_ms, remind_at_ms);
CREATE INDEX ix_todos_status_label ON todos (status_label_id);
CREATE INDEX ix_tags_name ON tags (name);
CREATE INDEX ix_tags_category ON tags (category_key);
CREATE INDEX ix_tags_order ON tags (sort_order, name);
CREATE INDEX ix_todo_tags_lookup ON todo_tags (tag_id, todo_id);
CREATE INDEX ix_todo_tags_todo ON todo_tags (todo_id);
CREATE INDEX ix_todo_links_todo ON todo_links (todo_id, relation, created_at_ms);
CREATE INDEX ix_todo_links_target ON todo_links (target_type, target_id);
CREATE INDEX ix_todo_activities_todo ON todo_activities (todo_id, created_at_ms, id);
CREATE INDEX ix_todo_activities_actor ON todo_activities (actor_type, actor_id, created_at_ms);
CREATE INDEX ix_todo_reminders_due ON todo_reminders (status, remind_at_ms, id);
CREATE INDEX ix_todo_reminders_todo ON todo_reminders (todo_id, status);
CREATE INDEX ix_todo_statuses_bucket ON todo_statuses (bucket, archived_at_ms);
CREATE UNIQUE INDEX ux_outbox_sequence ON outbox_events (sequence);
CREATE INDEX ix_outbox_pending ON outbox_events (status, available_at_ms, sequence);
CREATE INDEX ix_outbox_topic ON outbox_events (topic, occurred_at_ms, id);
CREATE INDEX ix_ui_event_consumers_updated ON ui_event_consumers (updated_at_ms);
CREATE INDEX ix_capability_idempotency_expires ON capability_idempotency (expires_at_ms);
CREATE INDEX ix_capability_audit_created ON capability_audit_logs (created_at_ms, id);
CREATE INDEX ix_capability_audit_request ON capability_audit_logs (request_id);
CREATE INDEX ix_capability_audit_outcome ON capability_audit_logs (capability, outcome, created_at_ms);
CREATE UNIQUE INDEX ux_model_connections_name ON model_connections (name_key) WHERE deleted_at_ms IS NULL;
CREATE INDEX ix_model_connections_created ON model_connections (created_at_ms, id);
CREATE UNIQUE INDEX ux_model_bindings_remote ON model_bindings (connection_id, remote_model_id) WHERE deleted_at_ms IS NULL;
CREATE INDEX ix_model_bindings_connection ON model_bindings (connection_id, created_at_ms, id);
CREATE INDEX ix_model_verification_runs_binding ON model_verification_runs (binding_id, checked_at_ms DESC);
CREATE INDEX ix_model_verification_runs_connection ON model_verification_runs (connection_id, checked_at_ms DESC);
CREATE INDEX ix_model_usage_records_binding ON model_usage_records (binding_id, recorded_at_ms DESC);
CREATE VIRTUAL TABLE todo_fts USING fts5(
  todo_id UNINDEXED,
  title,
  note,
  next_action,
  acceptance_criteria,
  tags,
  tokenize = 'trigram'
)
