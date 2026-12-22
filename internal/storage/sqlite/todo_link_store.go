package sqlite

import (
	"context"
	"database/sql"
	"errors"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

const linkColumns = `
	id, workspace_id, todo_id, relation, target_type, target_id, target_revision,
	label_snapshot, created_by_type, created_by_id, created_at_ms`

// GetTodoWithLinks loads one active Todo, its tags, and links in one read snapshot.
func (s *TodoStore) GetTodoWithLinks(ctx context.Context, workspaceID, todoID platform.ID) (todo.Todo, []todo.Link, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, nil, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !todoID.Valid() {
		return todo.Todo{}, nil, platform.NewValidation("todo_id", "invalid", "workspace and Todo IDs must be canonical ULIDs")
	}
	var (
		item  todo.Todo
		links []todo.Link
	)
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		loaded, err := loadActiveTodoWithTags(ctx, tx, workspaceID, todoID)
		if err != nil {
			return err
		}
		if s.beforeDetailLinks != nil {
			s.beforeDetailLinks()
		}
		loadedLinks, err := queryLinksTx(ctx, tx, workspaceID, todoID)
		if err != nil {
			return err
		}
		item = loaded
		links = loadedLinks
		return nil
	})
	if err != nil {
		return todo.Todo{}, nil, err
	}
	return item, links, nil
}

// ListLinks returns generic links attached to one active Todo in the workspace.
func (s *TodoStore) ListLinks(ctx context.Context, workspaceID, todoID platform.ID) ([]todo.Link, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !todoID.Valid() {
		return nil, platform.NewValidation("todo_id", "invalid", "workspace and Todo IDs must be canonical ULIDs")
	}
	var links []todo.Link
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		if _, err := loadTodo(ctx, tx, workspaceID, todoID, false); err != nil {
			return err
		}
		loaded, err := queryLinksTx(ctx, tx, workspaceID, todoID)
		if err != nil {
			return err
		}
		links = loaded
		return nil
	})
	if err != nil {
		return nil, err
	}
	return links, nil
}

func queryLinksTx(ctx context.Context, tx *sql.Tx, workspaceID, todoID platform.ID) ([]todo.Link, error) {
	rows, err := tx.QueryContext(
		ctx,
		`SELECT `+linkColumns+`
		 FROM todo_links
		 WHERE workspace_id = ? AND todo_id = ?
		 ORDER BY created_at_ms, id`,
		workspaceID.String(),
		todoID.String(),
	)
	if err != nil {
		return nil, fault.Wrap(err, "query Todo links")
	}
	defer rows.Close()

	loaded := []todo.Link{}
	for rows.Next() {
		link, err := scanLink(rows)
		if err != nil {
			return nil, fault.Wrap(err, "scan Todo link")
		}
		loaded = append(loaded, link)
	}
	if err := rows.Err(); err != nil {
		return nil, fault.Wrap(err, "iterate Todo links")
	}
	return loaded, nil
}

// AddLink inserts a generic link and atomically updates the Todo, activity, and outbox.
func (s *TodoStore) AddLink(ctx context.Context, params todo.AddLinkParams) (todo.Todo, todo.Link, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, todo.Link{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() || !params.ExpectedRevision.Valid() || !params.WorkspaceID.Valid() || !params.TodoID.Valid() {
		return todo.Todo{}, todo.Link{}, platform.NewValidation("link", "invalid", "link write parameters are incomplete")
	}
	if params.Todo.ID != params.TodoID || params.Todo.WorkspaceID != params.WorkspaceID {
		return todo.Todo{}, todo.Link{}, platform.NewValidation("todo", "invalid", "Todo identifiers must match the link request")
	}
	if params.Link.WorkspaceID != params.WorkspaceID || params.Link.TodoID != params.TodoID {
		return todo.Todo{}, todo.Link{}, platform.NewValidation("link", "invalid", "link identifiers must match the Todo")
	}
	if err := todo.ValidateTodo(params.Todo); err != nil {
		return todo.Todo{}, todo.Link{}, err
	}
	if err := todo.ValidateLink(params.Link); err != nil {
		return todo.Todo{}, todo.Link{}, err
	}
	if err := validateActivityForTodo(params.Activity, params.WorkspaceID, params.TodoID); err != nil {
		return todo.Todo{}, todo.Link{}, err
	}
	if err := params.Event.Validate(); err != nil {
		return todo.Todo{}, todo.Link{}, fault.Wrap(err, "validate Todo link event")
	}

	var (
		saved todo.Todo
		link  todo.Link
	)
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

		var duplicate int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM todo_links
			 WHERE workspace_id = ? AND todo_id = ? AND relation = ? AND target_type = ? AND target_id = ?`,
			params.WorkspaceID.String(),
			params.TodoID.String(),
			params.Link.Relation,
			params.Link.TargetType,
			params.Link.TargetID,
		).Scan(&duplicate); err != nil {
			return fault.Wrap(err, "check existing Todo link")
		}
		if duplicate > 0 {
			return platform.NewConflict("link_exists", "Todo is already linked to that target")
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO todo_links
			 (id, workspace_id, todo_id, relation, target_type, target_id, target_revision,
			  label_snapshot, created_by_type, created_by_id, created_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			params.Link.ID.String(),
			params.WorkspaceID.String(),
			params.TodoID.String(),
			params.Link.Relation,
			params.Link.TargetType,
			params.Link.TargetID,
			revisionArg(params.Link.TargetRevision),
			stringArg(params.Link.LabelSnapshot),
			string(params.Link.CreatedBy.Type),
			params.Link.CreatedBy.ID,
			platform.UnixMillis(params.Link.CreatedAt),
		); err != nil {
			return fault.Wrap(err, "insert Todo link")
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
		link = params.Link
		return nil
	})
	if err != nil {
		return todo.Todo{}, todo.Link{}, err
	}
	return saved, link, nil
}

// RemoveLink deletes a generic link and atomically updates the Todo, activity, and outbox.
func (s *TodoStore) RemoveLink(ctx context.Context, params todo.RemoveLinkParams) (todo.Todo, error) {
	if s == nil || s.db == nil {
		return todo.Todo{}, platform.NewValidation("todo_store", "unconfigured", "database is required")
	}
	params.Now = platform.NormalizeTime(params.Now)
	if params.Now.IsZero() || !params.ExpectedRevision.Valid() ||
		!params.WorkspaceID.Valid() || !params.TodoID.Valid() || !params.LinkID.Valid() {
		return todo.Todo{}, platform.NewValidation("link", "invalid", "link removal parameters are incomplete")
	}
	if params.Todo.ID != params.TodoID || params.Todo.WorkspaceID != params.WorkspaceID {
		return todo.Todo{}, platform.NewValidation("todo", "invalid", "Todo identifiers must match the link request")
	}
	if err := todo.ValidateTodo(params.Todo); err != nil {
		return todo.Todo{}, err
	}
	if err := validateActivityForTodo(params.Activity, params.WorkspaceID, params.TodoID); err != nil {
		return todo.Todo{}, err
	}
	if err := params.Event.Validate(); err != nil {
		return todo.Todo{}, fault.Wrap(err, "validate Todo link removal event")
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

		if _, err := loadLinkByIDTx(ctx, tx, params.WorkspaceID, params.TodoID, params.LinkID); err != nil {
			return err
		}
		result, err := tx.ExecContext(
			ctx,
			`DELETE FROM todo_links WHERE workspace_id = ? AND todo_id = ? AND id = ?`,
			params.WorkspaceID.String(),
			params.TodoID.String(),
			params.LinkID.String(),
		)
		if err != nil {
			return fault.Wrap(err, "delete Todo link")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "read Todo link delete count")
		}
		if affected != 1 {
			return platform.ErrNotFound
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

func loadLinkByIDTx(ctx context.Context, tx *sql.Tx, workspaceID, todoID, linkID platform.ID) (todo.Link, error) {
	link, err := scanLink(tx.QueryRowContext(
		ctx,
		`SELECT `+linkColumns+`
		 FROM todo_links
		 WHERE workspace_id = ? AND todo_id = ? AND id = ?`,
		workspaceID.String(),
		todoID.String(),
		linkID.String(),
	))
	if errors.Is(err, sql.ErrNoRows) {
		return todo.Link{}, platform.ErrNotFound
	}
	if err != nil {
		return todo.Link{}, fault.Wrap(err, "load Todo link")
	}
	return link, nil
}

func scanLink(row rowScanner) (todo.Link, error) {
	var (
		id, workspaceID, todoID        sql.NullString
		relation, targetType, targetID sql.NullString
		targetRevision                 sql.NullInt64
		labelSnapshot                  sql.NullString
		createdByType, createdByID     sql.NullString
		createdAt                      sql.NullInt64
	)
	if err := row.Scan(
		&id, &workspaceID, &todoID, &relation, &targetType, &targetID,
		&targetRevision, &labelSnapshot, &createdByType, &createdByID, &createdAt,
	); err != nil {
		return todo.Link{}, err
	}
	parsedID, err := parseStoredID("link", id)
	if err != nil {
		return todo.Link{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
	if err != nil {
		return todo.Link{}, err
	}
	parsedTodo, err := parseStoredID("todo", todoID)
	if err != nil {
		return todo.Link{}, err
	}
	link := todo.Link{
		ID:            parsedID,
		WorkspaceID:   parsedWorkspace,
		TodoID:        parsedTodo,
		Relation:      relation.String,
		TargetType:    targetType.String,
		TargetID:      targetID.String,
		LabelSnapshot: nullableString(labelSnapshot),
		CreatedBy: identity.Actor{
			Type: identity.ActorType(createdByType.String),
			ID:   createdByID.String,
		},
		CreatedAt: platform.TimeFromMillis(createdAt.Int64),
	}
	if targetRevision.Valid {
		value := platform.Revision(targetRevision.Int64)
		link.TargetRevision = &value
	}
	return link, nil
}

func revisionArg(value *platform.Revision) any {
	if value == nil {
		return nil
	}
	return int64(*value)
}
