package outbox

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Stable outbox topics used by the first release.
const (
	TopicTodoCreated             = "todo.created"
	TopicTodoUpdated             = "todo.updated"
	TopicTodoCompleted           = "todo.completed"
	TopicTodoReopened            = "todo.reopened"
	TopicTodoDeleted             = "todo.deleted"
	TopicTodoActivityAdded       = "todo.activity-added"
	TopicTodoTagsReplaced        = "todo.tags-replaced"
	TopicTagCreated              = "tag.created"
	TopicTagRenamed              = "tag.renamed"
	TopicTagColorUpdated         = "tag.color-updated"
	TopicTagMerged               = "tag.merged"
	TopicTagDeleted              = "tag.deleted"
	TopicTagOrderUpdated         = "tag.order-updated"
	TopicTodoStatusLabelCreated  = "todo.status-label-created"
	TopicTodoStatusLabelRenamed  = "todo.status-label-renamed"
	TopicTodoStatusLabelArchived = "todo.status-label-archived"
	TopicReminderDue             = "reminder-due"
	TopicAgentRunQueued          = "agent.run.queued"
	TopicAgentRunSucceeded       = "agent.run.succeeded"
	TopicAgentRunFailed          = "agent.run.failed"
)

// Stable aggregate type names.
const (
	AggregateTodo     = "todo"
	AggregateTag      = "tag"
	AggregateReminder = "todo_reminder"
	AggregateAgentRun = "agent_run"
)

// Status is the delivery state of an outbox event.
type Status string

const (
	// StatusPending means the event has not been dispatched.
	StatusPending Status = "pending"
	// StatusLeased means a dispatcher currently owns the event.
	StatusLeased Status = "leased"
	// StatusPublished means the event was handed to its destination.
	StatusPublished Status = "published"
	// StatusDead means delivery failed permanently.
	StatusDead Status = "dead"
)

// Valid reports whether the status is recognized.
func (s Status) Valid() bool {
	return s == StatusPending || s == StatusLeased || s == StatusPublished || s == StatusDead
}

// Event is the generic transactionally written outbox contract.
type Event struct {
	ID            platform.ID
	Sequence      int64
	Topic         string
	AggregateType string
	AggregateID   string
	Payload       json.RawMessage
	EventVersion  int
	Status        Status
	Attempts      int
	OccurredAt    time.Time
	AvailableAt   time.Time
	PublishedAt   *time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// TodoEventPayload is the stable payload for todo lifecycle events.
type TodoEventPayload struct {
	TodoID        string            `json:"todo_id"`
	Revision      platform.Revision `json:"revision"`
	Status        string            `json:"status"`
	ActorType     string            `json:"actor_type"`
	ActorID       string            `json:"actor_id"`
	ActivityID    string            `json:"activity_id,omitempty"`
	ChangedFields []string          `json:"changed_fields,omitempty"`
	TagIDs        []string          `json:"tag_ids,omitempty"`
	ClosedAtMs    *int64            `json:"closed_at_ms,omitempty"`
}

// ActivityEventPayload is the stable payload for appended activity events.
type ActivityEventPayload struct {
	TodoID     string            `json:"todo_id"`
	Revision   platform.Revision `json:"revision"`
	ActivityID string            `json:"activity_id"`
	Kind       string            `json:"kind"`
	ActorType  string            `json:"actor_type"`
	ActorID    string            `json:"actor_id"`
}

// TodoTagsPayload is the stable payload for todo tag replacement events.
type TodoTagsPayload struct {
	TodoID    string            `json:"todo_id"`
	Revision  platform.Revision `json:"revision"`
	TagIDs    []string          `json:"tag_ids"`
	ActorType string            `json:"actor_type"`
	ActorID   string            `json:"actor_id"`
}

// TagEventPayload is the stable payload for tag lifecycle events.
type TagEventPayload struct {
	TagID           string   `json:"tag_id"`
	Name            string   `json:"name"`
	NormalizedKey   string   `json:"normalized_key"`
	CategoryName    string   `json:"category_name,omitempty"`
	Color           string   `json:"color,omitempty"`
	ActorType       string   `json:"actor_type"`
	ActorID         string   `json:"actor_id"`
	AffectedTodoIDs []string `json:"affected_todo_ids,omitempty"`
}

// StatusLabelEventPayload is the stable payload for custom Todo status label events.
type StatusLabelEventPayload struct {
	StatusLabelID string `json:"status_label_id"`
	Name          string `json:"name"`
	NormalizedKey string `json:"normalized_key"`
	Bucket        string `json:"bucket"`
	ActorType     string `json:"actor_type"`
	ActorID       string `json:"actor_id"`
}

// TagOrderPayload is the stable payload for tag ordering events.
type TagOrderPayload struct {
	TagIDs    []string          `json:"tag_ids"`
	Revision  platform.Revision `json:"revision"`
	ActorType string            `json:"actor_type"`
	ActorID   string            `json:"actor_id"`
}

// TagMergePayload is the stable payload for tag merge events.
type TagMergePayload struct {
	TargetTagID     string   `json:"target_tag_id"`
	SourceTagIDs    []string `json:"source_tag_ids"`
	AffectedTodoIDs []string `json:"affected_todo_ids"`
	ActorType       string   `json:"actor_type"`
	ActorID         string   `json:"actor_id"`
}

// ReminderDuePayload is the stable payload for reminder-due events.
type ReminderDuePayload struct {
	ReminderID   string            `json:"reminder_id"`
	TodoID       string            `json:"todo_id"`
	RemindAtMs   int64             `json:"remind_at_ms"`
	FiredAtMs    int64             `json:"fired_at_ms"`
	TodoRevision platform.Revision `json:"todo_revision"`
}

// AgentRunEventPayload is the stable payload for agent run lifecycle events.
type AgentRunEventPayload struct {
	RunID     string            `json:"run_id"`
	AgentKey  string            `json:"agent_key"`
	SessionID string            `json:"session_id,omitempty"`
	Status    string            `json:"status"`
	ErrorCode *string           `json:"error_code,omitempty"`
	Usage     *AgentRunUsage    `json:"usage,omitempty"`
	Revision  platform.Revision `json:"revision"`
}

// AgentRunUsage is the aggregated token usage carried by agent run events.
type AgentRunUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// NewEvent constructs a pending outbox event and encodes its payload.
func NewEvent(
	id platform.ID,
	topic string,
	aggregateType string,
	aggregateID string,
	payload any,
	occurredAt time.Time,
) (Event, error) {
	if !id.Valid() {
		return Event{}, errors.New("outbox event ID must be a canonical ULID")
	}
	if strings.TrimSpace(topic) == "" {
		return Event{}, errors.New("outbox topic is required")
	}
	if strings.TrimSpace(aggregateType) == "" || strings.TrimSpace(aggregateID) == "" {
		return Event{}, errors.New("outbox aggregate type and ID are required")
	}
	if occurredAt.IsZero() {
		return Event{}, errors.New("outbox occurred time is required")
	}

	encoded, err := json.Marshal(payload)
	if err != nil {
		return Event{}, err
	}
	if len(bytes.TrimSpace(encoded)) == 0 || !json.Valid(encoded) {
		return Event{}, errors.New("outbox payload must be valid JSON")
	}

	occurredAt = platform.NormalizeTime(occurredAt)
	return Event{
		ID:            id,
		Topic:         topic,
		AggregateType: aggregateType,
		AggregateID:   aggregateID,
		Payload:       encoded,
		EventVersion:  1,
		Status:        StatusPending,
		Attempts:      0,
		OccurredAt:    occurredAt,
		AvailableAt:   occurredAt,
		CreatedAt:     occurredAt,
		UpdatedAt:     occurredAt,
	}, nil
}

// Validate checks the event fields required for persistence.
func (e Event) Validate() error {
	if !e.ID.Valid() {
		return errors.New("outbox event ID must be a canonical ULID")
	}
	if e.Sequence < 0 {
		return errors.New("outbox event sequence cannot be negative")
	}
	if strings.TrimSpace(e.Topic) == "" {
		return errors.New("outbox topic is required")
	}
	if strings.TrimSpace(e.AggregateType) == "" || strings.TrimSpace(e.AggregateID) == "" {
		return errors.New("outbox aggregate type and ID are required")
	}
	if len(bytes.TrimSpace(e.Payload)) == 0 || !json.Valid(e.Payload) {
		return errors.New("outbox payload must be valid JSON")
	}
	if e.EventVersion <= 0 {
		return errors.New("outbox event version must be positive")
	}
	if e.OccurredAt.IsZero() {
		return errors.New("outbox occurred time is required")
	}
	if e.AvailableAt.IsZero() || e.CreatedAt.IsZero() || e.UpdatedAt.IsZero() {
		return errors.New("outbox timestamps are required")
	}
	if e.Attempts < 0 {
		return errors.New("outbox attempts cannot be negative")
	}
	if !e.Status.Valid() {
		return errors.New("outbox status is not supported")
	}
	return nil
}
