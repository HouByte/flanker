CREATE TABLE IF NOT EXISTS ui_event_consumers (
  workspace_id TEXT NOT NULL,
  consumer_id TEXT NOT NULL,
  last_sequence INTEGER NOT NULL CHECK (last_sequence > 0),
  updated_at_ms INTEGER NOT NULL,
  PRIMARY KEY (workspace_id, consumer_id),
  FOREIGN KEY (workspace_id) REFERENCES workspaces (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS ix_ui_event_consumers_updated ON ui_event_consumers (workspace_id, updated_at_ms);
