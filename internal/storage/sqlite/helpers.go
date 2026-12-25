package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

const todoColumns = `
	t.id, t.workspace_id, t.owner_user_id, t.title, t.note, t.next_action,
	t.acceptance_criteria, t.status, t.status_label_id, t.status_reason, t.priority, t.due_kind,
	t.due_day, t.due_at_ms, t.remind_at_ms, t.source_type, t.source_id,
	t.created_by_type, t.created_by_id, t.revision, t.created_at_ms,
	t.updated_at_ms, t.closed_at_ms, t.deleted_at_ms`

type Queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type rowScanner interface {
	Scan(dest ...any) error
}

func platformError(message string) error {
	return platform.NewValidation("database", "invalid", message)
}

func wrapNotFound(err error, resource string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return fmt.Errorf("%s: %w", resource, platform.ErrNotFound)
	}
	return err
}

func scanTodo(row rowScanner) (todo.Todo, error) {
	var (
		id, workspaceID, title, status, statusLabelID, dueKind, sourceType sql.NullString
		ownerID, note, nextAction, acceptance, statusReason, priority      sql.NullString
		dueDay, dueAt, remindAt, revision, createdAt, updatedAt            sql.NullInt64
		closedAt, deletedAt                                                sql.NullInt64
		sourceID, createdByType, createdByID                               sql.NullString
	)

	if err := row.Scan(
		&id, &workspaceID, &ownerID, &title, &note, &nextAction,
		&acceptance, &status, &statusLabelID, &statusReason, &priority, &dueKind,
		&dueDay, &dueAt, &remindAt, &sourceType, &sourceID,
		&createdByType, &createdByID, &revision, &createdAt,
		&updatedAt, &closedAt, &deletedAt,
	); err != nil {
		return todo.Todo{}, err
	}

	parsedID, err := parseStoredID("todo", id)
	if err != nil {
		return todo.Todo{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
	if err != nil {
		return todo.Todo{}, err
	}

	item := todo.Todo{
		ID:                 parsedID,
		WorkspaceID:        parsedWorkspace,
		Title:              title.String,
		Note:               nullableString(note),
		NextAction:         nullableString(nextAction),
		AcceptanceCriteria: nullableString(acceptance),
		Status:             todo.Status(status.String),
		StatusReason:       nullableString(statusReason),
		Due: todo.Due{
			Kind: todo.DueKind(dueKind.String),
			Day:  nullableInt64(dueDay),
			At:   nullableTime(dueAt),
		},
		RemindAt: nullableTime(remindAt),
		Source: todo.Source{
			Type: todo.SourceType(sourceType.String),
			ID:   nullableString(sourceID),
		},
		CreatedBy: identity.Actor{
			Type: identity.ActorType(createdByType.String),
			ID:   createdByID.String,
		},
		Revision:  platform.Revision(revision.Int64),
		CreatedAt: platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt: platform.TimeFromMillis(updatedAt.Int64),
		ClosedAt:  nullableTime(closedAt),
		DeletedAt: nullableTime(deletedAt),
		Tags:      []todo.Tag{},
	}

	if statusLabelID.Valid {
		labelID, err := platform.ParseID(statusLabelID.String)
		if err != nil {
			return todo.Todo{}, fault.Wrap(err, "parse stored Todo status label")
		}
		item.StatusLabelID = &labelID
	}
	if ownerID.Valid {
		owner, err := platform.ParseID(ownerID.String)
		if err != nil {
			return todo.Todo{}, fault.Wrap(err, "parse stored Todo owner")
		}
		item.OwnerUserID = &owner
	}
	if priority.Valid {
		value := todo.Priority(priority.String)
		item.Priority = &value
	}
	return item, nil
}

func scanTag(row rowScanner) (todo.Tag, error) {
	var id, workspaceID, name, key, categoryName, categoryKey, color sql.NullString
	var revision, createdAt, updatedAt sql.NullInt64
	if err := row.Scan(&id, &workspaceID, &name, &key, &categoryName, &categoryKey, &color, &revision, &createdAt, &updatedAt); err != nil {
		return todo.Tag{}, err
	}
	parsedID, err := parseStoredID("tag", id)
	if err != nil {
		return todo.Tag{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
	if err != nil {
		return todo.Tag{}, err
	}
	if !revision.Valid || !platform.Revision(revision.Int64).Valid() {
		return todo.Tag{}, platform.NewValidation("tag", "invalid_revision", "stored tag revision is invalid")
	}
	return todo.Tag{
		ID:            parsedID,
		WorkspaceID:   parsedWorkspace,
		Name:          name.String,
		NormalizedKey: key.String,
		CategoryName:  categoryName.String,
		CategoryKey:   categoryKey.String,
		Color:         color.String,
		Revision:      platform.Revision(revision.Int64),
		CreatedAt:     platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:     platform.TimeFromMillis(updatedAt.Int64),
	}, nil
}

func scanStatusLabel(row rowScanner) (todo.StatusLabel, error) {
	var id, workspaceID, name, key, bucket sql.NullString
	var revision, createdAt, updatedAt, archivedAt sql.NullInt64
	if err := row.Scan(&id, &workspaceID, &name, &key, &bucket, &revision, &createdAt, &updatedAt, &archivedAt); err != nil {
		return todo.StatusLabel{}, err
	}
	parsedID, err := parseStoredID("status label", id)
	if err != nil {
		return todo.StatusLabel{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
	if err != nil {
		return todo.StatusLabel{}, err
	}
	if !revision.Valid || !platform.Revision(revision.Int64).Valid() {
		return todo.StatusLabel{}, platform.NewValidation("status_label", "invalid_revision", "stored status label revision is invalid")
	}
	return todo.StatusLabel{
		ID:            parsedID,
		WorkspaceID:   parsedWorkspace,
		Name:          name.String,
		NormalizedKey: key.String,
		Bucket:        todo.Status(bucket.String),
		Revision:      platform.Revision(revision.Int64),
		CreatedAt:     platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:     platform.TimeFromMillis(updatedAt.Int64),
		ArchivedAt:    nullableTime(archivedAt),
	}, nil
}

func scanActivity(row rowScanner) (todo.Activity, error) {
	var id, workspaceID, todoID, kind, actorType, actorID sql.NullString
	var body, data sql.NullString
	var createdAt sql.NullInt64
	if err := row.Scan(&id, &workspaceID, &todoID, &kind, &actorType, &actorID, &body, &data, &createdAt); err != nil {
		return todo.Activity{}, err
	}
	parsedID, err := parseStoredID("activity", id)
	if err != nil {
		return todo.Activity{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
	if err != nil {
		return todo.Activity{}, err
	}
	parsedTodo, err := parseStoredID("todo", todoID)
	if err != nil {
		return todo.Activity{}, err
	}
	activity := todo.Activity{
		ID:          parsedID,
		WorkspaceID: parsedWorkspace,
		TodoID:      parsedTodo,
		Kind:        todo.ActivityKind(kind.String),
		Actor: identity.Actor{
			Type: identity.ActorType(actorType.String),
			ID:   actorID.String,
		},
		Body:      nullableString(body),
		CreatedAt: platform.TimeFromMillis(createdAt.Int64),
	}
	if data.Valid {
		activity.Data = json.RawMessage(data.String)
	}
	return activity, nil
}

func scanOutboxEvent(row rowScanner) (outbox.Event, error) {
	var id, workspaceID, topic, aggregateType, aggregateID, payload, status sql.NullString
	var sequence, eventVersion, attempts sql.NullInt64
	var occurredAt, availableAt, publishedAt, createdAt, updatedAt sql.NullInt64
	if err := row.Scan(
		&sequence, &id, &workspaceID, &topic, &aggregateType, &aggregateID, &payload,
		&eventVersion, &status, &attempts, &occurredAt, &availableAt,
		&publishedAt, &createdAt, &updatedAt,
	); err != nil {
		return outbox.Event{}, err
	}
	parsedID, err := parseStoredID("outbox event", id)
	if err != nil {
		return outbox.Event{}, err
	}
	if !sequence.Valid || sequence.Int64 <= 0 {
		return outbox.Event{}, platform.NewValidation("sequence", "invalid", "outbox event sequence is missing")
	}
	event := outbox.Event{
		ID:            parsedID,
		Sequence:      sequence.Int64,
		Topic:         topic.String,
		AggregateType: aggregateType.String,
		AggregateID:   aggregateID.String,
		Payload:       json.RawMessage(payload.String),
		EventVersion:  int(eventVersion.Int64),
		Status:        outbox.Status(status.String),
		Attempts:      int(attempts.Int64),
		OccurredAt:    platform.TimeFromMillis(occurredAt.Int64),
		AvailableAt:   platform.TimeFromMillis(availableAt.Int64),
		PublishedAt:   nullableTime(publishedAt),
		CreatedAt:     platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:     platform.TimeFromMillis(updatedAt.Int64),
	}
	if workspaceID.Valid {
		parsedWorkspace, err := platform.ParseID(workspaceID.String)
		if err != nil {
			return outbox.Event{}, fault.Wrap(err, "parse stored outbox workspace")
		}
		event.WorkspaceID = &parsedWorkspace
	}
	return event, nil
}

func parseStoredID(resource string, value sql.NullString) (platform.ID, error) {
	if !value.Valid {
		return "", fault.Wrap(platform.NewValidation(resource+"_id", "required", resource+" ID is missing"), "read stored "+resource)
	}
	id, err := platform.ParseID(value.String)
	if err != nil {
		return "", fault.Wrap(err, "read stored "+resource+" ID")
	}
	return id, nil
}

func nullableString(value sql.NullString) *string {
	if !value.Valid {
		return nil
	}
	copied := value.String
	return &copied
}

func nullableInt64(value sql.NullInt64) *int64 {
	if !value.Valid {
		return nil
	}
	copied := value.Int64
	return &copied
}

func nullableTime(value sql.NullInt64) *time.Time {
	if !value.Valid {
		return nil
	}
	t := platform.TimeFromMillis(value.Int64)
	return &t
}

func timeArg(value *time.Time) any {
	if value == nil {
		return nil
	}
	return platform.UnixMillis(*value)
}

func int64Arg(value *int64) any {
	if value == nil {
		return nil
	}
	return *value
}

func stringArg(value *string) any {
	if value == nil {
		return nil
	}
	return *value
}

func idArg(value *platform.ID) any {
	if value == nil {
		return nil
	}
	return value.String()
}

func loadTodo(ctx context.Context, q Queryer, workspaceID, todoID platform.ID, includeDeleted bool) (todo.Todo, error) {
	query := `SELECT ` + todoColumns + ` FROM todos t WHERE t.workspace_id = ? AND t.id = ?`
	if !includeDeleted {
		query += ` AND t.deleted_at_ms IS NULL`
	}
	item, err := scanTodo(q.QueryRowContext(ctx, query, workspaceID.String(), todoID.String()))
	if err != nil {
		return todo.Todo{}, wrapNotFound(err, "todo")
	}
	if item.StatusLabelID != nil {
		label, err := loadStatusLabelByID(ctx, q, workspaceID, *item.StatusLabelID)
		if err != nil {
			return todo.Todo{}, err
		}
		item.StatusLabel = &label
	}
	return item, nil
}

func loadStatusLabelByID(ctx context.Context, q Queryer, workspaceID, statusLabelID platform.ID) (todo.StatusLabel, error) {
	item, err := scanStatusLabel(q.QueryRowContext(
		ctx,
		`SELECT id, workspace_id, name, normalized_key, bucket, revision,
		        created_at_ms, updated_at_ms, archived_at_ms
		 FROM todo_statuses WHERE workspace_id = ? AND id = ?`,
		workspaceID.String(),
		statusLabelID.String(),
	))
	if err != nil {
		return todo.StatusLabel{}, wrapNotFound(err, "todo status label")
	}
	return item, nil
}

func loadActiveTodoWithTags(ctx context.Context, q Queryer, workspaceID, todoID platform.ID) (todo.Todo, error) {
	item, err := loadTodo(ctx, q, workspaceID, todoID, false)
	if err != nil {
		return todo.Todo{}, err
	}
	tags, err := loadTodoTags(ctx, q, workspaceID, todoID)
	if err != nil {
		return todo.Todo{}, err
	}
	item.Tags = tags
	return item, nil
}

func attachStatusLabels(ctx context.Context, q Queryer, workspaceID platform.ID, items []todo.Todo) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for i := range items {
		items[i].StatusLabel = nil
		if items[i].StatusLabelID == nil {
			continue
		}
		id := items[i].StatusLabelID.String()
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, workspaceID.String())
	for _, id := range ids {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	query := `SELECT id, workspace_id, name, normalized_key, bucket, revision,
		created_at_ms, updated_at_ms, archived_at_ms
		FROM todo_statuses
		WHERE workspace_id = ? AND id IN (` + strings.Join(placeholders, ",") + `)`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return fault.Wrap(err, "query Todo status labels")
	}
	defer rows.Close()
	labels := make(map[string]todo.StatusLabel, len(ids))
	for rows.Next() {
		label, err := scanStatusLabel(rows)
		if err != nil {
			return fault.Wrap(err, "scan Todo status label")
		}
		labels[label.ID.String()] = label
	}
	if err := rows.Err(); err != nil {
		return fault.Wrap(err, "iterate Todo status labels")
	}
	for i := range items {
		if items[i].StatusLabelID == nil {
			continue
		}
		if label, ok := labels[items[i].StatusLabelID.String()]; ok {
			copy := label
			items[i].StatusLabel = &copy
		}
	}
	return nil
}

func attachTags(ctx context.Context, q Queryer, workspaceID platform.ID, items []todo.Todo) error {
	if len(items) == 0 {
		return nil
	}
	index := make(map[string]int, len(items))
	placeholders := make([]string, 0, len(items))
	args := make([]any, 0, len(items)+1)
	args = append(args, workspaceID.String())
	for i := range items {
		items[i].Tags = []todo.Tag{}
		index[items[i].ID.String()] = i
		placeholders = append(placeholders, "?")
		args = append(args, items[i].ID.String())
	}
	query := `
		SELECT tt.todo_id, tg.id, tg.workspace_id, tg.name, tg.normalized_key,
		       tg.category_name, tg.category_key, tg.color,
		       tg.revision, tg.created_at_ms, tg.updated_at_ms
		FROM todo_tags tt
		JOIN tags tg ON tg.workspace_id = tt.workspace_id AND tg.id = tt.tag_id
		WHERE tt.workspace_id = ? AND tt.todo_id IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY tt.todo_id, tg.sort_order, tg.name COLLATE NOCASE, tg.name, tg.id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return fault.Wrap(err, "query Todo tags")
	}
	defer rows.Close()

	for rows.Next() {
		var todoID sql.NullString
		var id, tagWorkspace, name, key, categoryName, categoryKey, color sql.NullString
		var revision, createdAt, updatedAt sql.NullInt64
		if err := rows.Scan(&todoID, &id, &tagWorkspace, &name, &key, &categoryName, &categoryKey, &color, &revision, &createdAt, &updatedAt); err != nil {
			return fault.Wrap(err, "scan Todo tag")
		}
		parsedID, err := parseStoredID("tag", id)
		if err != nil {
			return err
		}
		parsedWorkspace, err := parseStoredID("workspace", tagWorkspace)
		if err != nil {
			return err
		}
		if !revision.Valid || !platform.Revision(revision.Int64).Valid() {
			return platform.NewValidation("tag", "invalid_revision", "stored tag revision is invalid")
		}
		tag := todo.Tag{
			ID:            parsedID,
			WorkspaceID:   parsedWorkspace,
			Name:          name.String,
			NormalizedKey: key.String,
			CategoryName:  categoryName.String,
			CategoryKey:   categoryKey.String,
			Color:         color.String,
			Revision:      platform.Revision(revision.Int64),
			CreatedAt:     platform.TimeFromMillis(createdAt.Int64),
			UpdatedAt:     platform.TimeFromMillis(updatedAt.Int64),
		}
		if position, ok := index[todoID.String]; ok {
			items[position].Tags = append(items[position].Tags, tag)
		}
	}
	if err := rows.Err(); err != nil {
		return fault.Wrap(err, "iterate Todo tags")
	}
	return nil
}

func attachLinks(ctx context.Context, q Queryer, workspaceID platform.ID, items []todo.Todo) error {
	if len(items) == 0 {
		return nil
	}
	index := make(map[string]int, len(items))
	placeholders := make([]string, 0, len(items))
	args := make([]any, 0, len(items)+1)
	args = append(args, workspaceID.String())
	for i := range items {
		items[i].Links = []todo.Link{}
		index[items[i].ID.String()] = i
		placeholders = append(placeholders, "?")
		args = append(args, items[i].ID.String())
	}
	query := `SELECT ` + linkColumns + `
		FROM todo_links
		WHERE workspace_id = ? AND todo_id IN (` + strings.Join(placeholders, ",") + `)
		ORDER BY todo_id, created_at_ms, id`
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return fault.Wrap(err, "query Todo links")
	}
	defer rows.Close()

	for rows.Next() {
		link, err := scanLink(rows)
		if err != nil {
			return fault.Wrap(err, "scan Todo link")
		}
		if position, ok := index[link.TodoID.String()]; ok {
			items[position].Links = append(items[position].Links, link)
		}
	}
	if err := rows.Err(); err != nil {
		return fault.Wrap(err, "iterate Todo links")
	}
	return nil
}

func loadTodoTags(ctx context.Context, q Queryer, workspaceID, todoID platform.ID) ([]todo.Tag, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT tg.id, tg.workspace_id, tg.name, tg.normalized_key,
		        tg.category_name, tg.category_key, tg.color, tg.revision, tg.created_at_ms, tg.updated_at_ms
		 FROM todo_tags tt
		 JOIN tags tg ON tg.workspace_id = tt.workspace_id AND tg.id = tt.tag_id
		 WHERE tt.workspace_id = ? AND tt.todo_id = ?
		 ORDER BY tg.sort_order, tg.name COLLATE NOCASE, tg.name, tg.id`,
		workspaceID.String(),
		todoID.String(),
	)
	if err != nil {
		return nil, fault.Wrap(err, "query Todo tags")
	}
	defer rows.Close()

	tags := []todo.Tag{}
	for rows.Next() {
		tag, err := scanTag(rows)
		if err != nil {
			return nil, fault.Wrap(err, "scan Todo tag")
		}
		tags = append(tags, tag)
	}
	if err := rows.Err(); err != nil {
		return nil, fault.Wrap(err, "iterate Todo tags")
	}
	return tags, nil
}

func validateOwnerTx(ctx context.Context, tx *sql.Tx, workspaceID platform.ID, ownerID *platform.ID) error {
	if ownerID == nil {
		return nil
	}
	var memberStatus, userStatus string
	var deletedAt sql.NullInt64
	err := tx.QueryRowContext(
		ctx,
		`SELECT wm.status, u.status, u.deleted_at_ms
		 FROM workspace_members wm
		 JOIN users u ON u.id = wm.user_id
		 WHERE wm.workspace_id = ? AND wm.user_id = ?`,
		workspaceID.String(),
		ownerID.String(),
	).Scan(&memberStatus, &userStatus, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return platform.NewValidation("owner_user_id", "not_member", "owner must be an active workspace member")
	}
	if err != nil {
		return fault.Wrap(err, "validate Todo owner")
	}
	if memberStatus != string(identity.MemberActive) || userStatus != string(identity.UserActive) || deletedAt.Valid {
		return platform.NewValidation("owner_user_id", "inactive_member", "owner must be an active workspace member")
	}
	return nil
}

func insertActivityTx(ctx context.Context, tx *sql.Tx, activity todo.Activity) error {
	if err := todo.ValidateActivity(activity); err != nil {
		return err
	}
	var data any
	if len(activity.Data) > 0 {
		data = string(activity.Data)
	}
	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO todo_activities
		 (id, workspace_id, todo_id, kind, actor_type, actor_id, body, data, created_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		activity.ID.String(),
		activity.WorkspaceID.String(),
		activity.TodoID.String(),
		string(activity.Kind),
		string(activity.Actor.Type),
		activity.Actor.ID,
		stringArg(activity.Body),
		data,
		platform.UnixMillis(activity.CreatedAt),
	)
	if err != nil {
		return fault.Wrap(err, "insert Todo activity")
	}
	return nil
}

func insertOutboxTx(ctx context.Context, tx *sql.Tx, event outbox.Event) (outbox.Event, error) {
	if err := event.Validate(); err != nil {
		return outbox.Event{}, fault.Wrap(err, "validate outbox event")
	}
	sequence, err := nextOutboxSequenceTx(ctx, tx, event.WorkspaceID)
	if err != nil {
		return outbox.Event{}, err
	}
	var workspaceID any
	if event.WorkspaceID != nil {
		workspaceID = event.WorkspaceID.String()
	}
	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO outbox_events
		 (sequence, id, workspace_id, topic, aggregate_type, aggregate_id, payload, event_version,
		  status, attempts, occurred_at_ms, available_at_ms, published_at_ms, created_at_ms, updated_at_ms)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		sequence,
		event.ID.String(),
		workspaceID,
		event.Topic,
		event.AggregateType,
		event.AggregateID,
		string(event.Payload),
		event.EventVersion,
		string(event.Status),
		event.Attempts,
		platform.UnixMillis(event.OccurredAt),
		platform.UnixMillis(event.AvailableAt),
		timeArg(event.PublishedAt),
		platform.UnixMillis(event.CreatedAt),
		platform.UnixMillis(event.UpdatedAt),
	); err != nil {
		return outbox.Event{}, fault.Wrap(err, "insert outbox event")
	}
	event.Sequence = sequence
	return event, nil
}

func nextOutboxSequenceTx(ctx context.Context, tx *sql.Tx, workspaceID *platform.ID) (int64, error) {
	query := `SELECT COALESCE(MAX(sequence), 0) + 1 FROM outbox_events WHERE workspace_id = ?`
	var args []any
	if workspaceID != nil {
		args = append(args, workspaceID.String())
	} else {
		query = `SELECT COALESCE(MAX(sequence), 0) + 1 FROM outbox_events WHERE workspace_id IS NULL`
	}
	var sequence int64
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&sequence); err != nil {
		return 0, fault.Wrap(err, "allocate outbox event sequence")
	}
	if sequence <= 0 {
		return 0, platform.NewValidation("sequence", "invalid", "outbox event sequence must be positive")
	}
	return sequence, nil
}

func refreshTodoFTSTx(ctx context.Context, tx *sql.Tx, workspaceID, todoID platform.ID) error {
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM todo_fts WHERE workspace_id = ? AND todo_id = ?`,
		workspaceID.String(),
		todoID.String(),
	); err != nil {
		return fault.Wrap(err, "delete Todo FTS projection")
	}

	var title, note, nextAction, acceptance sql.NullString
	err := tx.QueryRowContext(
		ctx,
		`SELECT title, COALESCE(note, ''), COALESCE(next_action, ''), COALESCE(acceptance_criteria, '')
		 FROM todos
		 WHERE workspace_id = ? AND id = ? AND deleted_at_ms IS NULL`,
		workspaceID.String(),
		todoID.String(),
	).Scan(&title, &note, &nextAction, &acceptance)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fault.Wrap(err, "load Todo for FTS projection")
	}

	tags, err := loadTodoTags(ctx, tx, workspaceID, todoID)
	if err != nil {
		return err
	}
	tagTerms := make([]string, 0, len(tags))
	for _, tag := range tags {
		term := todo.SearchText(tag.Name)
		if term != "" {
			tagTerms = append(tagTerms, term)
		}
	}

	_, err = tx.ExecContext(
		ctx,
		`INSERT INTO todo_fts
		 (workspace_id, todo_id, title, note, next_action, acceptance_criteria, tags)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		workspaceID.String(),
		todoID.String(),
		todo.SearchText(title.String),
		todo.SearchText(note.String),
		todo.SearchText(nextAction.String),
		todo.SearchText(acceptance.String),
		strings.Join(tagTerms, " "),
	)
	if err != nil {
		return fault.Wrap(err, "insert Todo FTS projection")
	}
	return nil
}

func rebuildSearchTx(ctx context.Context, tx *sql.Tx, workspaceID *platform.ID) error {
	if workspaceID != nil {
		if _, err := tx.ExecContext(ctx, `DELETE FROM todo_fts WHERE workspace_id = ?`, workspaceID.String()); err != nil {
			return fault.Wrap(err, "clear workspace FTS projection")
		}
	} else {
		if _, err := tx.ExecContext(ctx, `DELETE FROM todo_fts`); err != nil {
			return fault.Wrap(err, "clear FTS projection")
		}
	}

	query := `SELECT id, workspace_id FROM todos WHERE deleted_at_ms IS NULL`
	args := []any{}
	if workspaceID != nil {
		query += ` AND workspace_id = ?`
		args = append(args, workspaceID.String())
	}
	query += ` ORDER BY workspace_id, id`
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return fault.Wrap(err, "list Todos for FTS rebuild")
	}
	type todoRef struct {
		id          platform.ID
		workspaceID platform.ID
	}
	refs := make([]todoRef, 0)
	for rows.Next() {
		var id, workspace sql.NullString
		if err := rows.Scan(&id, &workspace); err != nil {
			_ = rows.Close()
			return fault.Wrap(err, "scan Todo for FTS rebuild")
		}
		parsedID, err := parseStoredID("todo", id)
		if err != nil {
			_ = rows.Close()
			return err
		}
		parsedWorkspace, err := parseStoredID("workspace", workspace)
		if err != nil {
			_ = rows.Close()
			return err
		}
		refs = append(refs, todoRef{id: parsedID, workspaceID: parsedWorkspace})
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fault.Wrap(err, "iterate Todos for FTS rebuild")
	}
	if err := rows.Close(); err != nil {
		return fault.Wrap(err, "close FTS rebuild rows")
	}

	for _, ref := range refs {
		if err := refreshTodoFTSTx(ctx, tx, ref.workspaceID, ref.id); err != nil {
			return err
		}
	}
	return nil
}

func activeTodoIDsForTag(ctx context.Context, q Queryer, workspaceID, tagID platform.ID) ([]platform.ID, error) {
	rows, err := q.QueryContext(
		ctx,
		`SELECT DISTINCT tt.todo_id
		 FROM todo_tags tt
		 JOIN todos t ON t.workspace_id = tt.workspace_id AND t.id = tt.todo_id
		 WHERE tt.workspace_id = ? AND tt.tag_id = ? AND t.deleted_at_ms IS NULL
		 ORDER BY tt.todo_id`,
		workspaceID.String(),
		tagID.String(),
	)
	if err != nil {
		return nil, fault.Wrap(err, "list Todos affected by tag")
	}
	defer rows.Close()

	ids := make([]platform.ID, 0)
	for rows.Next() {
		var raw sql.NullString
		if err := rows.Scan(&raw); err != nil {
			return nil, fault.Wrap(err, "scan Todo affected by tag")
		}
		id, err := parseStoredID("todo", raw)
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fault.Wrap(err, "iterate Todos affected by tag")
	}
	return ids, nil
}

func generateID(ids platform.Generator, label string) (platform.ID, error) {
	if ids == nil {
		return "", platform.NewValidation("id", "unconfigured", "ID generator is required")
	}
	id, err := ids.NewID()
	if err != nil {
		return "", fault.Wrap(err, "generate "+label)
	}
	if !id.Valid() {
		return "", platform.NewValidation("id", "invalid", label+" must be a canonical ULID")
	}
	return id, nil
}
