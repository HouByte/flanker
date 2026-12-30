CREATE TABLE IF NOT EXISTS portal_settings (
  id TEXT PRIMARY KEY,
  portal_name TEXT NOT NULL CHECK (length(trim(portal_name)) > 0),
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1),
  created_at_ms INTEGER NOT NULL,
  updated_at_ms INTEGER NOT NULL
);

INSERT OR IGNORE INTO portal_settings
  (id, portal_name, revision, created_at_ms, updated_at_ms)
VALUES
  ('portal', 'Agent 门户', 1,
   CAST(strftime('%s', 'now') AS INTEGER) * 1000,
   CAST(strftime('%s', 'now') AS INTEGER) * 1000);
