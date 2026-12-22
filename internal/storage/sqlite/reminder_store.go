package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/reminder"
	"github.com/HouByte/flanker/internal/todo"
)

// ReminderStore implements the derived reminder projection and due scanner.
type ReminderStore struct {
	db  *DB
	ids platform.Generator
}

// NewReminderStore creates a reminder store over db.
func NewReminderStore(db *DB, ids platform.Generator) *ReminderStore {
	return &ReminderStore{db: db, ids: ids}
}

// Rebuild reconciles pending reminders from authoritative Todos without re-arming fired occurrences.
func (s *ReminderStore) Rebuild(ctx context.Context, now time.Time) (reminder.RebuildResult, error) {
	if s == nil || s.db == nil {
		return reminder.RebuildResult{}, platform.NewValidation("reminder_store", "unconfigured", "database is required")
	}
	now = platform.NormalizeTime(now)
	nowMs := platform.UnixMillis(now)

	var result reminder.RebuildResult
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		canceled, err := cancelStalePendingTx(ctx, tx, nowMs)
		if err != nil {
			return err
		}
		result.Canceled = canceled

		type candidate struct {
			workspaceID platform.ID
			todoID      platform.ID
			remindAtMs  int64
		}
		rows, err := tx.QueryContext(
			ctx,
			`SELECT t.workspace_id, t.id, t.remind_at_ms
			 FROM todos t
			 WHERE t.deleted_at_ms IS NULL
			   AND t.remind_at_ms IS NOT NULL
			   AND t.status NOT IN (?, ?)
			 ORDER BY t.workspace_id, t.id`,
			string(todo.StatusDone),
			string(todo.StatusCanceled),
		)
		if err != nil {
			return fault.Wrap(err, "list Todos for reminder rebuild")
		}
		candidates := make([]candidate, 0)
		for rows.Next() {
			var workspaceRaw, todoRaw sql.NullString
			var remindAt sql.NullInt64
			if err := rows.Scan(&workspaceRaw, &todoRaw, &remindAt); err != nil {
				_ = rows.Close()
				return fault.Wrap(err, "scan Todo for reminder rebuild")
			}
			workspaceID, err := parseStoredID("workspace", workspaceRaw)
			if err != nil {
				_ = rows.Close()
				return err
			}
			todoID, err := parseStoredID("todo", todoRaw)
			if err != nil {
				_ = rows.Close()
				return err
			}
			candidates = append(candidates, candidate{
				workspaceID: workspaceID,
				todoID:      todoID,
				remindAtMs:  remindAt.Int64,
			})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fault.Wrap(err, "iterate Todos for reminder rebuild")
		}
		if err := rows.Close(); err != nil {
			return fault.Wrap(err, "close reminder rebuild rows")
		}

		for _, item := range candidates {
			if err := ensureReminderOccurrenceTx(ctx, tx, s.ids, item.workspaceID, item.todoID, item.remindAtMs, nowMs); err != nil {
				return err
			}
		}

		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM todo_reminders WHERE status = ?`,
			string(reminder.StatusPending),
		).Scan(&result.Pending); err != nil {
			return fault.Wrap(err, "count pending reminders")
		}
		return nil
	})
	if err != nil {
		return reminder.RebuildResult{}, err
	}
	return result, nil
}

// ScanDue fires each due pending reminder once and writes reminder-due outbox events.
func (s *ReminderStore) ScanDue(ctx context.Context, now time.Time, limit int) ([]reminder.Occurrence, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("reminder_store", "unconfigured", "database is required")
	}
	if limit <= 0 {
		return nil, platform.NewValidation("limit", "invalid", "reminder scan limit must be positive")
	}
	now = platform.NormalizeTime(now)
	nowMs := platform.UnixMillis(now)

	type candidate struct {
		id           platform.ID
		workspaceID  platform.ID
		todoID       platform.ID
		remindAtMs   int64
		todoRevision platform.Revision
	}
	var fired []reminder.Occurrence

	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := cancelStalePendingTx(ctx, tx, nowMs); err != nil {
			return err
		}

		rows, err := tx.QueryContext(
			ctx,
			`SELECT r.id, r.workspace_id, r.todo_id, r.remind_at_ms, t.revision
			 FROM todo_reminders r
			 JOIN todos t ON t.workspace_id = r.workspace_id AND t.id = r.todo_id
			 WHERE r.status = ?
			   AND r.remind_at_ms <= ?
			   AND t.deleted_at_ms IS NULL
			   AND t.remind_at_ms = r.remind_at_ms
			   AND t.status NOT IN (?, ?)
			 ORDER BY r.remind_at_ms, r.id
			 LIMIT ?`,
			string(reminder.StatusPending),
			nowMs,
			string(todo.StatusDone),
			string(todo.StatusCanceled),
			limit,
		)
		if err != nil {
			return fault.Wrap(err, "query due reminders")
		}
		candidates := make([]candidate, 0)
		for rows.Next() {
			var idRaw, workspaceRaw, todoRaw sql.NullString
			var remindAt, revision sql.NullInt64
			if err := rows.Scan(&idRaw, &workspaceRaw, &todoRaw, &remindAt, &revision); err != nil {
				_ = rows.Close()
				return fault.Wrap(err, "scan due reminder")
			}
			id, err := parseStoredID("reminder", idRaw)
			if err != nil {
				_ = rows.Close()
				return err
			}
			workspaceID, err := parseStoredID("workspace", workspaceRaw)
			if err != nil {
				_ = rows.Close()
				return err
			}
			todoID, err := parseStoredID("todo", todoRaw)
			if err != nil {
				_ = rows.Close()
				return err
			}
			candidates = append(candidates, candidate{
				id:           id,
				workspaceID:  workspaceID,
				todoID:       todoID,
				remindAtMs:   remindAt.Int64,
				todoRevision: platform.Revision(revision.Int64),
			})
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fault.Wrap(err, "iterate due reminders")
		}
		if err := rows.Close(); err != nil {
			return fault.Wrap(err, "close due reminder rows")
		}

		for _, item := range candidates {
			result, err := tx.ExecContext(
				ctx,
				`UPDATE todo_reminders
				 SET status = ?, fired_at_ms = ?, updated_at_ms = ?
				 WHERE id = ? AND status = ?`,
				string(reminder.StatusFired),
				nowMs,
				nowMs,
				item.id.String(),
				string(reminder.StatusPending),
			)
			if err != nil {
				return fault.Wrap(err, "mark reminder fired")
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return fault.Wrap(err, "read reminder update count")
			}
			if affected != 1 {
				continue
			}

			eventID, err := generateID(s.ids, "reminder event ID")
			if err != nil {
				return err
			}
			event, err := outbox.NewEvent(
				eventID,
				&item.workspaceID,
				outbox.TopicReminderDue,
				outbox.AggregateReminder,
				item.id.String(),
				outbox.ReminderDuePayload{
					WorkspaceID:  item.workspaceID.String(),
					ReminderID:   item.id.String(),
					TodoID:       item.todoID.String(),
					RemindAtMs:   item.remindAtMs,
					FiredAtMs:    nowMs,
					TodoRevision: item.todoRevision,
				},
				now,
			)
			if err != nil {
				return fault.Wrap(err, "create reminder-due event")
			}
			if _, err := insertOutboxTx(ctx, tx, event); err != nil {
				return err
			}
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE todo_reminders SET outbox_event_id = ? WHERE id = ?`,
				eventID.String(),
				item.id.String(),
			); err != nil {
				return fault.Wrap(err, "link reminder-due event")
			}

			firedAt := now
			eventIDCopy := eventID
			fired = append(fired, reminder.Occurrence{
				ID:            item.id,
				WorkspaceID:   item.workspaceID,
				TodoID:        item.todoID,
				RemindAt:      platform.TimeFromMillis(item.remindAtMs),
				Status:        reminder.StatusFired,
				FiredAt:       &firedAt,
				OutboxEventID: &eventIDCopy,
			})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return fired, nil
}

func cancelStalePendingTx(ctx context.Context, tx *sql.Tx, nowMs int64) (int, error) {
	result, err := tx.ExecContext(
		ctx,
		`UPDATE todo_reminders
		 SET status = ?, updated_at_ms = ?
		 WHERE status = ?
		   AND NOT EXISTS (
		     SELECT 1 FROM todos t
		     WHERE t.workspace_id = todo_reminders.workspace_id
		       AND t.id = todo_reminders.todo_id
		       AND t.deleted_at_ms IS NULL
		       AND t.remind_at_ms = todo_reminders.remind_at_ms
		       AND t.status NOT IN (?, ?)
		   )`,
		string(reminder.StatusCanceled),
		nowMs,
		string(reminder.StatusPending),
		string(todo.StatusDone),
		string(todo.StatusCanceled),
	)
	if err != nil {
		return 0, fault.Wrap(err, "cancel stale pending reminders")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return 0, fault.Wrap(err, "read canceled reminder count")
	}
	return int(affected), nil
}

func ensureReminderOccurrenceTx(
	ctx context.Context,
	tx *sql.Tx,
	ids platform.Generator,
	workspaceID, todoID platform.ID,
	remindAtMs, nowMs int64,
) error {
	var (
		id          sql.NullString
		status      sql.NullString
		firedAt     sql.NullInt64
		outboxEvent sql.NullString
	)
	err := tx.QueryRowContext(
		ctx,
		`SELECT id, status, fired_at_ms, outbox_event_id
		 FROM todo_reminders
		 WHERE workspace_id = ? AND todo_id = ? AND remind_at_ms = ?`,
		workspaceID.String(),
		todoID.String(),
		remindAtMs,
	).Scan(&id, &status, &firedAt, &outboxEvent)
	if errors.Is(err, sql.ErrNoRows) {
		reminderID, err := generateID(ids, "reminder ID")
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(
			ctx,
			`INSERT INTO todo_reminders
			 (id, workspace_id, todo_id, remind_at_ms, status, fired_at_ms, outbox_event_id, created_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, NULL, NULL, ?, ?)`,
			reminderID.String(),
			workspaceID.String(),
			todoID.String(),
			remindAtMs,
			string(reminder.StatusPending),
			nowMs,
			nowMs,
		)
		if err != nil {
			return fault.Wrap(err, "insert pending reminder")
		}
		return nil
	}
	if err != nil {
		return fault.Wrap(err, "find reminder occurrence")
	}
	if status.String != string(reminder.StatusCanceled) {
		return nil
	}
	_, err = tx.ExecContext(
		ctx,
		`UPDATE todo_reminders
		 SET status = ?, fired_at_ms = NULL, outbox_event_id = NULL, updated_at_ms = ?
		 WHERE id = ?`,
		string(reminder.StatusPending),
		nowMs,
		id.String,
	)
	if err != nil {
		return fault.Wrap(err, "rearm canceled reminder")
	}
	return nil
}

func syncTodoReminderTx(ctx context.Context, tx *sql.Tx, ids platform.Generator, item todo.Todo, now time.Time) error {
	nowMs := platform.UnixMillis(platform.NormalizeTime(now))
	active := item.DeletedAt == nil && item.RemindAt != nil && !item.Status.IsClosed()
	if !active {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE todo_reminders
			 SET status = ?, updated_at_ms = ?
			 WHERE workspace_id = ? AND todo_id = ? AND status = ?`,
			string(reminder.StatusCanceled),
			nowMs,
			item.WorkspaceID.String(),
			item.ID.String(),
			string(reminder.StatusPending),
		); err != nil {
			return fault.Wrap(err, "cancel Todo reminder projection")
		}
		return nil
	}

	remindAtMs := platform.UnixMillis(*item.RemindAt)
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE todo_reminders
		 SET status = ?, updated_at_ms = ?
		 WHERE workspace_id = ? AND todo_id = ? AND status = ? AND remind_at_ms <> ?`,
		string(reminder.StatusCanceled),
		nowMs,
		item.WorkspaceID.String(),
		item.ID.String(),
		string(reminder.StatusPending),
		remindAtMs,
	); err != nil {
		return fault.Wrap(err, "cancel superseded Todo reminder")
	}
	return ensureReminderOccurrenceTx(ctx, tx, ids, item.WorkspaceID, item.ID, remindAtMs, nowMs)
}
