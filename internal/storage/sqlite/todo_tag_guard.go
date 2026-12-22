package sqlite

import (
	"context"
	"database/sql"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
)

// MissingTagKeys returns normalized keys that do not exist in the workspace.
func (s *TodoStore) MissingTagKeys(ctx context.Context, workspaceID platform.ID, keys []string) ([]string, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if len(keys) == 0 {
		return []string{}, nil
	}
	var missing []string
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		existing := make(map[string]struct{}, len(keys))
		for _, key := range keys {
			if key == "" {
				return platform.NewValidation("tag", "invalid", "tag keys cannot be empty")
			}
			var count int
			if err := tx.QueryRowContext(
				ctx,
				`SELECT count(*) FROM tags WHERE workspace_id = ? AND normalized_key = ?`,
				workspaceID.String(),
				key,
			).Scan(&count); err != nil {
				return fault.Wrap(err, "check existing tag key")
			}
			if count > 0 {
				existing[key] = struct{}{}
			}
		}
		seen := make(map[string]struct{}, len(keys))
		result := make([]string, 0)
		for _, key := range keys {
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if _, ok := existing[key]; !ok {
				result = append(result, key)
			}
		}
		missing = result
		return nil
	})
	if err != nil {
		return nil, err
	}
	return missing, nil
}
