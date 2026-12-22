package sqlite

import (
	"context"
	"database/sql"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

// ListActivities returns bounded activity records for an active Todo in one read snapshot.
func (s *TodoStore) ListActivities(
	ctx context.Context,
	workspaceID, todoID platform.ID,
	limit int,
) ([]todo.Activity, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !todoID.Valid() {
		return nil, platform.NewValidation("todo_id", "invalid", "workspace and Todo IDs must be canonical ULIDs")
	}
	if limit < 1 || limit > todo.MaxActivityListLimit {
		return nil, platform.NewValidation("limit", "out_of_range", "limit must be between 1 and 200")
	}

	var activities []todo.Activity
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		if _, err := loadTodo(ctx, tx, workspaceID, todoID, false); err != nil {
			return err
		}
		rows, err := tx.QueryContext(
			ctx,
			`SELECT id, workspace_id, todo_id, kind, actor_type, actor_id, body, data, created_at_ms
			 FROM todo_activities
			 WHERE workspace_id = ? AND todo_id = ?
			 ORDER BY created_at_ms DESC, id DESC
			 LIMIT ?`,
			workspaceID.String(),
			todoID.String(),
			limit,
		)
		if err != nil {
			return fault.Wrap(err, "query Todo activities")
		}
		defer rows.Close()

		loaded := make([]todo.Activity, 0, limit)
		for rows.Next() {
			activity, err := scanActivity(rows)
			if err != nil {
				return fault.Wrap(err, "scan Todo activity")
			}
			loaded = append(loaded, activity)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate Todo activities")
		}
		activities = loaded
		return nil
	})
	if err != nil {
		return nil, err
	}
	return activities, nil
}
