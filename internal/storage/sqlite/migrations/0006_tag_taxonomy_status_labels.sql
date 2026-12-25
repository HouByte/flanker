CREATE TABLE IF NOT EXISTS todo_statuses (
  id TEXT PRIMARY KEY,
  workspace_id TEXT NOT NULL,
  name TEXT NOT NULL CHECK (length(trim(name)) > 0),
  normalized_key TEXT NOT NULL,
  bucket TEXT NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL,
  archived_at_ms INTEGER NULL,
  UNIQUE (workspace_id, id),
  UNIQUE (workspace_id, normalized_key),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS ix_todo_statuses_bucket
  ON todo_statuses (workspace_id, bucket, archived_at_ms);

ALTER TABLE todos ADD COLUMN status_label_id TEXT NULL;
CREATE INDEX IF NOT EXISTS ix_todos_status_label
  ON todos (workspace_id, status_label_id);

ALTER TABLE tags ADD COLUMN category_name TEXT NULL;
ALTER TABLE tags ADD COLUMN category_key TEXT NULL;
ALTER TABLE tags ADD COLUMN color TEXT NOT NULL DEFAULT '#3F7FD9'
  CHECK (color GLOB '#[0-9A-F][0-9A-F][0-9A-F][0-9A-F][0-9A-F][0-9A-F]');
CREATE INDEX IF NOT EXISTS ix_tags_workspace_category
  ON tags (workspace_id, category_key);
