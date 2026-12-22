package sqlite

import (
	"context"
	"database/sql"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
)

// LatestSequence returns the highest committed outbox row sequence in the workspace.
func (s *OutboxStore) LatestSequence(ctx context.Context, workspaceID platform.ID) (int64, error) {
	if s == nil || s.db == nil {
		return 0, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return 0, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	var latest sql.NullInt64
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(
			ctx,
			`SELECT max(rowid) FROM outbox_events WHERE workspace_id = ?`,
			workspaceID.String(),
		).Scan(&latest); err != nil {
			return fault.Wrap(err, "load latest outbox sequence")
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if !latest.Valid {
		return 0, nil
	}
	return latest.Int64, nil
}

// SequenceExists reports whether sequence identifies a committed outbox event in the workspace.
func (s *OutboxStore) SequenceExists(ctx context.Context, workspaceID platform.ID, sequence int64) (bool, error) {
	if s == nil || s.db == nil {
		return false, platform.NewValidation("outbox_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return false, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if sequence <= 0 {
		return false, platform.NewValidation("sequence", "invalid", "outbox sequence must be positive")
	}
	var count int
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND rowid = ?`,
			workspaceID.String(),
			sequence,
		).Scan(&count); err != nil {
			return fault.Wrap(err, "check outbox sequence membership")
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return count == 1, nil
}
