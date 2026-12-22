package eventstream

import "github.com/HouByte/flanker/internal/platform"

// EventName is the Wails runtime channel carrying compact merged event batches.
const EventName = "flanker:events"

// ReminderDueNotice preserves a reminder-due occurrence inside a merged batch.
type ReminderDueNotice struct {
	ReminderID   string            `json:"reminder_id"`
	TodoID       string            `json:"todo_id"`
	RemindAtMs   int64             `json:"remind_at_ms"`
	FiredAtMs    int64             `json:"fired_at_ms"`
	TodoRevision platform.Revision `json:"todo_revision"`
}

// Batch is a compact UI refresh instruction for one workspace aggregate.
type Batch struct {
	WorkspaceID     string              `json:"workspace_id"`
	AggregateType   string              `json:"aggregate_type"`
	AggregateID     string              `json:"aggregate_id"`
	TodoID          string              `json:"todo_id,omitempty"`
	Revision        platform.Revision   `json:"revision,omitempty"`
	Topics          []string            `json:"topics"`
	ReminderDue     []ReminderDueNotice `json:"reminder_due,omitempty"`
	AffectedTodoIDs []string            `json:"affected_todo_ids,omitempty"`
	OccurredAtMs    int64               `json:"occurred_at_ms"`
	EmittedAtMs     int64               `json:"emitted_at_ms"`
	EventIDs        []platform.ID       `json:"event_ids"`
	Cursor          string              `json:"cursor"`
}

// Envelope is the payload emitted on EventName.
type Envelope struct {
	Batches []Batch `json:"batches"`
	Cursor  string  `json:"cursor,omitempty"`
}
