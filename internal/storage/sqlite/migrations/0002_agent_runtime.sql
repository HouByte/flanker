CREATE TABLE IF NOT EXISTS agent_runs (
  id TEXT PRIMARY KEY,
  agent_key TEXT NOT NULL,
  agent_version INTEGER NOT NULL CHECK (agent_version >= 1),
  prompt_version INTEGER NOT NULL CHECK (prompt_version >= 1),
  prompt_digest TEXT NOT NULL,
  invocation_kind TEXT NOT NULL,
  session_id TEXT NULL,
  initiator_type TEXT NOT NULL,
  initiator_id TEXT NOT NULL,
  status TEXT NOT NULL,
  input_json TEXT NOT NULL DEFAULT '{}',
  output_json TEXT NULL,
  usage_json TEXT NULL,
  model_binding_id TEXT NULL,
  error_code TEXT NULL,
  request_id TEXT NOT NULL DEFAULT '',
  claim_token TEXT NULL,
  attempt INTEGER NOT NULL DEFAULT 0 CHECK (attempt >= 0),
  created_at_ms INTEGER NOT NULL,
  started_at_ms INTEGER NULL,
  ended_at_ms INTEGER NULL,
  updated_at_ms INTEGER NOT NULL,
  revision INTEGER NOT NULL DEFAULT 1 CHECK (revision >= 1)
);
CREATE INDEX IF NOT EXISTS ix_agent_runs_queue
  ON agent_runs (status, created_at_ms, id);
CREATE INDEX IF NOT EXISTS ix_agent_runs_recent
  ON agent_runs (created_at_ms DESC, id);

CREATE TABLE IF NOT EXISTS agent_run_steps (
  id TEXT PRIMARY KEY,
  run_id TEXT NOT NULL,
  sequence_no INTEGER NOT NULL CHECK (sequence_no >= 1),
  kind TEXT NOT NULL,
  payload_json TEXT NOT NULL DEFAULT '{}',
  created_at_ms INTEGER NOT NULL,
  UNIQUE (run_id, sequence_no),
  FOREIGN KEY (run_id) REFERENCES agent_runs (id) ON DELETE CASCADE
);

ALTER TABLE model_usage_records ADD COLUMN agent_run_id TEXT NULL;
CREATE INDEX IF NOT EXISTS ix_model_usage_records_run
  ON model_usage_records (agent_run_id, recorded_at_ms DESC);
