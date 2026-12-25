package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

// ListStatusLabels returns all custom status labels, including archived records.
func (s *TodoStore) ListStatusLabels(ctx context.Context, workspaceID platform.ID) ([]todo.StatusLabel, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	var result []todo.StatusLabel
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT id, workspace_id, name, normalized_key, bucket, revision,
			        created_at_ms, updated_at_ms, archived_at_ms
			 FROM todo_statuses WHERE workspace_id = ?
			 ORDER BY bucket, created_at_ms, id`,
			workspaceID.String(),
		)
		if err != nil {
			return fault.Wrap(err, "query Todo status labels")
		}
		defer rows.Close()
		items := []todo.StatusLabel{}
		for rows.Next() {
			item, err := scanStatusLabel(rows)
			if err != nil {
				return fault.Wrap(err, "scan Todo status label")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate Todo status labels")
		}
		result = items
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetStatusLabel loads one custom status label from the workspace.
func (s *TodoStore) GetStatusLabel(ctx context.Context, workspaceID, statusLabelID platform.ID) (todo.StatusLabel, error) {
	if s == nil || s.db == nil {
		return todo.StatusLabel{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !statusLabelID.Valid() {
		return todo.StatusLabel{}, platform.NewValidation("status_label_id", "invalid", "workspace and status label IDs must be canonical ULIDs")
	}
	var result todo.StatusLabel
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		item, err := loadStatusLabelByID(ctx, tx, workspaceID, statusLabelID)
		if err != nil {
			return err
		}
		result = item
		return nil
	})
	if err != nil {
		return todo.StatusLabel{}, err
	}
	return result, nil
}

// CreateStatusLabel inserts one custom status label and its outbox event.
func (s *TodoStore) CreateStatusLabel(ctx context.Context, params todo.CreateStatusLabelParams) (todo.StatusLabel, error) {
	if s == nil || s.db == nil {
		return todo.StatusLabel{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if err := todo.ValidateStatusLabel(params.StatusLabel); err != nil {
		return todo.StatusLabel{}, err
	}
	if err := params.Event.Validate(); err != nil {
		return todo.StatusLabel{}, fault.Wrap(err, "validate status label creation event")
	}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		var conflict int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM todo_statuses WHERE workspace_id = ? AND normalized_key = ?`,
			params.StatusLabel.WorkspaceID.String(),
			params.StatusLabel.NormalizedKey,
		).Scan(&conflict); err != nil {
			return fault.Wrap(err, "check status label name conflict")
		}
		if conflict > 0 {
			return platform.NewConflict("status_label_conflict", "another status label already uses that name")
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO todo_statuses
			 (id, workspace_id, name, normalized_key, bucket, revision, created_at_ms, updated_at_ms, archived_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			params.StatusLabel.ID.String(),
			params.StatusLabel.WorkspaceID.String(),
			params.StatusLabel.Name,
			params.StatusLabel.NormalizedKey,
			string(params.StatusLabel.Bucket),
			params.StatusLabel.Revision,
			platform.UnixMillis(params.StatusLabel.CreatedAt),
			platform.UnixMillis(params.StatusLabel.UpdatedAt),
		); err != nil {
			return fault.Wrap(err, "insert Todo status label")
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return todo.StatusLabel{}, err
	}
	return params.StatusLabel, nil
}

// RenameStatusLabel updates one custom status label with optimistic locking.
func (s *TodoStore) RenameStatusLabel(ctx context.Context, params todo.RenameStatusLabelParams) (todo.StatusLabel, error) {
	if s == nil || s.db == nil {
		return todo.StatusLabel{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() || !params.StatusLabelID.Valid() {
		return todo.StatusLabel{}, platform.NewValidation("status_label_id", "invalid", "workspace and status label IDs must be canonical ULIDs")
	}
	if !params.ExpectedRevision.Valid() {
		return todo.StatusLabel{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if params.Name == "" || params.NormalizedKey == "" {
		return todo.StatusLabel{}, platform.NewValidation("name", "required", "status label name is required")
	}
	if err := params.Event.Validate(); err != nil {
		return todo.StatusLabel{}, fault.Wrap(err, "validate status label rename event")
	}
	var result todo.StatusLabel
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadStatusLabelByID(ctx, tx, params.WorkspaceID, params.StatusLabelID)
		if err != nil {
			return err
		}
		if existing.ArchivedAt != nil {
			return platform.NewValidation("status_label_id", "archived", "archived status labels cannot be renamed")
		}
		if existing.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		var conflict int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM todo_statuses
			 WHERE workspace_id = ? AND normalized_key = ? AND id <> ?`,
			params.WorkspaceID.String(),
			params.NormalizedKey,
			params.StatusLabelID.String(),
		).Scan(&conflict); err != nil {
			return fault.Wrap(err, "check status label name conflict")
		}
		if conflict > 0 {
			return platform.NewConflict("status_label_conflict", "another status label already uses that name")
		}
		updated, err := tx.ExecContext(
			ctx,
			`UPDATE todo_statuses
			 SET name = ?, normalized_key = ?, revision = revision + 1, updated_at_ms = ?
			 WHERE workspace_id = ? AND id = ? AND revision = ? AND archived_at_ms IS NULL`,
			params.Name,
			params.NormalizedKey,
			platform.UnixMillis(params.Now),
			params.WorkspaceID.String(),
			params.StatusLabelID.String(),
			params.ExpectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "rename Todo status label")
		}
		if affected, err := updated.RowsAffected(); err != nil {
			return fault.Wrap(err, "read renamed status label count")
		} else if affected != 1 {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		existing.Name = params.Name
		existing.NormalizedKey = params.NormalizedKey
		existing.Revision = existing.Revision.Next()
		existing.UpdatedAt = params.Now
		result = existing
		return nil
	})
	if err != nil {
		return todo.StatusLabel{}, err
	}
	return result, nil
}

// ArchiveStatusLabel tombstones a status label only when no Todo references it.
func (s *TodoStore) ArchiveStatusLabel(ctx context.Context, params todo.ArchiveStatusLabelParams) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() || !params.StatusLabelID.Valid() {
		return platform.NewValidation("status_label_id", "invalid", "workspace and status label IDs must be canonical ULIDs")
	}
	if !params.ExpectedRevision.Valid() {
		return platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if err := params.Event.Validate(); err != nil {
		return fault.Wrap(err, "validate status label archive event")
	}
	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadStatusLabelByID(ctx, tx, params.WorkspaceID, params.StatusLabelID)
		if err != nil {
			return err
		}
		if existing.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		if existing.ArchivedAt != nil {
			return nil
		}
		var usage int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM todos
			 WHERE workspace_id = ? AND status_label_id = ? AND deleted_at_ms IS NULL`,
			params.WorkspaceID.String(),
			params.StatusLabelID.String(),
		).Scan(&usage); err != nil {
			return fault.Wrap(err, "count status label usage")
		}
		if usage > 0 {
			return platform.NewConflict("status_label_in_use", fmt.Sprintf("status label is used by %d Todo(s)", usage))
		}
		updated, err := tx.ExecContext(
			ctx,
			`UPDATE todo_statuses
			 SET archived_at_ms = ?, revision = revision + 1, updated_at_ms = ?
			 WHERE workspace_id = ? AND id = ? AND revision = ? AND archived_at_ms IS NULL`,
			platform.UnixMillis(params.Now),
			platform.UnixMillis(params.Now),
			params.WorkspaceID.String(),
			params.StatusLabelID.String(),
			params.ExpectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "archive Todo status label")
		}
		if affected, err := updated.RowsAffected(); err != nil {
			return fault.Wrap(err, "read archived status label count")
		} else if affected != 1 {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		return nil
	})
}

var _ todo.StatusLabelRepository = (*TodoStore)(nil)
