package todo

import (
	"context"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// LinkService applies generic Todo link use cases.
type LinkService struct {
	todos Repository
	links LinkRepository
	ids   platform.Generator
	clock platform.Clock
}

// NewLinkService creates a link service over Todo and link repositories.
func NewLinkService(todos Repository, links LinkRepository, ids platform.Generator, clock platform.Clock) *LinkService {
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &LinkService{todos: todos, links: links, ids: ids, clock: clock}
}

// GetDetail loads one Todo, its tags, and its links within a single read snapshot.
func (s *LinkService) GetDetail(ctx context.Context, principal identity.Principal, todoID platform.ID) (Todo, []Link, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, nil, err
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, nil, err
	}
	return s.links.GetTodoWithLinks(ctx, principal.WorkspaceID(), id)
}

// List returns links attached to one active Todo in the principal's workspace.
func (s *LinkService) List(ctx context.Context, principal identity.Principal, todoID platform.ID) ([]Link, error) {
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return nil, err
	}
	return s.links.ListLinks(ctx, principal.WorkspaceID(), id)
}

// Add attaches a generic link and atomically bumps the Todo revision with activity and outbox output.
func (s *LinkService) Add(ctx context.Context, principal identity.Principal, todoID platform.ID, expected platform.Revision, input AddLinkInput) (Todo, Link, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, Link{}, err
	}
	if !expected.Valid() {
		return Todo{}, Link{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, Link{}, err
	}
	normalized, err := normalizeAddLinkInput(input)
	if err != nil {
		return Todo{}, Link{}, err
	}
	current, err := s.todos.Get(ctx, principal.WorkspaceID(), id)
	if err != nil {
		return Todo{}, Link{}, err
	}
	if current.Revision != expected {
		return Todo{}, Link{}, platform.NewRevisionConflict(expected, current.Revision)
	}

	now := platform.NormalizeTime(s.clock.Now())
	updated := current
	updated.Revision = current.Revision.Next()
	updated.UpdatedAt = now
	if err := ValidateTodo(updated); err != nil {
		return Todo{}, Link{}, err
	}

	linkID, err := s.newID("Todo link ID")
	if err != nil {
		return Todo{}, Link{}, err
	}
	activityID, err := s.newID("Todo link activity ID")
	if err != nil {
		return Todo{}, Link{}, err
	}
	eventID, err := s.newID("Todo link outbox event ID")
	if err != nil {
		return Todo{}, Link{}, err
	}

	link := Link{
		ID:             linkID,
		WorkspaceID:    principal.WorkspaceID(),
		TodoID:         id,
		Relation:       normalized.Relation,
		TargetType:     normalized.TargetType,
		TargetID:       normalized.TargetID,
		TargetRevision: normalized.TargetRevision,
		LabelSnapshot:  normalized.LabelSnapshot,
		CreatedBy:      principal.Actor,
		CreatedAt:      now,
	}
	if err := ValidateLink(link); err != nil {
		return Todo{}, Link{}, err
	}
	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      id,
		Kind:        ActivityLinkAdded,
		Actor:       principal.Actor,
		Data:        linkActivityData(link),
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return Todo{}, Link{}, err
	}
	event, err := makeTodoEvent(eventID, updated, activityID, outbox.TopicTodoUpdated, []string{"links"}, nil, principal.Actor, now)
	if err != nil {
		return Todo{}, Link{}, err
	}

	return s.links.AddLink(ctx, AddLinkParams{
		WorkspaceID:      principal.WorkspaceID(),
		TodoID:           id,
		ExpectedRevision: expected,
		Todo:             updated,
		Link:             link,
		Activity:         activity,
		Event:            event,
		Now:              now,
	})
}

// Remove deletes one link and atomically bumps the Todo revision with activity and outbox output.
func (s *LinkService) Remove(ctx context.Context, principal identity.Principal, todoID, linkID platform.ID, expected platform.Revision) (Todo, error) {
	if err := validatePrincipal(principal); err != nil {
		return Todo{}, err
	}
	if !expected.Valid() {
		return Todo{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	todoCanonical, err := canonicalID("todo_id", todoID)
	if err != nil {
		return Todo{}, err
	}
	linkCanonical, err := canonicalID("link_id", linkID)
	if err != nil {
		return Todo{}, err
	}
	current, err := s.todos.Get(ctx, principal.WorkspaceID(), todoCanonical)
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

	activityID, err := s.newID("Todo link removal activity ID")
	if err != nil {
		return Todo{}, err
	}
	eventID, err := s.newID("Todo link removal outbox event ID")
	if err != nil {
		return Todo{}, err
	}
	activity := Activity{
		ID:          activityID,
		WorkspaceID: principal.WorkspaceID(),
		TodoID:      todoCanonical,
		Kind:        ActivityLinkRemoved,
		Actor:       principal.Actor,
		Data:        linkRemovalActivityData(linkCanonical),
		CreatedAt:   now,
	}
	if err := ValidateActivity(activity); err != nil {
		return Todo{}, err
	}
	event, err := makeTodoEvent(eventID, updated, activityID, outbox.TopicTodoUpdated, []string{"links"}, nil, principal.Actor, now)
	if err != nil {
		return Todo{}, err
	}

	return s.links.RemoveLink(ctx, RemoveLinkParams{
		WorkspaceID:      principal.WorkspaceID(),
		TodoID:           todoCanonical,
		LinkID:           linkCanonical,
		ExpectedRevision: expected,
		Todo:             updated,
		Activity:         activity,
		Event:            event,
		Now:              now,
	})
}

func (s *LinkService) newID(label string) (platform.ID, error) {
	id, err := s.ids.NewID()
	if err != nil {
		return "", fault.Wrap(err, "generate "+label)
	}
	if !id.Valid() {
		return "", platform.NewValidation("id", "invalid", label+" must be a canonical ULID")
	}
	return id, nil
}
