package todo

import (
	"context"
	"encoding/json"
	"sort"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// Service applies Todo and tag-aware Todo use cases over a repository.
type Service struct {
	repo  Repository
	ids   platform.Generator
	clock platform.Clock
}

// NewService creates a Todo use-case service.
func NewService(repo Repository, ids platform.Generator, clock platform.Clock) *Service {
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &Service{repo: repo, ids: ids, clock: clock}
}

// Create validates and atomically creates a Todo with normalized tags.
func (s *Service) Create(ctx context.Context, principal identity.Principal, input CreateInput) (Todo, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, err
	}
	if s == nil || s.repo == nil || s.ids == nil {
		return Todo{}, platform.NewValidation("service", "unconfigured", "Todo service dependencies are required")
	}

	now := platform.NormalizeTime(s.clock.Now())
	title, err := normalizeTitle(input.Title)
	if err != nil {
		return Todo{}, err
	}
	status := input.Status
	if status == "" {
		status = StatusOpen
	}
	var statusLabel *StatusLabel
	var statusLabelID *platform.ID
	if input.StatusLabelID != nil {
		id, err := canonicalID("status_label_id", *input.StatusLabelID)
		if err != nil {
			return Todo{}, err
		}
		label, err := s.repo.GetStatusLabel(ctx, principal.WorkspaceID(), id)
		if err != nil {
			return Todo{}, err
		}
		if label.ArchivedAt != nil {
			return Todo{}, platform.NewValidation("status_label_id", "archived", "archived status labels cannot be used")
		}
		if input.Status != "" && input.Status != label.Bucket {
			return Todo{}, platform.NewValidation("status_label_id", "bucket_mismatch", "status_label_id does not belong to status")
		}
		status = label.Bucket
		statusLabelID = &id
		statusLabel = &label
	}
	if err := ValidateStatus(status); err != nil {
		return Todo{}, err
	}
	if status.IsClosed() {
		return Todo{}, platform.NewValidation("status", "closed_on_create", "new Todos cannot start in a closed status")
	}
	note, err := normalizeOptionalText("note", input.Note, 0)
	if err != nil {
		return Todo{}, err
	}
	nextAction, err := normalizeOptionalText("next_action", input.NextAction, maxShortTextRunes)
	if err != nil {
		return Todo{}, err
	}
	acceptance, err := normalizeOptionalText("acceptance_criteria", input.AcceptanceCriteria, 0)
	if err != nil {
		return Todo{}, err
	}
	statusReason, err := normalizeOptionalText("status_reason", input.StatusReason, maxShortTextRunes)
	if err != nil {
		return Todo{}, err
	}
	if input.Priority != nil && !input.Priority.Valid() {
		return Todo{}, platform.NewValidation("priority", "invalid", "priority must be P0, P1, P2, or P3")
	}
	priority := clonePriority(input.Priority)
	due, err := NormalizeDue(input.Due)
	if err != nil {
		return Todo{}, err
	}
	remindAt, err := normalizeRemindAt(input.RemindAt)
	if err != nil {
		return Todo{}, err
	}
	source, err := normalizeSource(input.Source)
	if err != nil {
		return Todo{}, err
	}
	owner, err := normalizeOwner(input.OwnerUserID)
	if err != nil {
		return Todo{}, err
	}

	parsedTags, err := normalizeTagNames(input.TagNames)
	if err != nil {
		return Todo{}, err
	}
	allowTagCreation := canManageTags(principal.Actor)
	if len(parsedTags) > 0 && !allowTagCreation {
		keys := make([]string, 0, len(parsedTags))
		for _, tag := range parsedTags {
			keys = append(keys, tag.NormalizedKey)
		}
		missing, err := s.repo.MissingTagKeys(ctx, principal.WorkspaceID(), keys)
		if err != nil {
			return Todo{}, err
		}
		if len(missing) > 0 {
			return Todo{}, platform.NewForbidden("only user or system actors can create tags; attach existing tags instead")
		}
	}
	tagSpecs, err := s.prepareTagSpecs(principal, parsedTags, now)
	if err != nil {
		return Todo{}, err
	}

	todoID, err := s.newID("Todo ID")
	if err != nil {
		return Todo{}, err
	}
	activityID, err := s.newID("Todo activity ID")
	if err != nil {
		return Todo{}, err
	}
	eventID, err := s.newID("Todo outbox event ID")
	if err != nil {
		return Todo{}, err
	}

	todo := Todo{
		ID:                 todoID,
		WorkspaceID:        principal.WorkspaceID(),
		OwnerUserID:        owner,
		Title:              title,
		Note:               note,
		NextAction:         nextAction,
		AcceptanceCriteria: acceptance,
		Status:             status,
		StatusLabelID:      statusLabelID,
		StatusLabel:        statusLabel,
		StatusReason:       statusReason,
		Priority:           priority,
		Due:                due,
		RemindAt:           remindAt,
		Source:             source,
		CreatedBy:          principal.Actor,
		Revision:           platform.InitialRevision,
		CreatedAt:          now,
		UpdatedAt:          now,
	}
	if err := ValidateTodo(todo); err != nil {
		return Todo{}, err
	}

	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      todoID,
		Kind:        ActivityCreated,
		Actor:       principal.Actor,
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return Todo{}, err
	}

	event, err := makeTodoEvent(
		eventID,
		todo,
		activityID,
		outbox.TopicTodoCreated,
		nil,
		nil,
		principal.Actor,
		now,
	)
	if err != nil {
		return Todo{}, err
	}

	created, err := s.repo.Create(ctx, CreateParams{
		WorkspaceID:      principal.WorkspaceID(),
		Todo:             todo,
		TagSpecs:         tagSpecs,
		Activity:         activity,
		Event:            event,
		Now:              now,
		AllowTagCreation: allowTagCreation,
	})
	if err != nil {
		return Todo{}, err
	}
	return created, nil
}

// QuickCreate parses #tags from text and atomically creates the Todo and tags.
func (s *Service) QuickCreate(ctx context.Context, principal identity.Principal, text string) (Todo, error) {
	parsed, err := ParseQuickCreate(text)
	if err != nil {
		return Todo{}, err
	}
	tagNames := make([]string, 0, len(parsed.Tags))
	for _, tag := range parsed.Tags {
		tagNames = append(tagNames, tag.Name)
	}
	return s.Create(ctx, principal, CreateInput{
		Title:    parsed.Title,
		TagNames: tagNames,
		Source:   Source{Type: SourceManual},
	})
}

// Get returns one active Todo in the principal's workspace.
func (s *Service) Get(ctx context.Context, principal identity.Principal, todoID platform.ID) (Todo, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, err
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, err
	}
	return s.repo.Get(ctx, principal.WorkspaceID(), id)
}

// Update applies a partial Todo update with optimistic revision locking.
func (s *Service) Update(ctx context.Context, principal identity.Principal, todoID platform.ID, expected platform.Revision, input UpdateInput) (Todo, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, err
	}
	if input.Source.Set {
		return Todo{}, platform.NewValidation("source", "immutable", "Todo creation source cannot be changed; use todo_links for mutable references")
	}
	if !hasAnyUpdate(input) {
		return Todo{}, platform.NewValidation("patch", "empty", "at least one field must be set")
	}
	if !expected.Valid() {
		return Todo{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, err
	}

	current, err := s.repo.Get(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return Todo{}, err
	}
	if current.Revision != expected {
		return Todo{}, platform.NewRevisionConflict(expected, current.Revision)
	}

	now := platform.NormalizeTime(s.clock.Now())
	updated := current
	changed := make([]string, 0, 8)
	statusChanged := false
	oldStatus := current.Status
	var replaceTags *[]platform.ID

	if input.Title.Set {
		title, err := normalizeTitle(input.Title.Value)
		if err != nil {
			return Todo{}, err
		}
		updated.Title = title
		changed = append(changed, "title")
	}
	if input.Note.Set {
		note, err := normalizeOptionalText("note", input.Note.Value, 0)
		if err != nil {
			return Todo{}, err
		}
		updated.Note = note
		changed = append(changed, "note")
	}
	if input.NextAction.Set {
		value, err := normalizeOptionalText("next_action", input.NextAction.Value, maxShortTextRunes)
		if err != nil {
			return Todo{}, err
		}
		updated.NextAction = value
		changed = append(changed, "next_action")
	}
	if input.AcceptanceCriteria.Set {
		value, err := normalizeOptionalText("acceptance_criteria", input.AcceptanceCriteria.Value, 0)
		if err != nil {
			return Todo{}, err
		}
		updated.AcceptanceCriteria = value
		changed = append(changed, "acceptance_criteria")
	}
	if input.StatusReason.Set {
		value, err := normalizeOptionalText("status_reason", input.StatusReason.Value, maxShortTextRunes)
		if err != nil {
			return Todo{}, err
		}
		updated.StatusReason = value
		changed = append(changed, "status_reason")
	}
	if input.Priority.Set {
		priority := input.Priority.Value
		if priority != nil && !priority.Valid() {
			return Todo{}, platform.NewValidation("priority", "invalid", "priority must be P0, P1, P2, or P3")
		}
		updated.Priority = clonePriority(priority)
		changed = append(changed, "priority")
	}
	if input.Due.Set {
		due, err := NormalizeDue(input.Due.Value)
		if err != nil {
			return Todo{}, err
		}
		updated.Due = due
		changed = append(changed, "due")
	}
	if input.RemindAt.Set {
		remindAt, err := normalizeRemindAt(input.RemindAt.Value)
		if err != nil {
			return Todo{}, err
		}
		updated.RemindAt = remindAt
		changed = append(changed, "remind_at")
	}
	if input.OwnerUserID.Set {
		owner, err := normalizeOwner(input.OwnerUserID.Value)
		if err != nil {
			return Todo{}, err
		}
		updated.OwnerUserID = owner
		changed = append(changed, "owner_user_id")
	}
	if input.Tags.Set {
		tagIDs, err := normalizeTagIDs(input.Tags.Value)
		if err != nil {
			return Todo{}, err
		}
		replaceTags = &tagIDs
		changed = append(changed, "tags")
	}
	if input.Status.Set || input.StatusLabelID.Set {
		nextStatus := updated.Status
		nextLabelID := updated.StatusLabelID
		nextLabel := updated.StatusLabel
		if input.Status.Set {
			status := input.Status.Value
			if err := ValidateStatus(status); err != nil {
				return Todo{}, err
			}
			nextStatus = status
			nextLabelID = nil
			nextLabel = nil
		}
		if input.StatusLabelID.Set {
			if input.StatusLabelID.Value == nil {
				nextLabelID = nil
				nextLabel = nil
			} else {
				labelID, err := canonicalID("status_label_id", *input.StatusLabelID.Value)
				if err != nil {
					return Todo{}, err
				}
				label, err := s.repo.GetStatusLabel(ctx, principal.WorkspaceID(), labelID)
				if err != nil {
					return Todo{}, err
				}
				if label.ArchivedAt != nil {
					return Todo{}, platform.NewValidation("status_label_id", "archived", "archived status labels cannot be used")
				}
				if input.Status.Set && input.Status.Value != label.Bucket {
					return Todo{}, platform.NewValidation("status_label_id", "bucket_mismatch", "status_label_id does not belong to status")
				}
				nextStatus = label.Bucket
				nextLabelID = &labelID
				nextLabel = &label
			}
		}
		if err := ValidateStatus(nextStatus); err != nil {
			return Todo{}, err
		}
		if (current.Status.IsClosed() || nextStatus.IsClosed()) && !canManageLifecycle(principal.Actor) {
			return Todo{}, platform.NewForbidden("only a user or explicit system action can change a closed-state Todo")
		}
		if current.Status.IsClosed() && !nextStatus.IsClosed() {
			return Todo{}, platform.NewInvalidTransition(string(current.Status), string(nextStatus), "reopen the Todo instead of changing a closed status back to active")
		}
		if nextStatus.IsClosed() && !current.Status.IsClosed() {
			closedAt := now
			updated.ClosedAt = &closedAt
		} else if nextStatus.IsClosed() {
			if updated.ClosedAt == nil {
				closedAt := now
				updated.ClosedAt = &closedAt
			}
		} else {
			updated.ClosedAt = nil
		}
		updated.Status = nextStatus
		updated.StatusLabelID = nextLabelID
		updated.StatusLabel = nextLabel
		statusChanged = nextStatus != oldStatus || !sameOptionalID(nextLabelID, current.StatusLabelID)
		if input.Status.Set || nextStatus != oldStatus {
			changed = append(changed, "status")
		}
		if input.StatusLabelID.Set || !sameOptionalID(nextLabelID, current.StatusLabelID) {
			changed = append(changed, "status_label_id")
		}
	}

	sort.Strings(changed)
	updated.Revision = current.Revision.Next()
	updated.UpdatedAt = now
	if err := ValidateTodo(updated); err != nil {
		return Todo{}, err
	}

	activityKind := ActivityUpdated
	eventTopic := outbox.TopicTodoUpdated
	switch {
	case statusChanged && updated.Status == StatusDone:
		activityKind = ActivityCompleted
		eventTopic = outbox.TopicTodoCompleted
	case statusChanged:
		activityKind = ActivityStatusChanged
	case input.Tags.Set && len(changed) == 1:
		activityKind = ActivityTagsChanged
		eventTopic = outbox.TopicTodoTagsReplaced
	}

	activityID, err := s.newID("Todo activity ID")
	if err != nil {
		return Todo{}, err
	}
	activityData, err := json.Marshal(map[string]any{"changed_fields": changed})
	if err != nil {
		return Todo{}, fault.Wrap(err, "encode Todo activity data")
	}
	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      updated.ID,
		Kind:        activityKind,
		Actor:       principal.Actor,
		Data:        activityData,
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return Todo{}, err
	}

	eventID, err := s.newID("Todo outbox event ID")
	if err != nil {
		return Todo{}, err
	}
	event, err := makeTodoEvent(eventID, updated, activityID, eventTopic, changed, tagIDsIfSet(replaceTags), principal.Actor, now)
	if err != nil {
		return Todo{}, err
	}

	events := []outbox.Event{event}
	if input.Tags.Set && eventTopic != outbox.TopicTodoTagsReplaced {
		extraID, err := s.newID("Todo tag outbox event ID")
		if err != nil {
			return Todo{}, err
		}
		extra, err := makeTodoTagsEvent(extraID, updated, *replaceTags, principal.Actor, now)
		if err != nil {
			return Todo{}, err
		}
		events = append(events, extra)
	}

	saved, err := s.repo.Save(ctx, SaveParams{
		WorkspaceID:      principal.WorkspaceID(),
		ExpectedRevision: expected,
		Todo:             updated,
		Activity:         activity,
		Event:            events[0],
		ExtraEvents:      events[1:],
		ReplaceTags:      replaceTags,
		Now:              now,
	})
	if err != nil {
		return Todo{}, err
	}
	return saved, nil
}

// ReplaceTags replaces a Todo's tag associations using optimistic locking.
func (s *Service) ReplaceTags(ctx context.Context, principal identity.Principal, todoID platform.ID, expected platform.Revision, tagIDs []platform.ID) (Todo, error) {
	return s.Update(ctx, principal, todoID, expected, UpdateInput{Tags: Some(tagIDs)})
}

// Complete marks an active Todo done.
func (s *Service) Complete(ctx context.Context, principal identity.Principal, todoID platform.ID, expected platform.Revision) (Todo, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, err
	}
	if !canManageLifecycle(principal.Actor) {
		return Todo{}, platform.NewForbidden("only a user, system, or authorized MCP client can complete a Todo")
	}
	if !expected.Valid() {
		return Todo{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, err
	}
	current, err := s.repo.Get(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return Todo{}, err
	}
	if current.Revision != expected {
		return Todo{}, platform.NewRevisionConflict(expected, current.Revision)
	}
	if current.Status.IsClosed() {
		return Todo{}, platform.NewInvalidTransition(string(current.Status), string(StatusDone), "only an active Todo can be completed")
	}

	now := platform.NormalizeTime(s.clock.Now())
	updated := current
	updated.Status = StatusDone
	updated.StatusLabelID = nil
	updated.StatusLabel = nil
	closedAt := now
	updated.ClosedAt = &closedAt
	updated.Revision = current.Revision.Next()
	updated.UpdatedAt = now
	if err := ValidateTodo(updated); err != nil {
		return Todo{}, err
	}

	activityID, err := s.newID("Todo activity ID")
	if err != nil {
		return Todo{}, err
	}
	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      updated.ID,
		Kind:        ActivityCompleted,
		Actor:       principal.Actor,
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return Todo{}, err
	}
	eventID, err := s.newID("Todo outbox event ID")
	if err != nil {
		return Todo{}, err
	}
	event, err := makeTodoEvent(eventID, updated, activityID, outbox.TopicTodoCompleted, []string{"status"}, nil, principal.Actor, now)
	if err != nil {
		return Todo{}, err
	}

	return s.repo.Save(ctx, SaveParams{
		WorkspaceID:      principal.WorkspaceID(),
		ExpectedRevision: expected,
		Todo:             updated,
		Activity:         activity,
		Event:            event,
		Now:              now,
	})
}

// Reopen returns a done or canceled Todo to open.
func (s *Service) Reopen(ctx context.Context, principal identity.Principal, todoID platform.ID, expected platform.Revision) (Todo, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, err
	}
	if !canManageLifecycle(principal.Actor) {
		return Todo{}, platform.NewForbidden("only a user, system, or authorized MCP client can reopen a Todo")
	}
	if !expected.Valid() {
		return Todo{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, err
	}
	current, err := s.repo.Get(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return Todo{}, err
	}
	if current.Revision != expected {
		return Todo{}, platform.NewRevisionConflict(expected, current.Revision)
	}
	if !current.Status.IsClosed() {
		return Todo{}, platform.NewInvalidTransition(string(current.Status), string(StatusOpen), "only a closed Todo can be reopened")
	}

	now := platform.NormalizeTime(s.clock.Now())
	updated := current
	updated.Status = StatusOpen
	updated.StatusLabelID = nil
	updated.StatusLabel = nil
	updated.ClosedAt = nil
	updated.Revision = current.Revision.Next()
	updated.UpdatedAt = now
	if err := ValidateTodo(updated); err != nil {
		return Todo{}, err
	}

	activityID, err := s.newID("Todo activity ID")
	if err != nil {
		return Todo{}, err
	}
	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      updated.ID,
		Kind:        ActivityReopened,
		Actor:       principal.Actor,
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return Todo{}, err
	}
	eventID, err := s.newID("Todo outbox event ID")
	if err != nil {
		return Todo{}, err
	}
	event, err := makeTodoEvent(eventID, updated, activityID, outbox.TopicTodoReopened, nil, nil, principal.Actor, now)
	if err != nil {
		return Todo{}, err
	}

	return s.repo.Save(ctx, SaveParams{
		WorkspaceID:      principal.WorkspaceID(),
		ExpectedRevision: expected,
		Todo:             updated,
		Activity:         activity,
		Event:            event,
		Now:              now,
	})
}

// Delete soft-deletes a Todo and removes it from active read models.
func (s *Service) Delete(ctx context.Context, principal identity.Principal, todoID platform.ID, expected platform.Revision) error {
	if err := validatePrincipal(principal); err != nil {
		return err
	}
	if !canDeleteTodo(principal.Actor) {
		return platform.NewForbidden("only a user or explicit system action can delete a Todo")
	}
	if !expected.Valid() {
		return platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return err
	}
	current, err := s.repo.Get(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return err
	}
	if current.Revision != expected {
		return platform.NewRevisionConflict(expected, current.Revision)
	}

	now := platform.NormalizeTime(s.clock.Now())
	updated := current
	deletedAt := now
	updated.DeletedAt = &deletedAt
	updated.Revision = current.Revision.Next()
	updated.UpdatedAt = now
	if err := ValidateTodo(updated); err != nil {
		return err
	}

	activityID, err := s.newID("Todo activity ID")
	if err != nil {
		return err
	}
	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      updated.ID,
		Kind:        ActivityDeleted,
		Actor:       principal.Actor,
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return err
	}
	eventID, err := s.newID("Todo outbox event ID")
	if err != nil {
		return err
	}
	event, err := makeTodoEvent(eventID, updated, activityID, outbox.TopicTodoDeleted, nil, nil, principal.Actor, now)
	if err != nil {
		return err
	}

	_, err = s.repo.Delete(ctx, DeleteParams{
		WorkspaceID:      principal.WorkspaceID(),
		TodoID:           id,
		ExpectedRevision: expected,
		Todo:             updated,
		Activity:         activity,
		Event:            event,
		Now:              now,
	})
	return err
}

// AddActivity appends a user comment and bumps the Todo revision.
func (s *Service) AddActivity(ctx context.Context, principal identity.Principal, todoID platform.ID, expected platform.Revision, input AddActivityInput) (Todo, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, err
	}
	if !includeActor(principal.Actor) {
		return Todo{}, platform.NewForbidden("Agent and routine activities are not available in the first release")
	}
	if !expected.Valid() {
		return Todo{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if input.Kind != "" && input.Kind != ActivityComment {
		return Todo{}, platform.NewValidation("kind", "invalid", "only comment activities can be added directly")
	}
	body := strings.TrimSpace(input.Body)
	if body == "" {
		return Todo{}, platform.NewValidation("body", "required", "activity body is required")
	}
	if err := validateOptionalText("body", &body, 0); err != nil {
		return Todo{}, err
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, err
	}
	current, err := s.repo.Get(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return Todo{}, err
	}
	if current.Revision != expected {
		return Todo{}, platform.NewRevisionConflict(expected, current.Revision)
	}

	now := platform.NormalizeTime(s.clock.Now())
	updated := current
	updated.Revision = current.Revision.Next()
	updated.UpdatedAt = now
	if err := ValidateTodo(updated); err != nil {
		return Todo{}, err
	}

	activityID, err := s.newID("Todo activity ID")
	if err != nil {
		return Todo{}, err
	}
	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      updated.ID,
		Kind:        ActivityComment,
		Actor:       principal.Actor,
		Body:        &body,
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return Todo{}, err
	}
	eventID, err := s.newID("Todo outbox event ID")
	if err != nil {
		return Todo{}, err
	}
	payload := outbox.ActivityEventPayload{
		WorkspaceID: principal.WorkspaceID().String(),
		TodoID:      updated.ID.String(),
		Revision:    updated.Revision,
		ActivityID:  activityID.String(),
		Kind:        string(ActivityComment),
		ActorType:   string(principal.Actor.Type),
		ActorID:     principal.Actor.ID,
	}
	workspaceID := principal.WorkspaceID()
	event, err := outbox.NewEvent(
		eventID,
		&workspaceID,
		outbox.TopicTodoActivityAdded,
		outbox.AggregateTodo,
		updated.ID.String(),
		payload,
		now,
	)
	if err != nil {
		return Todo{}, fault.Wrap(err, "create Todo activity event")
	}

	return s.repo.Save(ctx, SaveParams{
		WorkspaceID:      principal.WorkspaceID(),
		ExpectedRevision: expected,
		Todo:             updated,
		Activity:         activity,
		Event:            event,
		Now:              now,
	})
}

// ListActivities returns bounded, workspace-scoped activity records for one active Todo.
func (s *Service) ListActivities(ctx context.Context, principal identity.Principal, todoID platform.ID, limit int) ([]Activity, error) {
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return nil, err
	}
	if limit == 0 {
		limit = DefaultActivityListLimit
	}
	if limit < 1 || limit > MaxActivityListLimit {
		return nil, platform.NewValidation("limit", "out_of_range", "limit must be between 1 and 200")
	}
	return s.repo.ListActivities(ctx, principal.WorkspaceID(), id, limit)
}

// List returns a stable, cursor-paginated Todo page for the supplied filters.
func (s *Service) List(ctx context.Context, principal identity.Principal, input ListInput) (Page, error) {
	if err := validatePrincipal(principal); err != nil {
		return Page{}, err
	}
	query, err := normalizeListInput(principal.WorkspaceID(), input)
	if err != nil {
		return Page{}, err
	}
	if input.Cursor != "" {
		cursor, err := decodeCursor(input.Cursor, query)
		if err != nil {
			return Page{}, err
		}
		query.Cursor = cursor
	}

	result, err := s.repo.List(ctx, query)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: result.Items, HasMore: result.HasMore}
	if result.HasMore && len(result.Items) > 0 {
		cursor, err := encodeCursor(query, result.Items[len(result.Items)-1])
		if err != nil {
			return Page{}, err
		}
		page.NextCursor = cursor
	}
	return page, nil
}

// RebuildSearch rebuilds the workspace FTS projection from authoritative tables.
func (s *Service) RebuildSearch(ctx context.Context, principal identity.Principal) error {
	if err := validatePrincipal(principal); err != nil {
		return err
	}
	workspaceID := principal.WorkspaceID()
	return s.repo.RebuildSearch(ctx, &workspaceID)
}

func (s *Service) prepareTagSpecs(principal identity.Principal, parsed []ParsedTag, now time.Time) ([]TagSpec, error) {
	if len(parsed) == 0 {
		return nil, nil
	}
	specs := make([]TagSpec, 0, len(parsed))
	for _, tag := range parsed {
		color, err := RandomTagColor()
		if err != nil {
			return nil, fault.Wrap(err, "choose tag color")
		}
		candidateID, err := s.newID("tag ID")
		if err != nil {
			return nil, err
		}
		eventID, err := s.newID("tag creation event ID")
		if err != nil {
			return nil, err
		}
		payload := outbox.TagEventPayload{
			WorkspaceID:   principal.WorkspaceID().String(),
			TagID:         candidateID.String(),
			Name:          tag.Name,
			NormalizedKey: tag.NormalizedKey,
			CategoryName:  tag.CategoryName,
			Color:         color,
			ActorType:     string(principal.Actor.Type),
			ActorID:       principal.Actor.ID,
		}
		workspaceID := principal.WorkspaceID()
		event, err := outbox.NewEvent(
			eventID,
			&workspaceID,
			outbox.TopicTagCreated,
			outbox.AggregateTag,
			candidateID.String(),
			payload,
			now,
		)
		if err != nil {
			return nil, fault.Wrap(err, "create tag event")
		}
		specs = append(specs, TagSpec{
			Name:          tag.Name,
			NormalizedKey: tag.NormalizedKey,
			CategoryName:  tag.CategoryName,
			CategoryKey:   tag.CategoryKey,
			Color:         color,
			ID:            candidateID,
			CreatedEvent:  &event,
		})
	}
	return specs, nil
}

func (s *Service) newID(label string) (platform.ID, error) {
	id, err := s.ids.NewID()
	if err != nil {
		return "", fault.Wrap(err, "generate "+label)
	}
	if !id.Valid() {
		return "", platform.NewValidation("id", "invalid", label+" must be a canonical ULID")
	}
	return id, nil
}

func validatePrincipal(principal identity.Principal) error {
	if err := principal.Validate(); err != nil {
		return err
	}
	return nil
}

func canonicalID(field string, id platform.ID) (platform.ID, error) {
	parsed, err := platform.ParseID(string(id))
	if err != nil {
		return "", platform.NewValidation(field, "invalid", field+" must be a canonical ULID")
	}
	return parsed, nil
}

func makeTodoEvent(
	eventID platform.ID,
	todo Todo,
	activityID platform.ID,
	topic string,
	changedFields []string,
	tagIDs []platform.ID,
	actor identity.Actor,
	at time.Time,
) (outbox.Event, error) {
	workspaceID := todo.WorkspaceID
	if topic == outbox.TopicTodoTagsReplaced {
		ids := make([]string, 0, len(tagIDs))
		for _, id := range tagIDs {
			ids = append(ids, id.String())
		}
		return outbox.NewEvent(
			eventID,
			&workspaceID,
			topic,
			outbox.AggregateTodo,
			todo.ID.String(),
			outbox.TodoTagsPayload{
				WorkspaceID: todo.WorkspaceID.String(),
				TodoID:      todo.ID.String(),
				Revision:    todo.Revision,
				TagIDs:      ids,
				ActorType:   string(actor.Type),
				ActorID:     actor.ID,
			},
			at,
		)
	}

	payload := outbox.TodoEventPayload{
		WorkspaceID:   todo.WorkspaceID.String(),
		TodoID:        todo.ID.String(),
		Revision:      todo.Revision,
		Status:        string(todo.Status),
		ActorType:     string(actor.Type),
		ActorID:       actor.ID,
		ActivityID:    activityID.String(),
		ChangedFields: append([]string(nil), changedFields...),
	}
	if todo.ClosedAt != nil {
		closedAt := platform.UnixMillis(*todo.ClosedAt)
		payload.ClosedAtMs = &closedAt
	}
	if len(tagIDs) > 0 {
		payload.TagIDs = make([]string, 0, len(tagIDs))
		for _, id := range tagIDs {
			payload.TagIDs = append(payload.TagIDs, id.String())
		}
	}
	return outbox.NewEvent(
		eventID,
		&workspaceID,
		topic,
		outbox.AggregateTodo,
		todo.ID.String(),
		payload,
		at,
	)
}

func makeTodoTagsEvent(eventID platform.ID, todo Todo, tagIDs []platform.ID, actor identity.Actor, at time.Time) (outbox.Event, error) {
	ids := make([]string, 0, len(tagIDs))
	for _, id := range tagIDs {
		ids = append(ids, id.String())
	}
	workspaceID := todo.WorkspaceID
	return outbox.NewEvent(
		eventID,
		&workspaceID,
		outbox.TopicTodoTagsReplaced,
		outbox.AggregateTodo,
		todo.ID.String(),
		outbox.TodoTagsPayload{
			WorkspaceID: todo.WorkspaceID.String(),
			TodoID:      todo.ID.String(),
			Revision:    todo.Revision,
			TagIDs:      ids,
			ActorType:   string(actor.Type),
			ActorID:     actor.ID,
		},
		at,
	)
}

func sameOptionalID(left, right *platform.ID) bool {
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}

func hasAnyUpdate(input UpdateInput) bool {
	return input.Title.Set ||
		input.Note.Set ||
		input.NextAction.Set ||
		input.AcceptanceCriteria.Set ||
		input.Status.Set ||
		input.StatusLabelID.Set ||
		input.StatusReason.Set ||
		input.Priority.Set ||
		input.Due.Set ||
		input.RemindAt.Set ||
		input.Source.Set ||
		input.OwnerUserID.Set ||
		input.Tags.Set
}

func normalizeTagIDs(ids []platform.ID) ([]platform.ID, error) {
	if len(ids) == 0 {
		return []platform.ID{}, nil
	}
	seen := make(map[platform.ID]struct{}, len(ids))
	out := make([]platform.ID, 0, len(ids))
	for _, raw := range ids {
		id, err := canonicalID("tag_id", raw)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out, nil
}

func clonePriority(value *Priority) *Priority {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func tagIDsIfSet(value *[]platform.ID) []platform.ID {
	if value == nil {
		return nil
	}
	return *value
}
