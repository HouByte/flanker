package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

// TodoStore implements Todo persistence, query, FTS, and transactional outbox writes.
type TodoStore struct {
	db  *DB
	ids platform.Generator
	// beforeAttachTags is an optional test seam for read-snapshot verification.
	beforeAttachTags func()
	// beforeDetailLinks is an optional test seam for detail read-snapshot verification.
	beforeDetailLinks func()
}

// NewTodoStore creates a Todo repository over db.
func NewTodoStore(db *DB, ids platform.Generator) *TodoStore {
	return &TodoStore{db: db, ids: ids}
}

// Create atomically inserts a Todo, its tags, initial activity, events, FTS, and reminder projection.
func (s *TodoStore) Create(ctx context.Context, params todo.CreateParams) (todo.Todo, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return todo.Todo{}, platform.NewValidation("now", "required", "write timestamp is required")
	}
	if !params.WorkspaceID.Valid() || params.Todo.WorkspaceID != params.WorkspaceID {
		return todo.Todo{}, platform.NewValidation("workspace_id", "invalid", "Todo and workspace identifiers must match")
	}
	if params.Todo.Revision != platform.InitialRevision {
		return todo.Todo{}, platform.NewValidation("revision", "invalid", "new Todos must start at revision 1")
	}
	if err := todo.ValidateTodo(params.Todo); err != nil {
		return todo.Todo{}, err
	}
	if err := validateActivityForTodo(params.Activity, params.WorkspaceID, params.Todo.ID); err != nil {
		return todo.Todo{}, err
	}
	if err := params.Event.Validate(); err != nil {
		return todo.Todo{}, fault.Wrap(err, "validate Todo creation event")
	}

	var created todo.Todo
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if err := validateOwnerTx(ctx, tx, params.WorkspaceID, params.Todo.OwnerUserID); err != nil {
			return err
		}
		resolvedTags, err := resolveTagSpecsTx(ctx, tx, params.WorkspaceID, params.TagSpecs, params.Now, params.AllowTagCreation)
		if err != nil {
			return err
		}
		if err := insertTodoTx(ctx, tx, params.Todo); err != nil {
			return err
		}
		for _, tag := range resolvedTags {
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO todo_tags (workspace_id, todo_id, tag_id, created_at_ms) VALUES (?, ?, ?, ?)`,
				params.WorkspaceID.String(),
				params.Todo.ID.String(),
				tag.ID.String(),
				platform.UnixMillis(params.Now),
			); err != nil {
				return fault.Wrap(err, "insert Todo tag association")
			}
		}
		if err := insertActivityTx(ctx, tx, params.Activity); err != nil {
			return err
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		if err := refreshTodoFTSTx(ctx, tx, params.WorkspaceID, params.Todo.ID); err != nil {
			return err
		}
		if err := syncTodoReminderTx(ctx, tx, s.ids, params.Todo, params.Now); err != nil {
			return err
		}

		loaded, err := loadTodo(ctx, tx, params.WorkspaceID, params.Todo.ID, false)
		if err != nil {
			return err
		}
		tags, err := loadTodoTags(ctx, tx, params.WorkspaceID, params.Todo.ID)
		if err != nil {
			return err
		}
		loaded.Tags = tags
		created = loaded
		return nil
	})
	if err != nil {
		return todo.Todo{}, err
	}
	return created, nil
}

// Get loads one active Todo in the workspace.
func (s *TodoStore) Get(ctx context.Context, workspaceID, todoID platform.ID) (todo.Todo, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !todoID.Valid() {
		return todo.Todo{}, platform.NewValidation("todo", "invalid", "workspace and Todo IDs must be canonical ULIDs")
	}
	var item todo.Todo
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := loadActiveTodoWithTags(ctx, tx, workspaceID, todoID)
		if err != nil {
			return err
		}
		item = loaded
		return nil
	})
	if err != nil {
		return todo.Todo{}, err
	}
	return item, nil
}

// Save atomically updates a Todo with expected-revision locking and derived projections.
func (s *TodoStore) Save(ctx context.Context, params todo.SaveParams) (todo.Todo, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() {
		return todo.Todo{}, platform.NewValidation("now", "required", "write timestamp is required")
	}
	if !params.WorkspaceID.Valid() || !params.Todo.ID.Valid() || params.Todo.WorkspaceID != params.WorkspaceID {
		return todo.Todo{}, platform.NewValidation("todo", "invalid", "Todo and workspace identifiers must match")
	}
	if !params.ExpectedRevision.Valid() {
		return todo.Todo{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if err := todo.ValidateTodo(params.Todo); err != nil {
		return todo.Todo{}, err
	}
	if err := validateActivityForTodo(params.Activity, params.WorkspaceID, params.Todo.ID); err != nil {
		return todo.Todo{}, err
	}
	if err := params.Event.Validate(); err != nil {
		return todo.Todo{}, fault.Wrap(err, "validate Todo update event")
	}
	for _, event := range params.ExtraEvents {
		if err := event.Validate(); err != nil {
			return todo.Todo{}, fault.Wrap(err, "validate extra Todo event")
		}
	}

	var saved todo.Todo
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		existing, err := loadTodo(ctx, tx, params.WorkspaceID, params.Todo.ID, false)
		if err != nil {
			return err
		}
		if existing.Revision != params.ExpectedRevision {
			return platform.NewRevisionConflict(params.ExpectedRevision, existing.Revision)
		}
		if params.Todo.Revision != existing.Revision.Next() {
			return platform.NewValidation("revision", "invalid", "revision must increment by exactly one")
		}
		if err := validateOwnerTx(ctx, tx, params.WorkspaceID, params.Todo.OwnerUserID); err != nil {
			return err
		}
		if err := updateTodoTx(ctx, tx, params); err != nil {
			return err
		}
		if params.ReplaceTags != nil {
			tagIDs, err := normalizeAndVerifyTagIDsTx(ctx, tx, params.WorkspaceID, *params.ReplaceTags)
			if err != nil {
				return err
			}
			if err := replaceTodoTagsTx(ctx, tx, params.WorkspaceID, params.Todo.ID, tagIDs, params.Now); err != nil {
				return err
			}
		}
		if err := insertActivityTx(ctx, tx, params.Activity); err != nil {
			return err
		}
		if _, err := insertOutboxTx(ctx, tx, params.Event); err != nil {
			return err
		}
		for _, event := range params.ExtraEvents {
			if _, err := insertOutboxTx(ctx, tx, event); err != nil {
				return err
			}
		}
		if err := refreshTodoFTSTx(ctx, tx, params.WorkspaceID, params.Todo.ID); err != nil {
			return err
		}
		if err := syncTodoReminderTx(ctx, tx, s.ids, params.Todo, params.Now); err != nil {
			return err
		}

		loaded, err := loadTodo(ctx, tx, params.WorkspaceID, params.Todo.ID, false)
		if err != nil {
			return err
		}
		tags, err := loadTodoTags(ctx, tx, params.WorkspaceID, params.Todo.ID)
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

// Delete soft-deletes a Todo and removes it from FTS and pending reminder projections.
func (s *TodoStore) Delete(ctx context.Context, params todo.DeleteParams) (todo.Todo, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if params.Todo.DeletedAt == nil {
		return todo.Todo{}, platform.NewValidation("deleted_at_ms", "required", "soft delete requires deleted_at_ms")
	}
	if params.Todo.ID != params.TodoID || params.Todo.WorkspaceID != params.WorkspaceID {
		return todo.Todo{}, platform.NewValidation("todo", "invalid", "Todo identifiers must match the deletion request")
	}
	if err := validateActivityForTodo(params.Activity, params.WorkspaceID, params.TodoID); err != nil {
		return todo.Todo{}, err
	}
	saveParams := todo.SaveParams{
		WorkspaceID:      params.WorkspaceID,
		ExpectedRevision: params.ExpectedRevision,
		Todo:             params.Todo,
		Activity:         params.Activity,
		Event:            params.Event,
		Now:              params.Now,
	}

	var deleted todo.Todo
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
		if err := todo.ValidateTodo(params.Todo); err != nil {
			return err
		}
		if err := validateActivityForTodo(params.Activity, params.WorkspaceID, params.TodoID); err != nil {
			return err
		}
		if err := params.Event.Validate(); err != nil {
			return fault.Wrap(err, "validate Todo deletion event")
		}
		if err := updateTodoTx(ctx, tx, saveParams); err != nil {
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
		if err := syncTodoReminderTx(ctx, tx, s.ids, params.Todo, params.Now); err != nil {
			return err
		}
		tags, err := loadTodoTags(ctx, tx, params.WorkspaceID, params.TodoID)
		if err != nil {
			return err
		}
		deleted = params.Todo
		deleted.Source = existing.Source
		deleted.CreatedBy = existing.CreatedBy
		deleted.CreatedAt = existing.CreatedAt
		deleted.Tags = tags
		return nil
	})
	if err != nil {
		return todo.Todo{}, err
	}
	return deleted, nil
}

// List executes a validated, workspace-scoped filter with keyset pagination.
func (s *TodoStore) List(ctx context.Context, query todo.ListQuery) (todo.ListResult, error) {
	if s == nil || s.db == nil {
		return todo.ListResult{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !query.WorkspaceID.Valid() {
		return todo.ListResult{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if query.Sort.Field == "" && query.Sort.Direction == "" {
		query.Sort = todo.DefaultSort()
	}
	if query.Limit == 0 {
		query.Limit = todo.DefaultListLimit
	}
	if query.Limit <= 0 || query.Limit > todo.MaxListLimit {
		return todo.ListResult{}, platform.NewValidation("limit", "out_of_range", "limit must be between 1 and 200")
	}
	if err := query.Sort.Validate(); err != nil {
		return todo.ListResult{}, err
	}

	sqlQuery := `SELECT ` + todoColumns + ` FROM todos t WHERE t.workspace_id = ? AND t.deleted_at_ms IS NULL`
	args := []any{query.WorkspaceID.String()}

	if len(query.Statuses) > 0 {
		placeholders := make([]string, 0, len(query.Statuses))
		for _, status := range query.Statuses {
			placeholders = append(placeholders, "?")
			args = append(args, string(status))
		}
		sqlQuery += ` AND t.status IN (` + strings.Join(placeholders, ",") + `)`
	}
	if query.Owner != nil {
		if query.Owner.Unassigned {
			sqlQuery += ` AND t.owner_user_id IS NULL`
		} else if query.Owner.UserID != nil {
			sqlQuery += ` AND t.owner_user_id = ?`
			args = append(args, query.Owner.UserID.String())
		}
	}
	if len(query.SourceTypes) > 0 {
		placeholders := make([]string, 0, len(query.SourceTypes))
		for _, sourceType := range query.SourceTypes {
			placeholders = append(placeholders, "?")
			args = append(args, string(sourceType))
		}
		sqlQuery += ` AND t.source_type IN (` + strings.Join(placeholders, ",") + `)`
	}
	if query.SourceID != nil {
		sqlQuery += ` AND t.source_id = ?`
		args = append(args, *query.SourceID)
	}
	if query.Due.Kind != nil {
		sqlQuery += ` AND t.due_kind = ?`
		args = append(args, string(*query.Due.Kind))
	}
	if query.Due.DayFrom != nil {
		sqlQuery += ` AND t.due_day IS NOT NULL AND t.due_day >= ?`
		args = append(args, *query.Due.DayFrom)
	}
	if query.Due.DayTo != nil {
		sqlQuery += ` AND t.due_day IS NOT NULL AND t.due_day <= ?`
		args = append(args, *query.Due.DayTo)
	}
	if query.Due.AtFrom != nil {
		sqlQuery += ` AND t.due_at_ms IS NOT NULL AND t.due_at_ms >= ?`
		args = append(args, platform.UnixMillis(*query.Due.AtFrom))
	}
	if query.Due.AtTo != nil {
		sqlQuery += ` AND t.due_at_ms IS NOT NULL AND t.due_at_ms <= ?`
		args = append(args, platform.UnixMillis(*query.Due.AtTo))
	}
	for _, key := range query.TagsAll {
		sqlQuery += ` AND EXISTS (
			SELECT 1 FROM todo_tags tt
			JOIN tags tg ON tg.workspace_id = tt.workspace_id AND tg.id = tt.tag_id
			WHERE tt.workspace_id = t.workspace_id AND tt.todo_id = t.id AND tg.normalized_key = ?
		)`
		args = append(args, key)
	}
	if len(query.TagsAny) > 0 {
		placeholders := make([]string, 0, len(query.TagsAny))
		for _, key := range query.TagsAny {
			placeholders = append(placeholders, "?")
			args = append(args, key)
		}
		sqlQuery += ` AND EXISTS (
			SELECT 1 FROM todo_tags tt
			JOIN tags tg ON tg.workspace_id = tt.workspace_id AND tg.id = tt.tag_id
			WHERE tt.workspace_id = t.workspace_id AND tt.todo_id = t.id
			  AND tg.normalized_key IN (` + strings.Join(placeholders, ",") + `)
		)`
	}
	if len(query.TagsNone) > 0 {
		placeholders := make([]string, 0, len(query.TagsNone))
		for _, key := range query.TagsNone {
			placeholders = append(placeholders, "?")
			args = append(args, key)
		}
		sqlQuery += ` AND NOT EXISTS (
			SELECT 1 FROM todo_tags tt
			JOIN tags tg ON tg.workspace_id = tt.workspace_id AND tg.id = tt.tag_id
			WHERE tt.workspace_id = t.workspace_id AND tt.todo_id = t.id
			  AND tg.normalized_key IN (` + strings.Join(placeholders, ",") + `)
		)`
	}

	searchClause, searchArgs := buildSearchClause(query.WorkspaceID, query.SearchTerms)
	if searchClause != "" {
		sqlQuery += searchClause
		args = append(args, searchArgs...)
	}

	column, err := sortColumn(query.Sort)
	if err != nil {
		return todo.ListResult{}, err
	}
	orderDirection := strings.ToUpper(string(query.Sort.Direction))
	operator := ">"
	if query.Sort.Direction == todo.SortDesc {
		operator = "<"
	}
	if query.Cursor != nil {
		if query.Sort.Field == todo.SortDueAt {
			if query.Cursor.Value == nil {
				sqlQuery += ` AND t.due_at_ms IS NULL AND t.id ` + operator + ` ?`
				args = append(args, query.Cursor.ID.String())
			} else {
				sqlQuery += ` AND (t.due_at_ms IS NULL OR t.due_at_ms ` + operator + ` ? OR (t.due_at_ms = ? AND t.id ` + operator + ` ?))`
				args = append(args, *query.Cursor.Value, *query.Cursor.Value, query.Cursor.ID.String())
			}
		} else {
			if query.Cursor.Value == nil {
				return todo.ListResult{}, platform.NewInvalidCursor("cursor is missing the primary sort value")
			}
			sqlQuery += ` AND (` + column + ` ` + operator + ` ? OR (` + column + ` = ? AND t.id ` + operator + ` ?))`
			args = append(args, *query.Cursor.Value, *query.Cursor.Value, query.Cursor.ID.String())
		}
	}
	if query.Sort.Field == todo.SortDueAt {
		sqlQuery += ` ORDER BY (t.due_at_ms IS NULL) ASC, t.due_at_ms ` + orderDirection + `, t.id ` + orderDirection
	} else {
		sqlQuery += ` ORDER BY ` + column + ` ` + orderDirection + `, t.id ` + orderDirection
	}
	sqlQuery += ` LIMIT ?`
	args = append(args, query.Limit+1)

	var result todo.ListResult
	err = s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, sqlQuery, args...)
		if err != nil {
			return fault.Wrap(err, "query Todos")
		}
		items := make([]todo.Todo, 0, query.Limit+1)
		for rows.Next() {
			item, err := scanTodo(rows)
			if err != nil {
				_ = rows.Close()
				return fault.Wrap(err, "scan Todo")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fault.Wrap(err, "iterate Todos")
		}
		if err := rows.Close(); err != nil {
			return fault.Wrap(err, "close Todo rows")
		}

		hasMore := len(items) > query.Limit
		if hasMore {
			items = items[:query.Limit]
		}
		if s.beforeAttachTags != nil {
			s.beforeAttachTags()
		}
		if err := attachTags(ctx, tx, query.WorkspaceID, items); err != nil {
			return err
		}
		if err := attachLinks(ctx, tx, query.WorkspaceID, items); err != nil {
			return err
		}
		result = todo.ListResult{Items: items, HasMore: hasMore}
		return nil
	})
	if err != nil {
		return todo.ListResult{}, err
	}
	return result, nil
}

// RebuildSearch rebuilds the FTS projection for one workspace or for all workspaces.
func (s *TodoStore) RebuildSearch(ctx context.Context, workspaceID *platform.ID) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if workspaceID != nil && !workspaceID.Valid() {
		return platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		return rebuildSearchTx(ctx, tx, workspaceID)
	})
}

func insertTodoTx(ctx context.Context, tx *sql.Tx, item todo.Todo) error {
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO todos
		 (id, workspace_id, owner_user_id, title, note, next_action, acceptance_criteria,
		  status, status_label_id, status_reason, priority, due_kind, due_day, due_at_ms, remind_at_ms,
		  source_type, source_id, created_by_type, created_by_id, revision,
		  created_at_ms, updated_at_ms, closed_at_ms, deleted_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID.String(),
		item.WorkspaceID.String(),
		idArg(item.OwnerUserID),
		item.Title,
		stringArg(item.Note),
		stringArg(item.NextAction),
		stringArg(item.AcceptanceCriteria),
		string(item.Status),
		idArg(item.StatusLabelID),
		stringArg(item.StatusReason),
		priorityArg(item.Priority),
		string(item.Due.Kind),
		int64Arg(item.Due.Day),
		timeArg(item.Due.At),
		timeArg(item.RemindAt),
		string(item.Source.Type),
		stringArg(item.Source.ID),
		string(item.CreatedBy.Type),
		item.CreatedBy.ID,
		item.Revision,
		platform.UnixMillis(item.CreatedAt),
		platform.UnixMillis(item.UpdatedAt),
		timeArg(item.ClosedAt),
		timeArg(item.DeletedAt),
	)
	if err != nil {
		return fault.Wrap(err, "insert Todo")
	}
	return nil
}

func updateTodoTx(ctx context.Context, tx *sql.Tx, params todo.SaveParams) error {
	result, err := tx.ExecContext(
		ctx,
		`UPDATE todos
		 SET owner_user_id = ?, title = ?, note = ?, next_action = ?, acceptance_criteria = ?,
		     status = ?, status_label_id = ?, status_reason = ?, priority = ?, due_kind = ?, due_day = ?, due_at_ms = ?,
		     remind_at_ms = ?, revision = ?, updated_at_ms = ?,
		     closed_at_ms = ?, deleted_at_ms = ?
		 WHERE workspace_id = ? AND id = ? AND deleted_at_ms IS NULL AND revision = ?`,
		idArg(params.Todo.OwnerUserID),
		params.Todo.Title,
		stringArg(params.Todo.Note),
		stringArg(params.Todo.NextAction),
		stringArg(params.Todo.AcceptanceCriteria),
		string(params.Todo.Status),
		idArg(params.Todo.StatusLabelID),
		stringArg(params.Todo.StatusReason),
		priorityArg(params.Todo.Priority),
		string(params.Todo.Due.Kind),
		int64Arg(params.Todo.Due.Day),
		timeArg(params.Todo.Due.At),
		timeArg(params.Todo.RemindAt),
		params.Todo.Revision,
		platform.UnixMillis(params.Todo.UpdatedAt),
		timeArg(params.Todo.ClosedAt),
		timeArg(params.Todo.DeletedAt),
		params.WorkspaceID.String(),
		params.Todo.ID.String(),
		params.ExpectedRevision,
	)
	if err != nil {
		return fault.Wrap(err, "update Todo")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fault.Wrap(err, "read Todo update count")
	}
	if affected != 1 {
		return platform.NewRevisionConflict(params.ExpectedRevision, params.Todo.Revision)
	}
	return nil
}

func resolveTagSpecsTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID, specs []todo.TagSpec, now time.Time, allowCreate bool) ([]todo.Tag, error) {
	if len(specs) == 0 {
		return []todo.Tag{}, nil
	}
	tags := make([]todo.Tag, 0, len(specs))
	seen := make(map[string]struct{}, len(specs))
	createdAny := false
	for _, spec := range specs {
		if spec.NormalizedKey == "" || spec.Name == "" || !spec.ID.Valid() {
			return nil, platform.NewValidation("tag", "invalid", "tag specifications require name, normalized key, and candidate ID")
		}
		if _, exists := seen[spec.NormalizedKey]; exists {
			continue
		}
		seen[spec.NormalizedKey] = struct{}{}

		tag, err := findTagByKeyTx(ctx, tx, workspaceID, spec.NormalizedKey)
		if err == nil {
			tags = append(tags, tag)
			continue
		}
		if !errors.Is(err, platform.ErrNotFound) {
			return nil, err
		}
		if !allowCreate {
			return nil, platform.NewForbidden("only user or system actors can create tags")
		}
		if spec.CreatedEvent == nil {
			return nil, platform.NewValidation("tag", "event_required", "new tag creation requires an outbox event")
		}
		color := spec.Color
		if spec.CategoryKey != "" {
			groupColor, err := categoryColorTx(ctx, tx, workspaceID, spec.CategoryKey)
			if err != nil {
				return nil, err
			}
			if groupColor != "" {
				color = groupColor
			}
		}
		if color == "" {
			color = todo.TagColorPalette[0]
		}
		tag = todo.Tag{
			ID:            spec.ID,
			WorkspaceID:   workspaceID,
			Name:          spec.Name,
			NormalizedKey: spec.NormalizedKey,
			CategoryName:  spec.CategoryName,
			CategoryKey:   spec.CategoryKey,
			Color:         color,
			Revision:      platform.InitialRevision,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO tags (id, workspace_id, name, normalized_key, category_name, category_key, color,
			                   revision, created_at_ms, updated_at_ms, sort_order)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, (SELECT COALESCE(MAX(sort_order), -1) + 1 FROM tags WHERE workspace_id = ?))`,
			tag.ID.String(),
			workspaceID.String(),
			tag.Name,
			tag.NormalizedKey,
			nullableTagText(tag.CategoryName),
			nullableTagText(tag.CategoryKey),
			tag.Color,
			tag.Revision,
			platform.UnixMillis(now),
			platform.UnixMillis(now),
			workspaceID.String(),
		); err != nil {
			return nil, fault.Wrap(err, "insert tag")
		}
		createdAny = true
		if _, err := insertOutboxTx(ctx, tx, *spec.CreatedEvent); err != nil {
			return nil, err
		}
		tags = append(tags, tag)
	}
	if createdAny {
		if _, err := bumpTagOrderRevisionTx(ctx, tx, workspaceID, now); err != nil {
			return nil, err
		}
	}
	return tags, nil
}

func findTagByKeyTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID, key string) (todo.Tag, error) {
	tag, err := scanTag(tx.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, name, normalized_key, category_name, category_key, color, revision, created_at_ms, updated_at_ms
		 FROM tags WHERE workspace_id = ? AND normalized_key = ?`,
		workspaceID.String(),
		key,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return todo.Tag{}, platform.ErrNotFound
	}
	if err != nil {
		return todo.Tag{}, fault.Wrap(err, "find tag by key")
	}
	return tag, nil
}

func normalizeAndVerifyTagIDsTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID, ids []platform.ID) ([]platform.ID, error) {
	if len(ids) == 0 {
		return []platform.ID{}, nil
	}
	seen := make(map[platform.ID]struct{}, len(ids))
	out := make([]platform.ID, 0, len(ids))
	for _, raw := range ids {
		id, err := platform.ParseID(string(raw))
		if err != nil {
			return nil, platform.NewValidation("tag_id", "invalid", "tag ID must be a canonical ULID")
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		var count int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM tags WHERE workspace_id = ? AND id = ?`,
			workspaceID.String(),
			id.String(),
		).Scan(&count); err != nil {
			return nil, fault.Wrap(err, "verify Todo tag")
		}
		if count != 1 {
			return nil, fmt.Errorf("tag: %w", platform.ErrNotFound)
		}
		out = append(out, id)
	}
	return out, nil
}

func replaceTodoTagsTx(ctx context.Context, tx *sql.Tx, workspaceID, todoID platform.ID, tagIDs []platform.ID, now time.Time) error {
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM todo_tags WHERE workspace_id = ? AND todo_id = ?`,
		workspaceID.String(),
		todoID.String(),
	); err != nil {
		return fault.Wrap(err, "clear Todo tag associations")
	}
	for _, tagID := range tagIDs {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO todo_tags (workspace_id, todo_id, tag_id, created_at_ms) VALUES (?, ?, ?, ?)`,
			workspaceID.String(),
			todoID.String(),
			tagID.String(),
			platform.UnixMillis(now),
		); err != nil {
			return fault.Wrap(err, "insert Todo tag association")
		}
	}
	return nil
}

func buildSearchClause(workspaceID platform.ID, terms []string) (string, []any) {
	if len(terms) == 0 {
		return "", nil
	}
	long := make([]string, 0, len(terms))
	short := make([]string, 0, len(terms))
	for _, term := range terms {
		if utf8.RuneCountInString(term) >= 3 {
			long = append(long, term)
		} else {
			short = append(short, term)
		}
	}

	var clause strings.Builder
	args := make([]any, 0)
	if len(long) > 0 {
		phrases := make([]string, 0, len(long))
		for _, term := range long {
			phrases = append(phrases, quoteFTSPhrase(term))
		}
		clause.WriteString(` AND t.id IN (SELECT todo_id FROM todo_fts WHERE workspace_id = ? AND todo_fts MATCH ?)`)
		args = append(args, workspaceID.String(), strings.Join(phrases, " AND "))
	}
	for _, term := range short {
		pattern := likePattern(term)
		clause.WriteString(` AND t.id IN (
			SELECT todo_id FROM todo_fts
			WHERE workspace_id = ?
			  AND (title LIKE ? ESCAPE '\' OR note LIKE ? ESCAPE '\'
			       OR next_action LIKE ? ESCAPE '\' OR acceptance_criteria LIKE ? ESCAPE '\'
			       OR tags LIKE ? ESCAPE '\')
		)`)
		args = append(args, workspaceID.String(), pattern, pattern, pattern, pattern, pattern)
	}
	return clause.String(), args
}

func quoteFTSPhrase(term string) string {
	return `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
}

func likePattern(term string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(term) + "%"
}

func sortColumn(sortSpec todo.Sort) (string, error) {
	switch sortSpec.Field {
	case todo.SortUpdatedAt:
		return "t.updated_at_ms", nil
	case todo.SortCreatedAt:
		return "t.created_at_ms", nil
	case todo.SortDueAt:
		return "t.due_at_ms", nil
	default:
		return "", platform.NewInvalidSort("sort field is not supported")
	}
}

func priorityArg(value *todo.Priority) any {
	if value == nil {
		return nil
	}
	return string(*value)
}

func validateActivityForTodo(activity todo.Activity, workspaceID, todoID platform.ID) error {
	if err := todo.ValidateActivity(activity); err != nil {
		return err
	}
	if activity.WorkspaceID != workspaceID || activity.TodoID != todoID {
		return platform.NewValidation("activity", "invalid", "activity identifiers must match the Todo")
	}
	return nil
}
