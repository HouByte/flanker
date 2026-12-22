ALTER TABLE outbox_events ADD COLUMN sequence INTEGER;

UPDATE outbox_events
SET sequence = (
  SELECT COUNT(*)
  FROM outbox_events AS prior
  WHERE prior.workspace_id = outbox_events.workspace_id
    AND prior.rowid <= outbox_events.rowid
)
WHERE workspace_id IS NOT NULL;

UPDATE outbox_events
SET sequence = (
  SELECT COUNT(*)
  FROM outbox_events AS prior
  WHERE prior.workspace_id IS NULL
    AND prior.rowid <= outbox_events.rowid
)
WHERE workspace_id IS NULL;

DELETE FROM ui_event_consumers
WHERE NOT EXISTS (
  SELECT 1
  FROM outbox_events AS event
  WHERE event.workspace_id = ui_event_consumers.workspace_id
    AND event.rowid <= ui_event_consumers.last_sequence
);

UPDATE ui_event_consumers
SET last_sequence = (
  SELECT MAX(event.sequence)
  FROM outbox_events AS event
  WHERE event.workspace_id = ui_event_consumers.workspace_id
    AND event.rowid <= ui_event_consumers.last_sequence
);

CREATE UNIQUE INDEX IF NOT EXISTS ux_outbox_workspace_sequence
  ON outbox_events (workspace_id, sequence);
CREATE UNIQUE INDEX IF NOT EXISTS ux_outbox_global_sequence
  ON outbox_events (sequence) WHERE workspace_id IS NULL;
CREATE INDEX IF NOT EXISTS ix_outbox_pending_workspace_sequence
  ON outbox_events (workspace_id, status, available_at_ms, sequence);
