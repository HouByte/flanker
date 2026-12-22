package outbox

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

func TestNewEventEncodesStablePayload(t *testing.T) {
	workspaceID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	eventID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAW")
	at := time.Date(2026, 12, 22, 1, 2, 3, 456789000, time.UTC)

	event, err := NewEvent(
		eventID,
		&workspaceID,
		TopicTodoCreated,
		AggregateTodo,
		"01ARZ3NDEKTSV4RRFFQ69G5FAX",
		TodoEventPayload{
			WorkspaceID: workspaceID.String(),
			TodoID:      "01ARZ3NDEKTSV4RRFFQ69G5FAX",
			Revision:    1,
			Status:      "open",
			ActorType:   "user",
			ActorID:     "user-1",
		},
		at,
	)
	if err != nil {
		t.Fatalf("NewEvent() error = %v", err)
	}
	if event.Status != StatusPending || event.EventVersion != 1 {
		t.Fatalf("event status/version = %q/%d, want pending/1", event.Status, event.EventVersion)
	}
	if event.OccurredAt.Nanosecond()%int(time.Millisecond) != 0 {
		t.Fatalf("occurred time kept sub-millisecond precision: %v", event.OccurredAt)
	}

	var payload TodoEventPayload
	if err := json.Unmarshal(event.Payload, &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if payload.TodoID != "01ARZ3NDEKTSV4RRFFQ69G5FAX" || payload.Revision != 1 {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestNewEventRejectsInvalidInput(t *testing.T) {
	workspaceID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	eventID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAW")
	now := time.Now().UTC()

	if _, err := NewEvent("bad", &workspaceID, TopicTodoCreated, AggregateTodo, "id", map[string]string{"x": "y"}, now); err == nil {
		t.Fatal("NewEvent() accepted invalid event ID")
	}
	if _, err := NewEvent(eventID, &workspaceID, "", AggregateTodo, "id", map[string]string{"x": "y"}, now); err == nil {
		t.Fatal("NewEvent() accepted empty topic")
	}
	if _, err := NewEvent(eventID, &workspaceID, TopicTodoCreated, AggregateTodo, "id", func() {}, now); err == nil {
		t.Fatal("NewEvent() accepted non-JSON payload")
	}
}
