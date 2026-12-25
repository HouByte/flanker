ALTER TABLE tags ADD COLUMN sort_order INTEGER NOT NULL DEFAULT 0 CHECK (sort_order >= 0);
CREATE INDEX IF NOT EXISTS ix_tags_workspace_order
  ON tags (workspace_id, sort_order, name);

CREATE TABLE IF NOT EXISTS tag_order_state (
  workspace_id TEXT PRIMARY KEY,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  updated_at_ms INTEGER NOT NULL,
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);
