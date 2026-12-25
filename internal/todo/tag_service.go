package todo

import (
	"context"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// MergeInput describes merging source tags into an existing or named target.
type MergeInput struct {
	SourceIDs               []platform.ID
	SourceExpectedRevisions map[platform.ID]platform.Revision
	TargetID                *platform.ID
	TargetExpectedRevision  *platform.Revision
	TargetName              *string
}

// TagService applies tag management use cases over a tag repository.
type TagService struct {
	repo  TagRepository
	ids   platform.Generator
	clock platform.Clock
}

// NewTagService creates a tag use-case service.
func NewTagService(repo TagRepository, ids platform.Generator, clock platform.Clock) *TagService {
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &TagService{repo: repo, ids: ids, clock: clock}
}

// Ensure normalizes names and idempotently creates missing workspace tags.
func (s *TagService) Ensure(ctx context.Context, principal identity.Principal, names []string) ([]Tag, error) {
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	parsed, err := normalizeTagNames(names)
	if err != nil {
		return nil, err
	}
	if len(parsed) == 0 {
		return []Tag{}, nil
	}
	now := platform.NormalizeTime(s.clock.Now())
	specs, err := s.prepareSpecs(principal, parsed, now)
	if err != nil {
		return nil, err
	}
	return s.repo.Ensure(ctx, EnsureTagsParams{
		WorkspaceID: principal.WorkspaceID(),
		Specs:       specs,
		Now:         now,
	})
}

// List returns all tags in the principal's workspace.
func (s *TagService) List(ctx context.Context, principal identity.Principal) ([]Tag, error) {
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	return s.repo.List(ctx, principal.WorkspaceID())
}

// ListCollection returns all tags with the workspace ordering revision.
func (s *TagService) ListCollection(ctx context.Context, principal identity.Principal) (TagCollection, error) {
	if err := validatePrincipal(principal); err != nil {
		return TagCollection{}, err
	}
	return s.repo.ListCollection(ctx, principal.WorkspaceID())
}

// Reorder replaces the workspace tag display order with an optimistic revision.
func (s *TagService) Reorder(ctx context.Context, principal identity.Principal, tagIDs []platform.ID, expectedRevision platform.Revision) (TagCollection, error) {
	if err := validatePrincipal(principal); err != nil {
		return TagCollection{}, err
	}
	if !expectedRevision.Valid() {
		return TagCollection{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	ordered := make([]platform.ID, 0, len(tagIDs))
	seen := make(map[platform.ID]struct{}, len(tagIDs))
	for _, raw := range tagIDs {
		id, err := canonicalID("tag_ids", raw)
		if err != nil {
			return TagCollection{}, err
		}
		if _, exists := seen[id]; exists {
			return TagCollection{}, platform.NewValidation("tag_ids", "duplicate", "each tag may appear only once")
		}
		seen[id] = struct{}{}
		ordered = append(ordered, id)
	}
	now := platform.NormalizeTime(s.clock.Now())
	eventID, err := s.newID("tag order event ID")
	if err != nil {
		return TagCollection{}, err
	}
	workspaceID := principal.WorkspaceID()
	orderedIDs := make([]string, 0, len(ordered))
	for _, id := range ordered {
		orderedIDs = append(orderedIDs, id.String())
	}
	aggregateID := workspaceID.String()
	if len(ordered) > 0 {
		aggregateID = ordered[0].String()
	}
	event, err := outbox.NewEvent(
		eventID,
		&workspaceID,
		outbox.TopicTagOrderUpdated,
		outbox.AggregateTag,
		aggregateID,
		outbox.TagOrderPayload{
			WorkspaceID: workspaceID.String(),
			TagIDs:      orderedIDs,
			Revision:    expectedRevision.Next(),
			ActorType:   string(principal.Actor.Type),
			ActorID:     principal.Actor.ID,
		},
		now,
	)
	if err != nil {
		return TagCollection{}, fault.Wrap(err, "create tag order event")
	}
	return s.repo.Reorder(ctx, TagOrderParams{
		WorkspaceID:      workspaceID,
		TagIDs:           ordered,
		ExpectedRevision: expectedRevision,
		Now:              now,
		Event:            event,
	})
}

// ListForTodo returns tags attached to one active Todo.
func (s *TagService) ListForTodo(ctx context.Context, principal identity.Principal, todoID platform.ID) ([]Tag, error) {
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	id, err := canonicalID("todo_id", todoID)
	if err != nil {
		return nil, err
	}
	return s.repo.ListForTodo(ctx, principal.WorkspaceID(), id)
}

// MissingNames returns normalized tag names that do not yet exist in the workspace.
func (s *TagService) MissingNames(ctx context.Context, principal identity.Principal, names []string) ([]string, error) {
	if err := validatePrincipal(principal); err != nil {
		return nil, err
	}
	parsed, err := normalizeTagNames(names)
	if err != nil {
		return nil, err
	}
	if len(parsed) == 0 {
		return []string{}, nil
	}
	tags, err := s.repo.List(ctx, principal.WorkspaceID())
	if err != nil {
		return nil, err
	}
	existing := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		existing[tag.NormalizedKey] = struct{}{}
	}
	missing := make([]string, 0)
	for _, tag := range parsed {
		if _, ok := existing[tag.NormalizedKey]; !ok {
			missing = append(missing, tag.Name)
		}
	}
	return missing, nil
}

// Search returns matching tags in workspace order with the ordering revision.
func (s *TagService) Search(ctx context.Context, principal identity.Principal, query string, limit int) (TagCollection, error) {
	if err := validatePrincipal(principal); err != nil {
		return TagCollection{}, err
	}
	if limit == 0 {
		limit = DefaultTagSearchLimit
	}
	if limit < 1 || limit > MaxTagSearchLimit {
		return TagCollection{}, platform.NewValidation("limit", "out_of_range", "limit must be between 1 and 200")
	}
	terms, err := NormalizeSearchTerms(query)
	if err != nil {
		return TagCollection{}, err
	}
	normalized := strings.Join(terms, " ")
	collection, err := s.repo.ListCollection(ctx, principal.WorkspaceID())
	if err != nil {
		return TagCollection{}, err
	}
	if normalized != "" {
		filtered := make([]Tag, 0, len(collection.Items))
		for _, tag := range collection.Items {
			if strings.Contains(SearchText(tag.Name), normalized) || strings.Contains(SearchText(tag.NormalizedKey), normalized) {
				filtered = append(filtered, tag)
			}
		}
		collection.Items = filtered
	}
	if len(collection.Items) > limit {
		collection.Items = collection.Items[:limit]
	}
	if collection.Items == nil {
		collection.Items = []Tag{}
	}
	return collection, nil
}

// Rename changes a tag's display name and normalized uniqueness key.
func (s *TagService) Rename(ctx context.Context, principal identity.Principal, tagID platform.ID, expectedRevision platform.Revision, newName string) (Tag, error) {
	if err := validatePrincipal(principal); err != nil {
		return Tag{}, err
	}
	id, err := canonicalID("tag_id", tagID)
	if err != nil {
		return Tag{}, err
	}
	if !expectedRevision.Valid() {
		return Tag{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	parsed, err := ParseTagName(newName)
	if err != nil {
		return Tag{}, err
	}
	name, key := parsed.Name, parsed.NormalizedKey
	now := platform.NormalizeTime(s.clock.Now())
	workspaceID := principal.WorkspaceID()
	return s.repo.Rename(ctx, RenameTagParams{
		WorkspaceID:      workspaceID,
		TagID:            id,
		ExpectedRevision: expectedRevision,
		Name:             name,
		NormalizedKey:    key,
		CategoryName:     parsed.CategoryName,
		CategoryKey:      parsed.CategoryKey,
		Now:              now,
		EventFactory: func(tag Tag, affectedTodoIDs []platform.ID) (outbox.Event, error) {
			eventID, err := s.newID("tag rename event ID")
			if err != nil {
				return outbox.Event{}, err
			}
			affected := make([]string, 0, len(affectedTodoIDs))
			for _, affectedID := range affectedTodoIDs {
				affected = append(affected, affectedID.String())
			}
			return outbox.NewEvent(
				eventID,
				&workspaceID,
				outbox.TopicTagRenamed,
				outbox.AggregateTag,
				tag.ID.String(),
				outbox.TagEventPayload{
					WorkspaceID:     workspaceID.String(),
					TagID:           tag.ID.String(),
					Name:            tag.Name,
					NormalizedKey:   tag.NormalizedKey,
					CategoryName:    tag.CategoryName,
					Color:           tag.Color,
					ActorType:       string(principal.Actor.Type),
					ActorID:         principal.Actor.ID,
					AffectedTodoIDs: affected,
				},
				now,
			)
		},
	})
}

// SetColor updates one tag color or every tag sharing its category prefix.
func (s *TagService) SetColor(ctx context.Context, principal identity.Principal, tagID platform.ID, expectedRevision platform.Revision, rawColor string) (Tag, error) {
	if err := validatePrincipal(principal); err != nil {
		return Tag{}, err
	}
	id, err := canonicalID("tag_id", tagID)
	if err != nil {
		return Tag{}, err
	}
	if !expectedRevision.Valid() {
		return Tag{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	color, err := NormalizeTagColor(rawColor)
	if err != nil {
		return Tag{}, err
	}
	now := platform.NormalizeTime(s.clock.Now())
	workspaceID := principal.WorkspaceID()
	return s.repo.SetColor(ctx, SetTagColorParams{
		WorkspaceID:      workspaceID,
		TagID:            id,
		ExpectedRevision: expectedRevision,
		Color:            color,
		Now:              now,
		EventFactory: func(tag Tag, affectedTodoIDs []platform.ID) (outbox.Event, error) {
			eventID, err := s.newID("tag color update event ID")
			if err != nil {
				return outbox.Event{}, err
			}
			affected := make([]string, 0, len(affectedTodoIDs))
			for _, affectedID := range affectedTodoIDs {
				affected = append(affected, affectedID.String())
			}
			return outbox.NewEvent(
				eventID,
				&workspaceID,
				outbox.TopicTagColorUpdated,
				outbox.AggregateTag,
				tag.ID.String(),
				outbox.TagEventPayload{
					WorkspaceID:     workspaceID.String(),
					TagID:           tag.ID.String(),
					Name:            tag.Name,
					NormalizedKey:   tag.NormalizedKey,
					CategoryName:    tag.CategoryName,
					Color:           tag.Color,
					ActorType:       string(principal.Actor.Type),
					ActorID:         principal.Actor.ID,
					AffectedTodoIDs: affected,
				},
				now,
			)
		},
	})
}

// Merge moves associations from source tags into a target tag and removes sources.
func (s *TagService) Merge(ctx context.Context, principal identity.Principal, input MergeInput) (MergeResult, error) {
	if err := validatePrincipal(principal); err != nil {
		return MergeResult{}, err
	}
	if len(input.SourceIDs) == 0 {
		return MergeResult{}, platform.NewValidation("source_ids", "required", "at least one source tag is required")
	}
	if input.TargetID != nil && input.TargetName != nil {
		return MergeResult{}, platform.NewValidation("target", "ambiguous", "specify either target_id or target_name")
	}
	if input.TargetID == nil && input.TargetName == nil {
		return MergeResult{}, platform.NewValidation("target", "required", "target_id or target_name is required")
	}

	sourceIDs, err := normalizeTagIDs(input.SourceIDs)
	if err != nil {
		return MergeResult{}, err
	}
	if len(sourceIDs) == 0 {
		return MergeResult{}, platform.NewValidation("source_ids", "required", "at least one source tag is required")
	}
	if len(input.SourceExpectedRevisions) != len(sourceIDs) {
		return MergeResult{}, platform.NewValidation("source_revisions", "required", "expected revisions are required for every source tag")
	}
	sourceRevisions := make(map[platform.ID]platform.Revision, len(sourceIDs))
	for _, sourceID := range sourceIDs {
		revision, ok := input.SourceExpectedRevisions[sourceID]
		if !ok || !revision.Valid() {
			return MergeResult{}, platform.NewValidation("source_revisions", "required", "expected revisions are required for every source tag")
		}
		sourceRevisions[sourceID] = revision
	}
	if input.TargetExpectedRevision != nil && !input.TargetExpectedRevision.Valid() {
		return MergeResult{}, platform.NewValidation("target_revision", "invalid", "target revision must be at least 1")
	}

	now := platform.NormalizeTime(s.clock.Now())
	workspaceID := principal.WorkspaceID()
	params := MergeTagParams{
		WorkspaceID:             workspaceID,
		SourceIDs:               sourceIDs,
		SourceExpectedRevisions: sourceRevisions,
		Now:                     now,
	}

	if input.TargetID != nil {
		targetID, err := canonicalID("target_tag_id", *input.TargetID)
		if err != nil {
			return MergeResult{}, err
		}
		if containsID(sourceIDs, targetID) {
			return MergeResult{}, platform.NewValidation("target_tag_id", "source_conflict", "target tag cannot be one of the source tags")
		}
		if input.TargetExpectedRevision == nil || !input.TargetExpectedRevision.Valid() {
			return MergeResult{}, platform.NewValidation("target_revision", "required", "target revision is required when target_id is provided")
		}
		targetRevision := *input.TargetExpectedRevision
		params.TargetID = &targetID
		params.TargetExpectedRevision = &targetRevision
	} else {
		parsedTarget, err := ParseTagName(*input.TargetName)
		if err != nil {
			return MergeResult{}, err
		}
		name, key := parsedTarget.Name, parsedTarget.NormalizedKey
		targetColor, err := RandomTagColor()
		if err != nil {
			return MergeResult{}, fault.Wrap(err, "choose target tag color")
		}
		candidateID, err := s.newID("target tag ID")
		if err != nil {
			return MergeResult{}, err
		}
		createdEventID, err := s.newID("target tag creation event ID")
		if err != nil {
			return MergeResult{}, err
		}
		createdEvent, err := outbox.NewEvent(
			createdEventID,
			&workspaceID,
			outbox.TopicTagCreated,
			outbox.AggregateTag,
			candidateID.String(),
			outbox.TagEventPayload{
				WorkspaceID:   workspaceID.String(),
				TagID:         candidateID.String(),
				Name:          name,
				NormalizedKey: key,
				CategoryName:  parsedTarget.CategoryName,
				Color:         targetColor,
				ActorType:     string(principal.Actor.Type),
				ActorID:       principal.Actor.ID,
			},
			now,
		)
		if err != nil {
			return MergeResult{}, fault.Wrap(err, "create target tag event")
		}
		params.TargetName = &name
		params.TargetNormalizedKey = &key
		params.TargetCategoryName = parsedTarget.CategoryName
		params.TargetCategoryKey = parsedTarget.CategoryKey
		params.TargetColor = targetColor
		params.TargetCandidateID = candidateID
		params.TargetCreatedEvent = &createdEvent
		if input.TargetExpectedRevision != nil {
			targetRevision := *input.TargetExpectedRevision
			params.TargetExpectedRevision = &targetRevision
		}
	}

	params.MergeEventFactory = func(target Tag, affectedTodoIDs []platform.ID) (outbox.Event, error) {
		eventID, err := s.newID("tag merge event ID")
		if err != nil {
			return outbox.Event{}, err
		}
		sources := make([]string, 0, len(sourceIDs))
		for _, id := range sourceIDs {
			sources = append(sources, id.String())
		}
		todos := make([]string, 0, len(affectedTodoIDs))
		for _, id := range affectedTodoIDs {
			todos = append(todos, id.String())
		}
		return outbox.NewEvent(
			eventID,
			&workspaceID,
			outbox.TopicTagMerged,
			outbox.AggregateTag,
			target.ID.String(),
			outbox.TagMergePayload{
				WorkspaceID:     workspaceID.String(),
				TargetTagID:     target.ID.String(),
				SourceTagIDs:    sources,
				AffectedTodoIDs: todos,
				ActorType:       string(principal.Actor.Type),
				ActorID:         principal.Actor.ID,
			},
			now,
		)
	}

	return s.repo.Merge(ctx, params)
}

// Delete removes a tag and all of its Todo associations.
func (s *TagService) Delete(ctx context.Context, principal identity.Principal, tagID platform.ID, expectedRevision platform.Revision) error {
	if err := validatePrincipal(principal); err != nil {
		return err
	}
	id, err := canonicalID("tag_id", tagID)
	if err != nil {
		return err
	}
	if !expectedRevision.Valid() {
		return platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	now := platform.NormalizeTime(s.clock.Now())
	workspaceID := principal.WorkspaceID()

	params := DeleteTagParams{
		WorkspaceID:      workspaceID,
		TagID:            id,
		ExpectedRevision: expectedRevision,
		Now:              now,
		EventFactory: func(tag Tag, affectedTodoIDs []platform.ID) (outbox.Event, error) {
			eventID, err := s.newID("tag deletion event ID")
			if err != nil {
				return outbox.Event{}, err
			}
			affected := make([]string, 0, len(affectedTodoIDs))
			for _, affectedID := range affectedTodoIDs {
				affected = append(affected, affectedID.String())
			}
			return outbox.NewEvent(
				eventID,
				&workspaceID,
				outbox.TopicTagDeleted,
				outbox.AggregateTag,
				tag.ID.String(),
				outbox.TagEventPayload{
					WorkspaceID:     workspaceID.String(),
					TagID:           tag.ID.String(),
					Name:            tag.Name,
					NormalizedKey:   tag.NormalizedKey,
					CategoryName:    tag.CategoryName,
					Color:           tag.Color,
					ActorType:       string(principal.Actor.Type),
					ActorID:         principal.Actor.ID,
					AffectedTodoIDs: affected,
				},
				now,
			)
		},
	}
	return s.repo.Delete(ctx, params)
}

func (s *TagService) prepareSpecs(principal identity.Principal, parsed []ParsedTag, now time.Time) ([]TagSpec, error) {
	specs := make([]TagSpec, 0, len(parsed))
	workspaceID := principal.WorkspaceID()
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
		event, err := outbox.NewEvent(
			eventID,
			&workspaceID,
			outbox.TopicTagCreated,
			outbox.AggregateTag,
			candidateID.String(),
			outbox.TagEventPayload{
				WorkspaceID:   workspaceID.String(),
				TagID:         candidateID.String(),
				Name:          tag.Name,
				NormalizedKey: tag.NormalizedKey,
				CategoryName:  tag.CategoryName,
				Color:         color,
				ActorType:     string(principal.Actor.Type),
				ActorID:       principal.Actor.ID,
			},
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

func (s *TagService) newID(label string) (platform.ID, error) {
	id, err := s.ids.NewID()
	if err != nil {
		return "", fault.Wrap(err, "generate "+label)
	}
	if !id.Valid() {
		return "", platform.NewValidation("id", "invalid", label+" must be a canonical ULID")
	}
	return id, nil
}

func containsID(ids []platform.ID, target platform.ID) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}
