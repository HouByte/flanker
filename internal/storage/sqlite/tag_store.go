package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"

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

// List returns all workspace tags in deterministic normalized-key order.
func (s *TagStore) List(ctx context.Context, workspaceID platform.ID) ([]todo.Tag, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	var tags []todo.Tag
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT id, workspace_id, name, normalized_key, created_at_ms, updated_at_ms
			 FROM tags WHERE workspace_id = ?
			 ORDER BY normalized_key, id`,
			workspaceID.String(),
		)
		if err != nil {
			return fault.Wrap(err, "query tags")
		}
		defer rows.Close()

		loaded := []todo.Tag{}
		for rows.Next() {
			tag, err := scanTag(rows)
			if err != nil {
				return fault.Wrap(err, "scan tag")
			}
			loaded = append(loaded, tag)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate tags")
		}
		tags = loaded
		return nil
	})
	if err != nil {
		return nil, err
	}
	return tags, nil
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
	if params.Name == "" || params.NormalizedKey == "" {
		return todo.Tag{}, platform.NewValidation("tag", "invalid", "tag name and normalized key are required")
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

		if _, err := tx.ExecContext(
			ctx,
			`UPDATE tags SET name = ?, normalized_key = ?, updated_at_ms = ?
			 WHERE workspace_id = ? AND id = ?`,
			params.Name,
			params.NormalizedKey,
			platform.UnixMillis(params.Now),
			params.WorkspaceID.String(),
			params.TagID.String(),
		); err != nil {
			return fault.Wrap(err, "rename tag")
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
	if params.MergeEventFactory == nil {
		return todo.MergeResult{}, platform.NewValidation("event", "required", "tag merge requires an outbox event")
	}

	var result todo.MergeResult
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		target, err := resolveMergeTargetTx(ctx, tx, params)
		if err != nil {
			return err
		}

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
			if sourceID == target.ID {
				return platform.NewValidation("source_ids", "target_conflict", "target tag cannot be a source tag")
			}
			sourceIDs = append(sourceIDs, sourceID)
		}
		sort.Slice(sourceIDs, func(i, j int) bool { return sourceIDs[i] < sourceIDs[j] })

		affectedSet := make(map[platform.ID]struct{})
		for _, sourceID := range sourceIDs {
			if _, err := loadTagByIDTx(ctx, tx, params.WorkspaceID, sourceID); err != nil {
				return err
			}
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
			if _, err := tx.ExecContext(
				ctx,
				`DELETE FROM tags WHERE workspace_id = ? AND id = ?`,
				params.WorkspaceID.String(),
				sourceID.String(),
			); err != nil {
				return fault.Wrap(err, "delete source tag")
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

		if params.MergeEventFactory != nil {
			event, err := params.MergeEventFactory(target, affectedTodoIDs)
			if err != nil {
				return err
			}
			if _, err := insertOutboxTx(ctx, tx, event); err != nil {
				return err
			}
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
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM tags WHERE workspace_id = ? AND id = ?`,
			params.WorkspaceID.String(),
			params.TagID.String(),
		); err != nil {
			return fault.Wrap(err, "delete tag")
		}
		for _, todoID := range affected {
			if err := refreshTodoFTSTx(ctx, tx, params.WorkspaceID, todoID); err != nil {
				return err
			}
		}
		if params.EventFactory != nil {
			event, err := params.EventFactory(tag, affected)
			if err != nil {
				return err
			}
			if _, err := insertOutboxTx(ctx, tx, event); err != nil {
				return err
			}
		}
		return nil
	})
}

// ReplaceTodoTags atomically replaces a Todo's tag associations with revision locking.
func (s *TagStore) ReplaceTodoTags(ctx context.Context, params todo.ReplaceTodoTagsParams) (todo.Todo, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, platform.NewValidation("tag_store", "unconfigured", "database is required")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return todo.Todo{}, platform.NewValidation("now", "required", "write timestamp is required")
	}
	if !params.WorkspaceID.Valid() || !params.TodoID.Valid() {
		return todo.Todo{}, platform.NewValidation("todo", "invalid", "workspace and Todo IDs must be canonical ULIDs")
	}
	if params.Todo.ID != params.TodoID || params.Todo.WorkspaceID != params.WorkspaceID {
		return todo.Todo{}, platform.NewValidation("todo", "invalid", "Todo identifiers must match the tag replacement request")
	}
	if err := todo.ValidateTodo(params.Todo); err != nil {
		return todo.Todo{}, err
	}
	if err := validateActivityForTodo(params.Activity, params.WorkspaceID, params.TodoID); err != nil {
		return todo.Todo{}, err
	}
	if err := params.Event.Validate(); err != nil {
		return todo.Todo{}, fault.Wrap(err, "validate Todo tag event")
	}

	var saved todo.Todo
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadTodo(ctx, tx, params.WorkspaceID, params.TodoID, false)
		if err != nil {
			return err
		}
		if existing.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		if params.Todo.Revision != existing.Revision.Next() {
			return platform.NewValidation("revision", "invalid", "revision must increment by exactly one")
		}
		tagIDs, err := normalizeAndVerifyTagIDsTx(ctx, tx, params.WorkspaceID, params.TagIDs)
		if err != nil {
			return err
		}
		if err := replaceTodoTagsTx(ctx, tx, params.WorkspaceID, params.TodoID, tagIDs, params.Now); err != nil {
			return err
		}
		if err := updateTodoTx(ctx, tx, todo.SaveParams{
			WorkspaceID:      params.WorkspaceID,
			ExpectedRevision: params.ExpectedRevision,
			Todo:             params.Todo,
			Now:              params.Now,
		}); err != nil {
			return err
		}
		if err := insertActivityTx(ctx, tx, params.Activity); err != nil {
			return err
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		if err := refreshTodoFTSTx(ctx, tx, params.WorkspaceID, params.TodoID); err != nil {
			return err
		}
		loaded, err := loadTodo(ctx, tx, params.WorkspaceID, params.TodoID, false)
		if err != nil {
			return err
		}
		tags, err := loadTodoTags(ctx, tx, params.WorkspaceID, params.TodoID)
		if err != nil {
			return err
		}
		loaded.Tags = tags
		saved = loaded
		return nil
	})
	if err != nil {
		return todo.Todo{}, err
	}
	return saved, nil
}

func loadTagByIDTx(ctx context.Context, tx *sql.Tx, workspaceID, tagID platform.ID) (todo.Tag, error) {
	tag, err := scanTag(tx.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, name, normalized_key, created_at_ms, updated_at_ms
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

func resolveMergeTargetTx(ctx context.Context, tx *sql.Tx, params todo.MergeTagParams) (todo.Tag, error) {
	if params.TargetID != nil {
		return loadTagByIDTx(ctx, tx, params.WorkspaceID, *params.TargetID)
	}
	if params.TargetName == nil || params.TargetNormalizedKey == nil || *params.TargetName == "" || *params.TargetNormalizedKey == "" {
		return todo.Tag{}, platform.NewValidation("target", "required", "target tag ID or normalized name is required")
	}
	target, err := findTagByKeyTx(ctx, tx, params.WorkspaceID, *params.TargetNormalizedKey)
	if err == nil {
		return target, nil
	}
	if !errors.Is(err, platform.ErrNotFound) {
		return todo.Tag{}, err
	}
	if !params.TargetCandidateID.Valid() {
		return todo.Tag{}, platform.NewValidation("target", "invalid", "new target tag requires a candidate ID")
	}
	if params.TargetCreatedEvent == nil {
		return todo.Tag{}, platform.NewValidation("target", "event_required", "new target tag requires an outbox event")
	}
	target = todo.Tag{
		ID:            params.TargetCandidateID,
		WorkspaceID:   params.WorkspaceID,
		Name:          *params.TargetName,
		NormalizedKey: *params.TargetNormalizedKey,
		CreatedAt:     params.Now,
		UpdatedAt:     params.Now,
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO tags (id, workspace_id, name, normalized_key, created_at_ms, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		target.ID.String(),
		params.WorkspaceID.String(),
		target.Name,
		target.NormalizedKey,
		platform.UnixMillis(params.Now),
		platform.UnixMillis(params.Now),
	); err != nil {
		return todo.Tag{}, fault.Wrap(err, "create merge target tag")
	}
	if _, err := insertOutboxTx(ctx, tx, *params.TargetCreatedEvent); err != nil {
		return todo.Tag{}, err
	}
	return target, nil
}
