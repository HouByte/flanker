package todo

import (
	"encoding/json"
	"time"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

// Status is a first-release Todo lifecycle status.
type Status string

const (
	// StatusOpen means the Todo is ready to start.
	StatusOpen Status = "open"
	// StatusDoing means work is in progress.
	StatusDoing Status = "doing"
	// StatusWaiting means progress depends on another party.
	StatusWaiting Status = "waiting"
	// StatusBlocked means progress cannot continue.
	StatusBlocked Status = "blocked"
	// StatusDone means the Todo is completed.
	StatusDone Status = "done"
	// StatusCanceled means the Todo was intentionally canceled.
	StatusCanceled Status = "canceled"
)

// Valid reports whether s is a supported first-release status.
func (s Status) Valid() bool {
	switch s {
	case StatusOpen, StatusDoing, StatusWaiting, StatusBlocked, StatusDone, StatusCanceled:
		return true
	default:
		return false
	}
}

// IsClosed reports whether s is a terminal status.
func (s Status) IsClosed() bool {
	return s == StatusDone || s == StatusCanceled
}

// DefaultStatusLabel returns the system display label for a lifecycle bucket.
func DefaultStatusLabel(status Status) string {
	switch status {
	case StatusOpen:
		return "未开始"
	case StatusDoing:
		return "进行中"
	case StatusWaiting:
		return "等待"
	case StatusBlocked:
		return "阻塞"
	case Status("review"):
		return "待验收"
	case StatusDone:
		return "已完成"
	case StatusCanceled:
		return "已取消"
	default:
		return string(status)
	}
}

// Priority is a Todo priority level.
type Priority string

const (
	// PriorityP0 is the highest priority.
	PriorityP0 Priority = "P0"
	// PriorityP1 is high priority.
	PriorityP1 Priority = "P1"
	// PriorityP2 is medium priority.
	PriorityP2 Priority = "P2"
	// PriorityP3 is low priority.
	PriorityP3 Priority = "P3"
)

// Valid reports whether p is a supported priority.
func (p Priority) Valid() bool {
	switch p {
	case PriorityP0, PriorityP1, PriorityP2, PriorityP3:
		return true
	default:
		return false
	}
}

// DueKind distinguishes undated, all-day, and timestamped due values.
type DueKind string

const (
	// DueNone means the Todo has no due value.
	DueNone DueKind = "none"
	// DueDate means due_day stores an epoch day.
	DueDate DueKind = "date"
	// DueDatetime means due_at_ms stores a UTC Unix millisecond timestamp.
	DueDatetime DueKind = "datetime"
)

// Valid reports whether k is a supported due kind.
func (k DueKind) Valid() bool {
	return k == DueNone || k == DueDate || k == DueDatetime
}

// SourceType identifies how a Todo was created.
type SourceType string

const (
	// SourceManual means a user created the Todo directly.
	SourceManual SourceType = "manual"
	// SourceConversation means a conversation created the Todo.
	SourceConversation SourceType = "conversation"
	// SourceAgent means an Agent created the Todo.
	SourceAgent SourceType = "agent"
	// SourceRoutine means a Routine instantiated the Todo.
	SourceRoutine SourceType = "routine"
	// SourceMCP means an MCP client created the Todo.
	SourceMCP SourceType = "mcp"
	// SourceImport means an import created the Todo.
	SourceImport SourceType = "import"
)

// Valid reports whether s is a documented source type.
func (s SourceType) Valid() bool {
	switch s {
	case SourceManual, SourceConversation, SourceAgent, SourceRoutine, SourceMCP, SourceImport:
		return true
	default:
		return false
	}
}

const (
	// DefaultActivityListLimit is used when an activity list request does not set a limit.
	DefaultActivityListLimit = 50
	// MaxActivityListLimit is the largest accepted activity page size.
	MaxActivityListLimit = 200
)

// ActivityKind is a first-release Todo activity kind.
type ActivityKind string

const (
	ActivityCreated       ActivityKind = "created"
	ActivityUpdated       ActivityKind = "updated"
	ActivityStatusChanged ActivityKind = "status_changed"
	ActivityTagsChanged   ActivityKind = "tags_changed"
	ActivityCompleted     ActivityKind = "completed"
	ActivityReopened      ActivityKind = "reopened"
	ActivityDeleted       ActivityKind = "deleted"
	ActivityComment       ActivityKind = "comment"
	ActivityLinkAdded     ActivityKind = "link_added"
	ActivityLinkRemoved   ActivityKind = "link_removed"
)

// Due stores the mutually exclusive all-day or timestamped due value.
type Due struct {
	Kind DueKind
	Day  *int64
	At   *time.Time
}

// Source stores the original creation source reference.
type Source struct {
	Type SourceType
	ID   *string
}

// Tag is a workspace-scoped normalized label.
type Tag struct {
	ID            platform.ID
	WorkspaceID   platform.ID
	Name          string
	NormalizedKey string
	CategoryName  string
	CategoryKey   string
	Color         string
	Revision      platform.Revision
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// StatusLabel is a workspace-scoped custom display label bound to a lifecycle bucket.
type StatusLabel struct {
	ID            platform.ID
	WorkspaceID   platform.ID
	Name          string
	NormalizedKey string
	Bucket        Status
	Revision      platform.Revision
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ArchivedAt    *time.Time
}

// Activity is an append-only Todo history record.
type Activity struct {
	ID          platform.ID
	WorkspaceID platform.ID
	TodoID      platform.ID
	Kind        ActivityKind
	Actor       identity.Actor
	Body        *string
	Data        json.RawMessage
	CreatedAt   time.Time
}

// Todo is the authoritative Todo aggregate.
type Todo struct {
	ID                 platform.ID
	WorkspaceID        platform.ID
	OwnerUserID        *platform.ID
	Title              string
	Note               *string
	NextAction         *string
	AcceptanceCriteria *string
	Status             Status
	StatusLabelID      *platform.ID
	StatusLabel        *StatusLabel
	StatusReason       *string
	Priority           *Priority
	Due                Due
	RemindAt           *time.Time
	Source             Source
	CreatedBy          identity.Actor
	Revision           platform.Revision
	CreatedAt          time.Time
	UpdatedAt          time.Time
	ClosedAt           *time.Time
	DeletedAt          *time.Time
	Tags               []Tag
	Links              []Link
}

// CreateInput describes a new Todo.
type CreateInput struct {
	Title              string
	Note               *string
	NextAction         *string
	AcceptanceCriteria *string
	Status             Status
	StatusLabelID      *platform.ID
	StatusReason       *string
	Priority           *Priority
	Due                Due
	RemindAt           *time.Time
	Source             Source
	OwnerUserID        *platform.ID
	TagNames           []string
}

// Optional distinguishes an omitted patch field from an explicitly set value.
type Optional[T any] struct {
	Set   bool
	Value T
}

// Some marks a patch field as explicitly set.
func Some[T any](value T) Optional[T] {
	return Optional[T]{Set: true, Value: value}
}

// UpdateInput is a partial Todo update. Unset fields remain unchanged.
type UpdateInput struct {
	Title              Optional[string]
	Note               Optional[*string]
	NextAction         Optional[*string]
	AcceptanceCriteria Optional[*string]
	Status             Optional[Status]
	StatusLabelID      Optional[*platform.ID]
	StatusReason       Optional[*string]
	Priority           Optional[*Priority]
	Due                Optional[Due]
	RemindAt           Optional[*time.Time]
	Source             Optional[Source] // rejected: creation source is immutable
	OwnerUserID        Optional[*platform.ID]
	Tags               Optional[[]platform.ID]
}

// AddActivityInput appends a user-visible comment activity.
type AddActivityInput struct {
	Kind ActivityKind
	Body string
}

// TagSpec is a normalized tag candidate with optional creation event data.
type TagSpec struct {
	Name          string
	NormalizedKey string
	CategoryName  string
	CategoryKey   string
	Color         string
	ID            platform.ID
	CreatedEvent  *outbox.Event
}

// ParsedTag is a normalized tag parsed from quick-create text.
type ParsedTag struct {
	Name          string
	NormalizedKey string
	CategoryName  string
	CategoryKey   string
	Value         string
}

// QuickCreateResult is the parsed title and tags for quick creation.
type QuickCreateResult struct {
	Title string
	Tags  []ParsedTag
}
