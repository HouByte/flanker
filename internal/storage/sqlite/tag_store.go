package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

// TagStore implements workspace-scoped tag persistence.
type TagStore struct {
	db *DB
}

// NewTagStore creates a tag repository over db.
func NewTagStore(db *DB) *TagStore {
	return &TagStore{db: db}
}

// Ensure idempotently creates normalized tags in one workspace.
func (s *TagStore) Ensure(ctx context.Context, params todo.EnsureTagsParams) ([]todo.Tag, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return nil, platform.NewValidation("now", "required", "write timestamp is required")
	}
	if len(params.Specs) == 0 {
		return []todo.Tag{}, nil
	}

	var result []todo.Tag
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		tags, err := resolveTagSpecsTx(ctx, tx, params.WorkspaceID, params.Specs, params.Now, true)
		if err != nil {
			return err
		}
		result = tags
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// List returns all workspace tags in user-defined display order.
func (s *TagStore) List(ctx context.Context, workspaceID platform.ID) ([]todo.Tag, error) {
	collection, err := s.ListCollection(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return collection.Items, nil
}

// ListCollection returns all workspace tags and the current ordering revision.
func (s *TagStore) ListCollection(ctx context.Context, workspaceID platform.ID) (todo.TagCollection, error) {
	if s == nil || s.db == nil {
		return todo.TagCollection{}, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return todo.TagCollection{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	var collection todo.TagCollection
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := listTagCollectionTx(ctx, tx, workspaceID)
		if err != nil {
			return err
		}
		collection = loaded
		return nil
	})
	if err != nil {
		return todo.TagCollection{}, err
	}
	return collection, nil
}

// Reorder persists an explicit workspace tag order with optimistic locking.
func (s *TagStore) Reorder(ctx context.Context, params todo.TagOrderParams) (todo.TagCollection, error) {
	if s == nil || s.db == nil {
		return todo.TagCollection{}, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() {
		return todo.TagCollection{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if !params.ExpectedRevision.Valid() {
		return todo.TagCollection{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return todo.TagCollection{}, platform.NewValidation("now", "required", "write timestamp is required")
	}
	var result todo.TagCollection
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		current, err := listTagCollectionTx(ctx, tx, params.WorkspaceID)
		if err != nil {
			return err
		}
		if current.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, current.Revision)
		}
		if len(params.TagIDs) != len(current.Items) {
			return platform.NewValidation("tag_ids", "incomplete", "tag_ids must include every workspace tag exactly once")
		}
		known := make(map[platform.ID]struct{}, len(current.Items))
		for _, tag := range current.Items {
			known[tag.ID] = struct{}{}
		}
		seen := make(map[platform.ID]struct{}, len(params.TagIDs))
		for _, id := range params.TagIDs {
			if _, ok := known[id]; !ok {
				return platform.NewValidation("tag_ids", "unknown", "tag_ids contains a tag outside the workspace")
			}
			if _, duplicated := seen[id]; duplicated {
				return platform.NewValidation("tag_ids", "duplicate", "each tag may appear only once")
			}
			seen[id] = struct{}{}
		}
		for position, id := range params.TagIDs {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE tags SET sort_order = ? WHERE workspace_id = ? AND id = ?`,
				position,
				params.WorkspaceID.String(),
				id.String(),
			); err != nil {
				return fault.Wrap(err, "update tag sort order")
			}
		}
		revision, err := bumpTagOrderRevisionTx(ctx, tx, params.WorkspaceID, params.Now)
		if err != nil {
			return err
		}
		if revision != params.ExpectedRevision.Next() {
			return platform.NewValidation("tag_order", "revision_mismatch", "tag order revision did not advance as expected")
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		updated, err := listTagCollectionTx(ctx, tx, params.WorkspaceID)
		if err != nil {
			return err
		}
		result = updated
		return nil
	})
	if err != nil {
		return todo.TagCollection{}, err
	}
	return result, nil
}

// ListForTodo returns tags for one active Todo in the workspace.
func (s *TagStore) ListForTodo(ctx context.Context, workspaceID, todoID platform.ID) ([]todo.Tag, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !todoID.Valid() {
		return nil, platform.NewValidation("todo_id", "invalid", "workspace and Todo IDs must be canonical ULIDs")
	}
	var tags []todo.Tag
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := loadActiveTodoWithTags(ctx, tx, workspaceID, todoID)
		if err != nil {
			return err
		}
		tags = loaded.Tags
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tags, nil
}

// Rename changes a tag's display name and refreshes affected Todo FTS rows.
func (s *TagStore) Rename(ctx context.Context, params todo.RenameTagParams) (todo.Tag, error) {
	if s == nil || s.db == nil {
		return todo.Tag{}, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() || !params.TagID.Valid() {
		return todo.Tag{}, platform.NewValidation("tag", "invalid", "workspace and tag IDs must be canonical ULIDs")
	}
	if !params.ExpectedRevision.Valid() {
		return todo.Tag{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if params.Name == "" || params.NormalizedKey == "" {
		return todo.Tag{}, platform.NewValidation("tag", "invalid", "tag name and normalized key are required")
	}
	if params.CategoryKey != "" && params.CategoryName == "" {
		return todo.Tag{}, platform.NewValidation("tag", "invalid", "category name and key must be paired")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return todo.Tag{}, platform.NewValidation("now", "required", "write timestamp is required")
	}
	if params.EventFactory == nil {
		return todo.Tag{}, platform.NewValidation("event", "required", "tag rename requires an outbox event factory")
	}

	var result todo.Tag
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadTagByIDTx(ctx, tx, params.WorkspaceID, params.TagID)
		if err != nil {
			return err
		}
		if existing.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		if existing.Name == params.Name && existing.NormalizedKey == params.NormalizedKey {
			result = existing
			return nil
		}
		var conflictCount int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM tags
			 WHERE workspace_id = ? AND normalized_key = ? AND id <> ?`,
			params.WorkspaceID.String(),
			params.NormalizedKey,
			params.TagID.String(),
		).Scan(&conflictCount); err != nil {
			return fault.Wrap(err, "check tag name conflict")
		}
		if conflictCount > 0 {
			return platform.NewConflict("tag_name_conflict", "another tag already uses that normalized name")
		}

		color := existing.Color
		if params.CategoryKey != "" && params.CategoryKey != existing.CategoryKey {
			groupColor, err := categoryColorTx(ctx, tx, params.WorkspaceID, params.CategoryKey)
			if err != nil {
				return err
			}
			if groupColor != "" {
				color = groupColor
			}
		}
		update, err := tx.ExecContext(
			ctx,
			`UPDATE tags
			 SET name = ?, normalized_key = ?, category_name = ?, category_key = ?, color = ?,
			     revision = revision + 1, updated_at_ms = ?
			 WHERE workspace_id = ? AND id = ? AND revision = ?`,
			params.Name,
			params.NormalizedKey,
			nullableTagText(params.CategoryName),
			nullableTagText(params.CategoryKey),
			color,
			platform.UnixMillis(params.Now),
			params.WorkspaceID.String(),
			params.TagID.String(),
			existing.Revision,
		)
		if err != nil {
			return fault.Wrap(err, "rename tag")
		}
		if updated, err := update.RowsAffected(); err != nil {
			return fault.Wrap(err, "read renamed tag count")
		} else if updated != 1 {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}

		affected, err := activeTodoIDsForTag(ctx, tx, params.WorkspaceID, params.TagID)
		if err != nil {
			return err
		}
		for _, todoID := range affected {
			if err := refreshTodoFTSTx(ctx, tx, params.WorkspaceID, todoID); err != nil {
				return err
			}
		}
		existing.Name = params.Name
		existing.NormalizedKey = params.NormalizedKey
		existing.CategoryName = params.CategoryName
		existing.CategoryKey = params.CategoryKey
		existing.Color = color
		existing.Revision = existing.Revision.Next()
		existing.UpdatedAt = params.Now
		event, err := params.EventFactory(existing, affected)
		if err != nil {
			return err
		}
		if _, err := insertOutboxTx(ctx, tx, event); err != nil {
			return err
		}
		result = existing
		return nil
	})
	if err != nil {
		return todo.Tag{}, err
	}
	return result, nil
}

// SetColor updates one tag or every tag that shares its category prefix.
func (s *TagStore) SetColor(ctx context.Context, params todo.SetTagColorParams) (todo.Tag, error) {
	if s == nil || s.db == nil {
		return todo.Tag{}, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() || !params.TagID.Valid() {
		return todo.Tag{}, platform.NewValidation("tag", "invalid", "workspace and tag IDs must be canonical ULIDs")
	}
	if !params.ExpectedRevision.Valid() {
		return todo.Tag{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if params.Color == "" {
		return todo.Tag{}, platform.NewValidation("color", "required", "tag color is required")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return todo.Tag{}, platform.NewValidation("now", "required", "write timestamp is required")
	}
	if params.EventFactory == nil {
		return todo.Tag{}, platform.NewValidation("event", "required", "tag color update requires an outbox event factory")
	}

	var result todo.Tag
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadTagByIDTx(ctx, tx, params.WorkspaceID, params.TagID)
		if err != nil {
			return err
		}
		if existing.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		if existing.Color == params.Color {
			result = existing
			return nil
		}
		if existing.CategoryKey != "" {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE tags SET color = ?, revision = revision + 1, updated_at_ms = ?
				 WHERE workspace_id = ? AND category_key = ?`,
				params.Color,
				platform.UnixMillis(params.Now),
				params.WorkspaceID.String(),
				existing.CategoryKey,
			); err != nil {
				return fault.Wrap(err, "update category tag colors")
			}
		} else {
			updated, err := tx.ExecContext(
				ctx,
				`UPDATE tags SET color = ?, revision = revision + 1, updated_at_ms = ?
				 WHERE workspace_id = ? AND id = ? AND revision = ?`,
				params.Color,
				platform.UnixMillis(params.Now),
				params.WorkspaceID.String(),
				params.TagID.String(),
				existing.Revision,
			)
			if err != nil {
				return fault.Wrap(err, "update tag color")
			}
			if affected, err := updated.RowsAffected(); err != nil {
				return fault.Wrap(err, "read tag color update count")
			} else if affected != 1 {
				return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
			}
		}
		affected, err := activeTodoIDsForTag(ctx, tx, params.WorkspaceID, params.TagID)
		if err != nil {
			return err
		}
		existing.Color = params.Color
		existing.Revision = existing.Revision.Next()
		existing.UpdatedAt = params.Now
		event, err := params.EventFactory(existing, affected)
		if err != nil {
			return err
		}
		if _, err := insertOutboxTx(ctx, tx, event); err != nil {
			return err
		}
		result = existing
		return nil
	})
	if err != nil {
		return todo.Tag{}, err
	}
	return result, nil
}

// Merge moves source tag associations into a target tag and removes source tags.
func (s *TagStore) Merge(ctx context.Context, params todo.MergeTagParams) (todo.MergeResult, error) {
	if s == nil || s.db == nil {
		return todo.MergeResult{}, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() {
		return todo.MergeResult{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return todo.MergeResult{}, platform.NewValidation("now", "required", "write timestamp is required")
	}
	if len(params.SourceIDs) == 0 {
		return todo.MergeResult{}, platform.NewValidation("source_ids", "required", "at least one source tag is required")
	}
	if params.TargetID != nil && params.TargetExpectedRevision == nil {
		return todo.MergeResult{}, platform.NewValidation("target_revision", "required", "target revision is required when target_id is provided")
	}
	if params.TargetExpectedRevision != nil && !params.TargetExpectedRevision.Valid() {
		return todo.MergeResult{}, platform.NewValidation("target_revision", "invalid", "target revision must be at least 1")
	}
	if params.MergeEventFactory == nil {
		return todo.MergeResult{}, platform.NewValidation("event", "required", "tag merge requires an outbox event")
	}

	var result todo.MergeResult
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		sourceIDs := make([]platform.ID, 0, len(params.SourceIDs))
		seenSources := make(map[platform.ID]struct{}, len(params.SourceIDs))
		for _, raw := range params.SourceIDs {
			sourceID, err := platform.ParseID(string(raw))
			if err != nil {
				return platform.NewValidation("source_ids", "invalid", "source tag IDs must be canonical ULIDs")
			}
			if _, exists := seenSources[sourceID]; exists {
				continue
			}
			seenSources[sourceID] = struct{}{}
			sourceIDs = append(sourceIDs, sourceID)
		}
		sort.Slice(sourceIDs, func(i, j int) bool { return sourceIDs[i] < sourceIDs[j] })
		if len(params.SourceExpectedRevisions) != len(sourceIDs) {
			return platform.NewValidation("source_revisions", "required", "expected revisions are required for every source tag")
		}

		target, targetCreated, err := resolveMergeTargetTx(ctx, tx, params)
		if err != nil {
			return err
		}
		if params.TargetExpectedRevision != nil && target.Revision != *params.TargetExpectedRevision {
			return platform.NewRevisionConflict(*params.TargetExpectedRevision, target.Revision)
		}

		for _, sourceID := range sourceIDs {
			if sourceID == target.ID {
				return platform.NewValidation("source_ids", "target_conflict", "target tag cannot be a source tag")
			}
			expected, ok := params.SourceExpectedRevisions[sourceID]
			if !ok || !expected.Valid() {
				return platform.NewValidation("source_revisions", "required", "expected revisions are required for every source tag")
			}
			source, err := loadTagByIDTx(ctx, tx, params.WorkspaceID, sourceID)
			if err != nil {
				return err
			}
			if source.Revision != expected {
				return platform.NewRevisionConflict(expected, source.Revision)
			}
		}

		if !targetCreated {
			expectedTarget := target.Revision
			update, err := tx.ExecContext(
				ctx,
				`UPDATE tags SET revision = revision + 1, updated_at_ms = ?
				 WHERE workspace_id = ? AND id = ? AND revision = ?`,
				platform.UnixMillis(params.Now),
				params.WorkspaceID.String(),
				target.ID.String(),
				expectedTarget,
			)
			if err != nil {
				return fault.Wrap(err, "advance merge target revision")
			}
			if updated, err := update.RowsAffected(); err != nil {
				return fault.Wrap(err, "read merge target revision count")
			} else if updated != 1 {
				return platform.NewRevisionConflict(expectedTarget, expectedTarget)
			}
			target.Revision = target.Revision.Next()
			target.UpdatedAt = params.Now
		}

		affectedSet := make(map[platform.ID]struct{})
		for _, sourceID := range sourceIDs {
			affected, err := activeTodoIDsForTag(ctx, tx, params.WorkspaceID, sourceID)
			if err != nil {
				return err
			}
			for _, todoID := range affected {
				affectedSet[todoID] = struct{}{}
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT OR IGNORE INTO todo_tags (workspace_id, todo_id, tag_id, created_at_ms)
				 SELECT workspace_id, todo_id, ?, created_at_ms
				 FROM todo_tags
				 WHERE workspace_id = ? AND tag_id = ?`,
				target.ID.String(),
				params.WorkspaceID.String(),
				sourceID.String(),
			); err != nil {
				return fault.Wrap(err, "copy tag associations")
			}
			if _, err := tx.ExecContext(
				ctx,
				`DELETE FROM todo_tags WHERE workspace_id = ? AND tag_id = ?`,
				params.WorkspaceID.String(),
				sourceID.String(),
			); err != nil {
				return fault.Wrap(err, "delete source tag associations")
			}
			expected := params.SourceExpectedRevisions[sourceID]
			deleted, err := tx.ExecContext(
				ctx,
				`DELETE FROM tags WHERE workspace_id = ? AND id = ? AND revision = ?`,
				params.WorkspaceID.String(),
				sourceID.String(),
				expected,
			)
			if err != nil {
				return fault.Wrap(err, "delete source tag")
			}
			if affectedRows, err := deleted.RowsAffected(); err != nil {
				return fault.Wrap(err, "read deleted source tag count")
			} else if affectedRows != 1 {
				return platform.NewRevisionConflict(expected, expected)
			}
		}

		affectedTodoIDs := make([]platform.ID, 0, len(affectedSet))
		for todoID := range affectedSet {
			affectedTodoIDs = append(affectedTodoIDs, todoID)
		}
		sort.Slice(affectedTodoIDs, func(i, j int) bool { return affectedTodoIDs[i] < affectedTodoIDs[j] })
		for _, todoID := range affectedTodoIDs {
			if err := refreshTodoFTSTx(ctx, tx, params.WorkspaceID, todoID); err != nil {
				return err
			}
		}

		event, err := params.MergeEventFactory(target, affectedTodoIDs)
		if err != nil {
			return err
		}
		if _, err := insertOutboxTx(ctx, tx, event); err != nil {
			return err
		}
		if _, err := bumpTagOrderRevisionTx(ctx, tx, params.WorkspaceID, params.Now); err != nil {
			return err
		}
		result = todo.MergeResult{Target: target, MergedSourceIDs: sourceIDs, AffectedTodoIDs: affectedTodoIDs}
		return nil
	})
	if err != nil {
		return todo.MergeResult{}, err
	}
	return result, nil
}

// Delete removes a tag and its associations while keeping affected Todos.
func (s *TagStore) Delete(ctx context.Context, params todo.DeleteTagParams) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() || !params.TagID.Valid() {
		return platform.NewValidation("tag", "invalid", "workspace and tag IDs must be canonical ULIDs")
	}
	if !params.ExpectedRevision.Valid() {
		return platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if params.EventFactory == nil {
		return platform.NewValidation("event", "required", "tag deletion requires an outbox event")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return platform.NewValidation("now", "required", "write timestamp is required")
	}

	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		tag, err := loadTagByIDTx(ctx, tx, params.WorkspaceID, params.TagID)
		if err != nil {
			return err
		}
		if tag.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, tag.Revision)
		}
		affected, err := activeTodoIDsForTag(ctx, tx, params.WorkspaceID, params.TagID)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM todo_tags WHERE workspace_id = ? AND tag_id = ?`,
			params.WorkspaceID.String(),
			params.TagID.String(),
		); err != nil {
			return fault.Wrap(err, "delete tag associations")
		}
		deleted, err := tx.ExecContext(
			ctx,
			`DELETE FROM tags WHERE workspace_id = ? AND id = ? AND revision = ?`,
			params.WorkspaceID.String(),
			params.TagID.String(),
			params.ExpectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "delete tag")
		}
		if affectedRows, err := deleted.RowsAffected(); err != nil {
			return fault.Wrap(err, "read deleted tag count")
		} else if affectedRows != 1 {
			return platform.NewRevisionConflict(params.ExpectedRevision, tag.Revision)
		}
		for _, todoID := range affected {
			if err := refreshTodoFTSTx(ctx, tx, params.WorkspaceID, todoID); err != nil {
				return err
			}
		}
		event, err := params.EventFactory(tag, affected)
		if err != nil {
			return err
		}
		if _, err := insertOutboxTx(ctx, tx, event); err != nil {
			return err
		}
		if _, err := bumpTagOrderRevisionTx(ctx, tx, params.WorkspaceID, params.Now); err != nil {
			return err
		}
		return nil
	})
}

func loadTagByIDTx(ctx context.Context, tx *sql.Tx, workspaceID, tagID platform.ID) (todo.Tag, error) {
	tag, err := scanTag(tx.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, name, normalized_key, category_name, category_key, color, revision, created_at_ms, updated_at_ms
		 FROM tags WHERE workspace_id = ? AND id = ?`,
		workspaceID.String(),
		tagID.String(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return todo.Tag{}, fmt.Errorf("tag: %w", platform.ErrNotFound)
	}
	if err != nil {
		return todo.Tag{}, fault.Wrap(err, "load tag")
	}
	return tag, nil
}

func resolveMergeTargetTx(ctx context.Context, tx *sql.Tx, params todo.MergeTagParams) (todo.Tag, bool, error) {
	if params.TargetID != nil {
		target, err := loadTagByIDTx(ctx, tx, params.WorkspaceID, *params.TargetID)
		return target, false, err
	}
	if params.TargetName == nil || params.TargetNormalizedKey == nil || *params.TargetName == "" || *params.TargetNormalizedKey == "" {
		return todo.Tag{}, false, platform.NewValidation("target", "required", "target tag ID or normalized name is required")
	}
	target, err := findTagByKeyTx(ctx, tx, params.WorkspaceID, *params.TargetNormalizedKey)
	if err == nil {
		return target, false, nil
	}
	if !errors.Is(err, platform.ErrNotFound) {
		return todo.Tag{}, false, err
	}
	if !params.TargetCandidateID.Valid() {
		return todo.Tag{}, false, platform.NewValidation("target", "invalid", "new target tag requires a candidate ID")
	}
	if params.TargetCreatedEvent == nil {
		return todo.Tag{}, false, platform.NewValidation("target", "event_required", "new target tag requires an outbox event")
	}
	targetColor := params.TargetColor
	if params.TargetCategoryKey != "" {
		groupColor, err := categoryColorTx(ctx, tx, params.WorkspaceID, params.TargetCategoryKey)
		if err != nil {
			return todo.Tag{}, false, err
		}
		if groupColor != "" {
			targetColor = groupColor
		}
	}
	if targetColor == "" {
		targetColor = todo.TagColorPalette[0]
	}
	target = todo.Tag{
		ID:            params.TargetCandidateID,
		WorkspaceID:   params.WorkspaceID,
		Name:          *params.TargetName,
		NormalizedKey: *params.TargetNormalizedKey,
		CategoryName:  params.TargetCategoryName,
		CategoryKey:   params.TargetCategoryKey,
		Color:         targetColor,
		Revision:      platform.InitialRevision,
		CreatedAt:     params.Now,
		UpdatedAt:     params.Now,
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO tags (id, workspace_id, name, normalized_key, category_name, category_key, color,
		                   revision, created_at_ms, updated_at_ms, sort_order)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM tags WHERE workspace_id = ?))`,
		target.ID.String(),
		params.WorkspaceID.String(),
		target.Name,
		target.NormalizedKey,
		nullableTagText(target.CategoryName),
		nullableTagText(target.CategoryKey),
		target.Color,
		target.Revision,
		platform.UnixMillis(params.Now),
		platform.UnixMillis(params.Now),
		params.WorkspaceID.String(),
	); err != nil {
		return todo.Tag{}, false, fault.Wrap(err, "create merge target tag")
	}
	if _, err := insertOutboxTx(ctx, tx, *params.TargetCreatedEvent); err != nil {
		return todo.Tag{}, false, err
	}
	return target, true, nil
}

func listTagCollectionTx(ctx context.Context, q Queryer, workspaceID platform.ID) (todo.TagCollection, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT id, workspace_id, name, normalized_key, category_name, category_key, color, revision, created_at_ms, updated_at_ms
		 FROM tags WHERE workspace_id = ?
		 ORDER BY sort_order, name COLLATE NOCASE, name, id`,
		workspaceID.String(),
	)
	if err != nil {
		return todo.TagCollection{}, fault.Wrap(err, "query tags")
	}
	defer rows.Close()

	loaded := []todo.Tag{}
	for rows.Next() {
		tag, err := scanTag(rows)
		if err != nil {
			return todo.TagCollection{}, fault.Wrap(err, "scan tag")
		}
		loaded = append(loaded, tag)
	}
	if err := rows.Err(); err != nil {
		return todo.TagCollection{}, fault.Wrap(err, "iterate tags")
	}
	revision, err := tagOrderRevisionTx(ctx, q, workspaceID)
	if err != nil {
		return todo.TagCollection{}, err
	}
	return todo.TagCollection{Items: loaded, Revision: revision}, nil
}

func tagOrderRevisionTx(ctx context.Context, q Queryer, workspaceID platform.ID) (platform.Revision, error) {
	var raw int64
	err := q.QueryRowContext(
		ctx,
		`SELECT revision FROM tag_order_state WHERE workspace_id = ?`,
		workspaceID.String(),
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.InitialRevision, nil
	}
	if err != nil {
		return 0, fault.Wrap(err, "load tag order revision")
	}
	revision := platform.Revision(raw)
	if !revision.Valid() {
		return 0, platform.NewValidation("tag_order", "invalid_revision", "stored tag order revision is invalid")
	}
	return revision, nil
}

func bumpTagOrderRevisionTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID, now time.Time) (platform.Revision, error) {
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO tag_order_state (workspace_id, revision, updated_at_ms)
		 VALUES (?, 2, ?)
		 ON CONFLICT(workspace_id) DO UPDATE SET
		   revision = tag_order_state.revision + 1,
		   updated_at_ms = excluded.updated_at_ms`,
		workspaceID.String(),
		platform.UnixMillis(now),
	); err != nil {
		return 0, fault.Wrap(err, "bump tag order revision")
	}
	return tagOrderRevisionTx(ctx, tx, workspaceID)
}

func nullableTagText(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func categoryColorTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID, categoryKey string) (string, error) {
	if categoryKey == "" {
		return "", nil
	}
	var color string
	err := tx.QueryRowContext(
		ctx,
		`SELECT color FROM tags
		 WHERE workspace_id = ? AND category_key = ?
		 ORDER BY created_at_ms, id LIMIT 1`,
		workspaceID.String(),
		categoryKey,
	).Scan(&color)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fault.Wrap(err, "load category tag color")
	}
	return color, nil
}
