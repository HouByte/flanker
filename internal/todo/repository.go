package todo

import (
	"context"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// CreateParams atomically persists a Todo, its tags, initial activity, and events.
type CreateParams struct {
	WorkspaceID      platform.ID
	Todo             Todo
	TagSpecs         []TagSpec
	Activity         Activity
	Event            outbox.Event
	Now              time.Time
	AllowTagCreation bool
}

// SaveParams atomically persists a Todo revision, optional tag replacement,
// activity, events, FTS projection, and reminder projection.
type SaveParams struct {
	WorkspaceID      platform.ID
	ExpectedRevision platform.Revision
	Todo             Todo
	Activity         Activity
	Event            outbox.Event
	ExtraEvents      []outbox.Event
	ReplaceTags      *[]platform.ID
	Now              time.Time
}

// DeleteParams atomically soft-deletes a Todo and its derived projections.
type DeleteParams struct {
	WorkspaceID      platform.ID
	TodoID           platform.ID
	ExpectedRevision platform.Revision
	Todo             Todo
	Activity         Activity
	Event            outbox.Event
	Now              time.Time
}

// Repository is the persistence contract for Todo operations.
type Repository interface {
	Create(ctx context.Context, params CreateParams) (Todo, error)
	MissingTagKeys(ctx context.Context, workspaceID platform.ID, keys []string) ([]string, error)
	Get(ctx context.Context, workspaceID, todoID platform.ID) (Todo, error)
	Save(ctx context.Context, params SaveParams) (Todo, error)
	Delete(ctx context.Context, params DeleteParams) (Todo, error)
	List(ctx context.Context, query ListQuery) (ListResult, error)
	RebuildSearch(ctx context.Context, workspaceID *platform.ID) error
}

// EnsureTagsParams ensures normalized tags exist in one workspace.
type EnsureTagsParams struct {
	WorkspaceID platform.ID
	Specs       []TagSpec
	Now         time.Time
}

// RenameTagParams renames a tag and refreshes affected search projections.
type RenameTagParams struct {
	WorkspaceID   platform.ID
	TagID         platform.ID
	Name          string
	NormalizedKey string
	Now           time.Time
	EventFactory  func(Tag, []platform.ID) (outbox.Event, error)
}

// MergeTagParams merges source tags into an existing or newly ensured target.
type MergeTagParams struct {
	WorkspaceID         platform.ID
	SourceIDs           []platform.ID
	TargetID            *platform.ID
	TargetName          *string
	TargetNormalizedKey *string
	TargetCandidateID   platform.ID
	TargetCreatedEvent  *outbox.Event
	MergeEventFactory   func(Tag, []platform.ID) (outbox.Event, error)
	Now                 time.Time
}

// MergeResult reports the target and affected Todos after a merge.
type MergeResult struct {
	Target          Tag
	MergedSourceIDs []platform.ID
	AffectedTodoIDs []platform.ID
}

// DeleteTagParams deletes a tag and removes its associations.
type DeleteTagParams struct {
	WorkspaceID  platform.ID
	TagID        platform.ID
	Now          time.Time
	EventFactory func(Tag, []platform.ID) (outbox.Event, error)
}

// ReplaceTodoTagsParams replaces one Todo's tag set with expected revision locking.
type ReplaceTodoTagsParams struct {
	WorkspaceID      platform.ID
	TodoID           platform.ID
	ExpectedRevision platform.Revision
	Todo             Todo
	Activity         Activity
	Event            outbox.Event
	TagIDs           []platform.ID
	Now              time.Time
}

// TagRepository is the persistence contract for tag operations.
type TagRepository interface {
	Ensure(ctx context.Context, params EnsureTagsParams) ([]Tag, error)
	List(ctx context.Context, workspaceID platform.ID) ([]Tag, error)
	ListForTodo(ctx context.Context, workspaceID, todoID platform.ID) ([]Tag, error)
	Rename(ctx context.Context, params RenameTagParams) (Tag, error)
	Merge(ctx context.Context, params MergeTagParams) (MergeResult, error)
	Delete(ctx context.Context, params DeleteTagParams) error
	ReplaceTodoTags(ctx context.Context, params ReplaceTodoTagsParams) (Todo, error)
}
