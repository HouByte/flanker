package eventstream

import (
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

type pendingBatch struct {
	batch           Batch
	deadline        time.Time
	topics          map[string]struct{}
	eventIDs        []platform.ID
	affectedTodoIDs map[string]struct{}
	maxCursor       Cursor
	hasCursor       bool
}

// Merger coalesces outbox events for the same workspace aggregate over a configured window.
type Merger struct {
	window  time.Duration
	mu      sync.Mutex
	pending map[string]*pendingBatch
	seen    map[platform.ID]string
}

// NewMerger creates an in-memory event merger with a configurable coalescing window.
func NewMerger(window time.Duration) *Merger {
	if window < 0 {
		window = 0
	}
	return &Merger{
		window:  window,
		pending: make(map[string]*pendingBatch),
		seen:    make(map[platform.ID]string),
	}
}

// Add ingests one outbox event. Duplicate event IDs are ignored until their batch flushes.
func (m *Merger) Add(event outbox.Event, now time.Time) error {
	if !event.ID.Valid() {
		return platform.NewValidation("event_id", "invalid", "outbox event ID must be a canonical ULID")
	}
	if now.IsZero() {
		return platform.NewValidation("now", "required", "merge time is required")
	}

	var payload struct {
		WorkspaceID     string            `json:"workspace_id"`
		TodoID          string            `json:"todo_id"`
		Revision        platform.Revision `json:"revision"`
		TodoRevision    platform.Revision `json:"todo_revision"`
		ReminderID      string            `json:"reminder_id"`
		RemindAtMs      int64             `json:"remind_at_ms"`
		FiredAtMs       int64             `json:"fired_at_ms"`
		AffectedTodoIDs []string          `json:"affected_todo_ids"`
	}
	_ = json.Unmarshal(event.Payload, &payload)

	workspaceID := ""
	if event.WorkspaceID != nil {
		workspaceID = event.WorkspaceID.String()
	} else if payload.WorkspaceID != "" {
		workspaceID = payload.WorkspaceID
	}
	var eventCursor Cursor
	hasEventCursor := false
	if parsedWorkspace, parseErr := platform.ParseID(workspaceID); parseErr == nil {
		if cursor, cursorErr := CursorForEvent(event); cursorErr == nil && cursor.WorkspaceID == parsedWorkspace {
			eventCursor = cursor
			hasEventCursor = true
		}
	}
	aggregateType := event.AggregateType
	aggregateID := event.AggregateID
	todoID := payload.TodoID
	if todoID != "" {
		aggregateType = "todo"
		aggregateID = todoID
	} else if event.Topic == outbox.TopicReminderDue && payload.ReminderID != "" {
		aggregateType = outbox.AggregateReminder
		aggregateID = payload.ReminderID
	}
	key := workspaceID + "|" + aggregateType + "|" + aggregateID

	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.seen[event.ID]; exists {
		return nil
	}
	item, exists := m.pending[key]
	if !exists {
		item = &pendingBatch{
			batch: Batch{
				WorkspaceID:   workspaceID,
				AggregateType: aggregateType,
				AggregateID:   aggregateID,
				OccurredAtMs:  platform.UnixMillis(platform.NormalizeTime(event.OccurredAt)),
			},
			deadline:        now.Add(m.window),
			topics:          make(map[string]struct{}),
			affectedTodoIDs: make(map[string]struct{}),
		}
		if todoID != "" {
			item.batch.TodoID = todoID
		}
		m.pending[key] = item
	}

	revision := payload.Revision
	if payload.TodoRevision > revision {
		revision = payload.TodoRevision
	}
	if revision > item.batch.Revision {
		item.batch.Revision = revision
	}
	if hasEventCursor && (!item.hasCursor || CompareCursors(eventCursor, item.maxCursor) > 0) {
		item.maxCursor = eventCursor
		item.hasCursor = true
	}
	item.topics[event.Topic] = struct{}{}
	item.eventIDs = append(item.eventIDs, event.ID)
	m.seen[event.ID] = key

	if event.Topic == outbox.TopicReminderDue {
		item.batch.ReminderDue = append(item.batch.ReminderDue, ReminderDueNotice{
			ReminderID: payload.ReminderID, TodoID: payload.TodoID,
			RemindAtMs: payload.RemindAtMs, FiredAtMs: payload.FiredAtMs,
			TodoRevision: payload.TodoRevision,
		})
	}
	for _, affected := range payload.AffectedTodoIDs {
		if affected != "" {
			item.affectedTodoIDs[affected] = struct{}{}
		}
	}
	return nil
}

// Has reports whether an event is currently pending in the merger.
func (m *Merger) Has(eventID platform.ID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, exists := m.seen[eventID]
	return exists
}

// NextDeadline returns the earliest time a pending batch becomes ready.
func (m *Merger) NextDeadline() (time.Time, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var earliest time.Time
	found := false
	for _, item := range m.pending {
		if !found || item.deadline.Before(earliest) {
			earliest = item.deadline
			found = true
		}
	}
	return earliest, found
}

// Len reports the number of pending aggregate batches.
func (m *Merger) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.pending)
}

// Flush returns ready batches, or all batches when force is true, and clears them.
func (m *Merger) Flush(now time.Time, force bool) []Batch {
	m.mu.Lock()
	defer m.mu.Unlock()

	readyKeys := make([]string, 0)
	for key, item := range m.pending {
		if force || !now.Before(item.deadline) {
			readyKeys = append(readyKeys, key)
		}
	}
	sort.Strings(readyKeys)
	batches := make([]Batch, 0, len(readyKeys))
	for _, key := range readyKeys {
		item := m.pending[key]
		batch := item.batch
		batch.Topics = make([]string, 0, len(item.topics))
		for topic := range item.topics {
			batch.Topics = append(batch.Topics, topic)
		}
		sort.Strings(batch.Topics)
		batch.AffectedTodoIDs = make([]string, 0, len(item.affectedTodoIDs))
		for id := range item.affectedTodoIDs {
			batch.AffectedTodoIDs = append(batch.AffectedTodoIDs, id)
		}
		sort.Strings(batch.AffectedTodoIDs)
		batch.EventIDs = append([]platform.ID(nil), item.eventIDs...)
		if item.hasCursor {
			batch.Cursor, _ = EncodeCursor(item.maxCursor)
		}
		batch.EmittedAtMs = platform.UnixMillis(platform.NormalizeTime(now))
		batches = append(batches, batch)
		for _, eventID := range item.eventIDs {
			delete(m.seen, eventID)
		}
		delete(m.pending, key)
	}
	sort.Slice(batches, func(i, j int) bool {
		if batches[i].WorkspaceID != batches[j].WorkspaceID {
			return batches[i].WorkspaceID < batches[j].WorkspaceID
		}
		if batches[i].AggregateType != batches[j].AggregateType {
			return batches[i].AggregateType < batches[j].AggregateType
		}
		return batches[i].AggregateID < batches[j].AggregateID
	})
	return batches
}
