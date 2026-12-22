CREATE TABLE IF NOT EXISTS schema_migrations (
  version INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  checksum TEXT NOT NULL,
  applied_at_ms INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS workspaces (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL,
  slug TEXT NOT NULL,
  status TEXT NOT NULL,
  default_timezone TEXT NOT NULL,
  settings TEXT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  UNIQUE (slug)
);
CREATE INDEX IF NOT EXISTS ix_workspaces_status ON workspaces (status);

CREATE TABLE IF NOT EXISTS users (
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
CREATE UNIQUE INDEX IF NOT EXISTS ux_users_email_key ON users (email_key) WHERE email_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS ix_users_status ON users (status);

CREATE TABLE IF NOT EXISTS workspace_members (
  workspace_id TEXT NOT NULL,
  user_id TEXT NOT NULL,
  role TEXT NOT NULL,
  status TEXT NOT NULL,
  joined_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, user_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT,
  FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_workspace_members_user ON workspace_members (user_id, status);
CREATE INDEX IF NOT EXISTS ix_workspace_members_role ON workspace_members (workspace_id, role, status);

CREATE TABLE IF NOT EXISTS todos (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  owner_user_id TEXT NULL,
  title TEXT NOT NULL CHECK (length(trim(title)) > 0),
  note TEXT NULL,
  next_action TEXT NULL,
  acceptance_criteria TEXT NULL,
  status TEXT NOT NULL,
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
  UNIQUE (workspace_id, id),
  CHECK (
    (due_kind = 'none' AND due_day IS NULL AND due_at_ms IS NULL) OR
    (due_kind = 'date' AND due_day IS NOT NULL AND due_at_ms IS NULL) OR
    (due_kind = 'datetime' AND due_day IS NULL AND due_at_ms IS NOT NULL)
  ),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT,
  FOREIGN KEY (workspace_id, owner_user_id) REFERENCES workspace_members (workspace_id, user_id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_todos_due ON todos (workspace_id, deleted_at_ms, status, due_at_ms);
CREATE INDEX IF NOT EXISTS ix_todos_due_day ON todos (workspace_id, due_day);
CREATE INDEX IF NOT EXISTS ix_todos_owner ON todos (workspace_id, owner_user_id, deleted_at_ms, status);
CREATE INDEX IF NOT EXISTS ix_todos_updated ON todos (workspace_id, status, updated_at_ms, id);
CREATE INDEX IF NOT EXISTS ix_todos_active_updated ON todos (workspace_id, deleted_at_ms, updated_at_ms, id);
CREATE INDEX IF NOT EXISTS ix_todos_source ON todos (workspace_id, source_type, source_id);
CREATE INDEX IF NOT EXISTS ix_todos_remind ON todos (workspace_id, deleted_at_ms, remind_at_ms);

CREATE TABLE IF NOT EXISTS tags (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  name TEXT NOT NULL,
  normalized_key TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, normalized_key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_tags_workspace_name ON tags (workspace_id, name);

CREATE TABLE IF NOT EXISTS todo_tags (
  workspace_id TEXT NOT NULL,
  todo_id TEXT NOT NULL,
  tag_id TEXT NOT NULL,
  created_at_ms INTEGER NOT NULL,
  PRIMARY KEY (todo_id, tag_id),
  FOREIGN KEY (workspace_id, todo_id) REFERENCES todos (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (workspace_id, tag_id) REFERENCES tags (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_todo_tags_lookup ON todo_tags (workspace_id, tag_id, todo_id);
CREATE INDEX IF NOT EXISTS ix_todo_tags_todo ON todo_tags (workspace_id, todo_id);

CREATE TABLE IF NOT EXISTS todo_links (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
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
  FOREIGN KEY (workspace_id, todo_id) REFERENCES todos (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_todo_links_todo ON todo_links (todo_id, relation, created_at_ms);
CREATE INDEX IF NOT EXISTS ix_todo_links_target ON todo_links (workspace_id, target_type, target_id);

CREATE TABLE IF NOT EXISTS todo_activities (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  todo_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  actor_type TEXT NOT NULL,
  actor_id TEXT NOT NULL,
  body TEXT NULL,
  data TEXT NULL,
  created_at_ms INTEGER NOT NULL,
  FOREIGN KEY (workspace_id, todo_id) REFERENCES todos (workspace_id, id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS ix_todo_activities_todo ON todo_activities (todo_id, created_at_ms, id);
CREATE INDEX IF NOT EXISTS ix_todo_activities_actor ON todo_activities (workspace_id, actor_type, actor_id, created_at_ms);

CREATE TABLE IF NOT EXISTS outbox_events (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NULL,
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
  updated_at_ms INTEGER NOT NULL,
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_outbox_pending ON outbox_events (status, available_at_ms, occurred_at_ms, id);
CREATE INDEX IF NOT EXISTS ix_outbox_workspace_topic ON outbox_events (workspace_id, topic, occurred_at_ms, id);

CREATE TABLE IF NOT EXISTS todo_reminders (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  todo_id TEXT NOT NULL,
  remind_at_ms INTEGER NOT NULL,
  status TEXT NOT NULL,
  fired_at_ms INTEGER NULL,
  outbox_event_id TEXT NULL,
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  UNIQUE (workspace_id, todo_id, remind_at_ms),
  FOREIGN KEY (workspace_id, todo_id) REFERENCES todos (workspace_id, id) ON DELETE CASCADE,
  FOREIGN KEY (outbox_event_id) REFERENCES outbox_events (id) ON DELETE SET NULL
);
CREATE INDEX IF NOT EXISTS ix_todo_reminders_due ON todo_reminders (status, remind_at_ms, id);
CREATE INDEX IF NOT EXISTS ix_todo_reminders_todo ON todo_reminders (workspace_id, todo_id, status);

CREATE VIRTUAL TABLE IF NOT EXISTS todo_fts USING fts5(
  workspace_id UNINDEXED,
  todo_id UNINDEXED,
  title,
  note,
  next_action,
  acceptance_criteria,
  tags,
  tokenize = 'trigram'
);
