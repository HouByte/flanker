package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// ListEventsAfter returns workspace events with a Workspace sequence strictly greater than afterSequence.
func (s *OutboxStore) ListEventsAfter(
	ctx context.Context,
	workspaceID platform.ID,
	afterSequence int64,
	limit int,
) ([]outbox.Event, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if afterSequence < 0 {
		return nil, platform.NewValidation("cursor", "invalid", "cursor sequence cannot be negative")
	}
	if limit <= 0 {
		return []outbox.Event{}, nil
	}

	var events []outbox.Event
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+outboxColumns+`
			 FROM outbox_events
			 WHERE workspace_id = ? AND sequence > ?
			 ORDER BY sequence
			 LIMIT ?`,
			workspaceID.String(),
			afterSequence,
			limit,
		)
		if err != nil {
			return fault.Wrap(err, "query UI events after sequence")
		}
		defer rows.Close()

		loaded := []outbox.Event{}
		for rows.Next() {
			event, err := scanOutboxEvent(rows)
			if err != nil {
				return fault.Wrap(err, "scan UI event after sequence")
			}
			loaded = append(loaded, event)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate UI events after sequence")
		}
		events = loaded
		return nil
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}

// ConsumerCursor returns one server-derived consumer's persisted sequence cursor.
func (s *OutboxStore) ConsumerCursor(
	ctx context.Context,
	workspaceID platform.ID,
	consumerID string,
) (eventstream.Cursor, bool, error) {
	if s == nil || s.db == nil {
		return eventstream.Cursor{}, false, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return eventstream.Cursor{}, false, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if consumerID == "" {
		return eventstream.Cursor{}, false, platform.NewValidation("consumer_id", "required", "consumer ID is required")
	}

	var sequence int64
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(
			ctx,
			`SELECT last_sequence
			 FROM ui_event_consumers
			 WHERE workspace_id = ? AND consumer_id = ?`,
			workspaceID.String(),
			consumerID,
		).Scan(&sequence)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return eventstream.Cursor{}, false, nil
	}
	if err != nil {
		return eventstream.Cursor{}, false, fault.Wrap(err, "load UI event consumer cursor")
	}
	if sequence <= 0 {
		return eventstream.Cursor{}, false, platform.NewValidation("cursor", "invalid", "stored consumer cursor sequence is invalid")
	}
	return eventstream.Cursor{WorkspaceID: workspaceID, Sequence: sequence}, true, nil
}

// AdvanceConsumerCursor validates a real workspace event sequence and monotonically advances the consumer cursor.
func (s *OutboxStore) AdvanceConsumerCursor(
	ctx context.Context,
	workspaceID platform.ID,
	consumerID string,
	cursor eventstream.Cursor,
	now time.Time,
) (eventstream.Cursor, bool, error) {
	if s == nil || s.db == nil {
		return eventstream.Cursor{}, false, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !cursor.Valid() || cursor.WorkspaceID != workspaceID {
		return eventstream.Cursor{}, false, platform.NewValidation("cursor", "invalid", "cursor must belong to the workspace")
	}
	if consumerID == "" {
		return eventstream.Cursor{}, false, platform.NewValidation("consumer_id", "required", "consumer ID is required")
	}
	now = platform.NormalizeTime(now)
	if now.IsZero() {
		return eventstream.Cursor{}, false, platform.NewValidation("now", "required", "cursor update time is required")
	}

	var effective eventstream.Cursor
	advanced := false
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND sequence = ?`,
			workspaceID.String(),
			cursor.Sequence,
		).Scan(&exists); err != nil {
			return fault.Wrap(err, "verify UI event cursor sequence")
		}
		if exists != 1 {
			return platform.NewInvalidCursor("cursor sequence does not reference an outbox event in this workspace")
		}

		var existingSequence int64
		found := false
		err := tx.QueryRowContext(
			ctx,
			`SELECT last_sequence
			 FROM ui_event_consumers
			 WHERE workspace_id = ? AND consumer_id = ?`,
			workspaceID.String(),
			consumerID,
		).Scan(&existingSequence)
		switch {
		case err == nil:
			found = true
		case errors.Is(err, sql.ErrNoRows):
		default:
			return fault.Wrap(err, "load existing UI event consumer cursor")
		}

		if found {
			switch {
			case cursor.Sequence < existingSequence:
				return platform.NewConflict("cursor_regression", "cursor cannot move backward")
			case cursor.Sequence == existingSequence:
				effective = eventstream.Cursor{WorkspaceID: workspaceID, Sequence: existingSequence}
				return nil
			}
		}

		nowMs := platform.UnixMillis(now)
		if found {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE ui_event_consumers
				 SET last_sequence = ?, updated_at_ms = ?
				 WHERE workspace_id = ? AND consumer_id = ?`,
				cursor.Sequence,
				nowMs,
				workspaceID.String(),
				consumerID,
			); err != nil {
				return fault.Wrap(err, "advance UI event consumer cursor")
			}
		} else {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO ui_event_consumers
				 (workspace_id, consumer_id, last_sequence, updated_at_ms)
				 VALUES (?, ?, ?, ?)`,
				workspaceID.String(),
				consumerID,
				cursor.Sequence,
				nowMs,
			); err != nil {
				return fault.Wrap(err, "insert UI event consumer cursor")
			}
		}
		effective = cursor
		advanced = true
		return nil
	})
	if err != nil {
		return eventstream.Cursor{}, false, err
	}
	return effective, advanced, nil
}
