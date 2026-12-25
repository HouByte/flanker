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
	ListActivities(ctx context.Context, workspaceID, todoID platform.ID, limit int) ([]Activity, error)
	RebuildSearch(ctx context.Context, workspaceID *platform.ID) error
	StatusLabelRepository
}

// StatusLabelRepository is the persistence contract for custom Todo status labels.
type StatusLabelRepository interface {
	ListStatusLabels(ctx context.Context, workspaceID platform.ID) ([]StatusLabel, error)
	GetStatusLabel(ctx context.Context, workspaceID, statusLabelID platform.ID) (StatusLabel, error)
	CreateStatusLabel(ctx context.Context, params CreateStatusLabelParams) (StatusLabel, error)
	RenameStatusLabel(ctx context.Context, params RenameStatusLabelParams) (StatusLabel, error)
	ArchiveStatusLabel(ctx context.Context, params ArchiveStatusLabelParams) error
}

// CreateStatusLabelParams persists one custom status label and its outbox event.
type CreateStatusLabelParams struct {
	StatusLabel StatusLabel
	Event       outbox.Event
}

// RenameStatusLabelParams updates one custom status label with optimistic locking.
type RenameStatusLabelParams struct {
	WorkspaceID      platform.ID
	StatusLabelID    platform.ID
	ExpectedRevision platform.Revision
	Name             string
	NormalizedKey    string
	Now              time.Time
	Event            outbox.Event
}

// ArchiveStatusLabelParams tombstones an unused custom status label.
type ArchiveStatusLabelParams struct {
	WorkspaceID      platform.ID
	StatusLabelID    platform.ID
	ExpectedRevision platform.Revision
	Now              time.Time
	Event            outbox.Event
}

// TagCollection is an ordered workspace tag list and its order revision.
type TagCollection struct {
	Items    []Tag
	Revision platform.Revision
}

// EnsureTagsParams ensures normalized tags exist in one workspace.
type EnsureTagsParams struct {
	WorkspaceID platform.ID
	Specs       []TagSpec
	Now         time.Time
}

// RenameTagParams renames a tag and refreshes affected search projections.
type RenameTagParams struct {
	WorkspaceID      platform.ID
	TagID            platform.ID
	ExpectedRevision platform.Revision
	Name             string
	NormalizedKey    string
	CategoryName     string
	CategoryKey      string
	Now              time.Time
	EventFactory     func(Tag, []platform.ID) (outbox.Event, error)
}

// MergeTagParams merges source tags into an existing or newly ensured target.
type MergeTagParams struct {
	WorkspaceID             platform.ID
	SourceIDs               []platform.ID
	SourceExpectedRevisions map[platform.ID]platform.Revision
	TargetID                *platform.ID
	TargetExpectedRevision  *platform.Revision
	TargetName              *string
	TargetNormalizedKey     *string
	TargetCategoryName      string
	TargetCategoryKey       string
	TargetColor             string
	TargetCandidateID       platform.ID
	TargetCreatedEvent      *outbox.Event
	MergeEventFactory       func(Tag, []platform.ID) (outbox.Event, error)
	Now                     time.Time
}

// MergeResult reports the target and affected Todos after a merge.
type MergeResult struct {
	Target          Tag
	MergedSourceIDs []platform.ID
	AffectedTodoIDs []platform.ID
}

// DeleteTagParams deletes a tag and removes its associations.
type DeleteTagParams struct {
	WorkspaceID      platform.ID
	TagID            platform.ID
	ExpectedRevision platform.Revision
	Now              time.Time
	EventFactory     func(Tag, []platform.ID) (outbox.Event, error)
}

// TagOrderParams persists an explicit workspace tag order.
type TagOrderParams struct {
	WorkspaceID      platform.ID
	TagIDs           []platform.ID
	ExpectedRevision platform.Revision
	Now              time.Time
	Event            outbox.Event
}

// SetTagColorParams updates one tag or every tag sharing a category prefix.
type SetTagColorParams struct {
	WorkspaceID      platform.ID
	TagID            platform.ID
	ExpectedRevision platform.Revision
	Color            string
	Now              time.Time
	EventFactory     func(Tag, []platform.ID) (outbox.Event, error)
}

// TagRepository is the persistence contract for tag operations.
type TagRepository interface {
	Ensure(ctx context.Context, params EnsureTagsParams) ([]Tag, error)
	List(ctx context.Context, workspaceID platform.ID) ([]Tag, error)
	ListCollection(ctx context.Context, workspaceID platform.ID) (TagCollection, error)
	Reorder(ctx context.Context, params TagOrderParams) (TagCollection, error)
	ListForTodo(ctx context.Context, workspaceID, todoID platform.ID) ([]Tag, error)
	Rename(ctx context.Context, params RenameTagParams) (Tag, error)
	SetColor(ctx context.Context, params SetTagColorParams) (Tag, error)
	Merge(ctx context.Context, params MergeTagParams) (MergeResult, error)
	Delete(ctx context.Context, params DeleteTagParams) error
}
