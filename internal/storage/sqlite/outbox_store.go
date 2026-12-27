package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const outboxColumns = `
	sequence, id, topic, aggregate_type, aggregate_id, payload, event_version,
	status, attempts, occurred_at_ms, available_at_ms, published_at_ms, created_at_ms, updated_at_ms`

// OutboxStore provides read access to the transactional outbox for workers and tests.
type OutboxStore struct {
	db *DB
}

// NewOutboxStore creates an outbox reader over db.
func NewOutboxStore(db *DB) *OutboxStore {
	return &OutboxStore{db: db}
}

// List returns events ordered by committed sequence. An empty topic returns all topics.
func (s *OutboxStore) List(ctx context.Context, topic string) ([]outbox.Event, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}

	query := `SELECT ` + outboxColumns + ` FROM outbox_events`
	args := []any{}
	if strings.TrimSpace(topic) != "" {
		query += ` WHERE topic = ?`
		args = append(args, topic)
	}
	query += ` ORDER BY sequence, id`

	rows, err := s.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fault.Wrap(err, "query outbox events")
	}
	defer rows.Close()

	events := []outbox.Event{}
	for rows.Next() {
		event, err := scanOutboxEvent(rows)
		if err != nil {
			return nil, fault.Wrap(err, "scan outbox event")
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fault.Wrap(err, "iterate outbox events")
	}
	return events, nil
}

// Get returns one outbox event by ID.
func (s *OutboxStore) Get(ctx context.Context, eventID platform.ID) (outbox.Event, error) {
	if s == nil || s.db == nil {
		return outbox.Event{}, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !eventID.Valid() {
		return outbox.Event{}, platform.NewValidation("event_id", "invalid", "event ID must be a canonical ULID")
	}
	event, err := scanOutboxEvent(s.db.Reader().QueryRowContext(
		ctx,
		`SELECT `+outboxColumns+` FROM outbox_events WHERE id = ?`,
		eventID.String(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return outbox.Event{}, platform.ErrNotFound
	}
	if err != nil {
		return outbox.Event{}, fault.Wrap(err, "load outbox event")
	}
	return event, nil
}

// Pending returns outbox events ready for dispatch in stable order.
func (s *OutboxStore) Pending(ctx context.Context, now time.Time, limit int) ([]outbox.Event, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if limit <= 0 {
		return []outbox.Event{}, nil
	}
	if now.IsZero() {
		return nil, platform.NewValidation("now", "required", "dispatch time is required")
	}
	rows, err := s.db.Reader().QueryContext(
		ctx,
		`SELECT `+outboxColumns+`
		 FROM outbox_events
		 WHERE status = ? AND available_at_ms <= ?
		 ORDER BY sequence
		 LIMIT ?`,
		string(outbox.StatusPending),
		platform.UnixMillis(platform.NormalizeTime(now)),
		limit,
	)
	if err != nil {
		return nil, fault.Wrap(err, "query pending outbox events")
	}
	defer rows.Close()

	events := []outbox.Event{}
	for rows.Next() {
		event, err := scanOutboxEvent(rows)
		if err != nil {
			return nil, fault.Wrap(err, "scan pending outbox event")
		}
		events = append(events, event)
	}
	if err := rows.Err(); err != nil {
		return nil, fault.Wrap(err, "iterate pending outbox events")
	}
	return events, nil
}

// MarkPublished marks events as delivered to the event sink.
func (s *OutboxStore) MarkPublished(ctx context.Context, eventIDs []platform.ID, now time.Time) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if len(eventIDs) == 0 {
		return nil
	}
	if now.IsZero() {
		return platform.NewValidation("now", "required", "publish time is required")
	}
	nowMs := platform.UnixMillis(platform.NormalizeTime(now))
	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		for _, eventID := range eventIDs {
			if !eventID.Valid() {
				return platform.NewValidation("event_id", "invalid", "event ID must be a canonical ULID")
			}
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE outbox_events
				 SET status = ?, published_at_ms = ?, updated_at_ms = ?, attempts = attempts + 1
				 WHERE id = ? AND status IN (?, ?)`,
				string(outbox.StatusPublished),
				nowMs,
				nowMs,
				eventID.String(),
				string(outbox.StatusPending),
				string(outbox.StatusLeased),
			); err != nil {
				return fault.Wrap(err, "mark outbox event published")
			}
		}
		return nil
	})
}
