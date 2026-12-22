package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const outboxColumns = `
	id, workspace_id, topic, aggregate_type, aggregate_id, payload, event_version,
	status, attempts, occurred_at_ms, available_at_ms, published_at_ms, created_at_ms, updated_at_ms`

// OutboxStore provides read access to the transactional outbox for workers and tests.
type OutboxStore struct {
	db *DB
}

// NewOutboxStore creates an outbox reader over db.
func NewOutboxStore(db *DB) *OutboxStore {
	return &OutboxStore{db: db}
}

// List returns workspace events ordered by occurrence time and ID. An empty topic returns all topics.
func (s *OutboxStore) List(ctx context.Context, workspaceID platform.ID, topic string) ([]outbox.Event, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}

	query := `SELECT ` + outboxColumns + ` FROM outbox_events WHERE workspace_id = ?`
	args := []any{workspaceID.String()}
	if strings.TrimSpace(topic) != "" {
		query += ` AND topic = ?`
		args = append(args, topic)
	}
	query += ` ORDER BY occurred_at_ms, id`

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

// Get returns one outbox event within a workspace.
func (s *OutboxStore) Get(ctx context.Context, workspaceID, eventID platform.ID) (outbox.Event, error) {
	if s == nil || s.db == nil {
		return outbox.Event{}, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return outbox.Event{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if !eventID.Valid() {
		return outbox.Event{}, platform.NewValidation("event_id", "invalid", "event ID must be a canonical ULID")
	}
	event, err := scanOutboxEvent(s.db.Reader().QueryRowContext(
		ctx,
		`SELECT `+outboxColumns+` FROM outbox_events WHERE workspace_id = ? AND id = ?`,
		workspaceID.String(),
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

// GetGlobal returns one global outbox event (workspace_id IS NULL) by ID.
func (s *OutboxStore) GetGlobal(ctx context.Context, eventID platform.ID) (outbox.Event, error) {
	if s == nil || s.db == nil {
		return outbox.Event{}, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !eventID.Valid() {
		return outbox.Event{}, platform.NewValidation("event_id", "invalid", "event ID must be a canonical ULID")
	}
	event, err := scanOutboxEvent(s.db.Reader().QueryRowContext(
		ctx,
		`SELECT `+outboxColumns+` FROM outbox_events WHERE workspace_id IS NULL AND id = ?`,
		eventID.String(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return outbox.Event{}, platform.ErrNotFound
	}
	if err != nil {
		return outbox.Event{}, fault.Wrap(err, "load global outbox event")
	}
	return event, nil
}
