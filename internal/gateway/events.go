package gateway

import (
	"context"
	"encoding/json"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// CapabilitySystemEventsSync replays durable UI events after a consumer cursor.
	CapabilitySystemEventsSync = "system.events.sync"
	// CapabilitySystemEventsAck advances a consumer cursor without deleting outbox events.
	CapabilitySystemEventsAck = "system.events.ack"

	defaultEventsSyncLimit = 50
	maxEventsSyncLimit     = 200
)

// UIEventStore exposes durable outbox replay and per-consumer cursors.
type UIEventStore interface {
	ListEventsAfter(ctx context.Context, workspaceID platform.ID, afterSequence int64, limit int) ([]outbox.Event, error)
	ConsumerCursor(ctx context.Context, workspaceID platform.ID, consumerID string) (eventstream.Cursor, bool, error)
	AdvanceConsumerCursor(ctx context.Context, workspaceID platform.ID, consumerID string, cursor eventstream.Cursor, now time.Time) (eventstream.Cursor, bool, error)
}

// EventRecord is one factual outbox event returned by system.events.sync.
type EventRecord struct {
	ID            string          `json:"id"`
	WorkspaceID   string          `json:"workspace_id"`
	Topic         string          `json:"topic"`
	AggregateType string          `json:"aggregate_type"`
	AggregateID   string          `json:"aggregate_id"`
	Payload       json.RawMessage `json:"payload"`
	OccurredAtMs  int64           `json:"occurred_at_ms"`
	Cursor        string          `json:"cursor"`
}

// EventsSyncData is the durable UI event replay page.
type EventsSyncData struct {
	Events     []EventRecord       `json:"events"`
	Batches    []eventstream.Batch `json:"batches"`
	NextCursor string              `json:"next_cursor"`
	HasMore    bool                `json:"has_more"`
}

// EventsAckData reports the effective consumer cursor after a monotonic ack.
type EventsAckData struct {
	ConsumerID string `json:"consumer_id"`
	Cursor     string `json:"cursor"`
	Advanced   bool   `json:"advanced"`
}

type eventsSyncInput struct {
	Cursor string `json:"cursor"`
	Limit  int    `json:"limit"`
}

type eventsAckInput struct {
	Cursor string `json:"cursor"`
}

func eventSyncDefinitions(store UIEventStore, clock platform.Clock) []capability.Definition {
	eventRecordSchema := capability.ObjectSchema(map[string]any{
		"id":             capability.StringSchema(),
		"workspace_id":   capability.StringSchema(),
		"topic":          capability.StringSchema(),
		"aggregate_type": capability.StringSchema(),
		"aggregate_id":   capability.StringSchema(),
		"payload":        capability.AnySchema(),
		"occurred_at_ms": capability.IntegerSchema(),
		"cursor":         capability.StringSchema(),
	}, "id", "workspace_id", "topic", "aggregate_type", "aggregate_id", "payload", "occurred_at_ms", "cursor")
	batchSchema := capability.ObjectSchema(map[string]any{
		"workspace_id":      capability.StringSchema(),
		"aggregate_type":    capability.StringSchema(),
		"aggregate_id":      capability.StringSchema(),
		"todo_id":           capability.StringSchema(),
		"revision":          capability.IntegerSchema(),
		"topics":            capability.ArraySchema(capability.StringSchema()),
		"reminder_due":      capability.ArraySchema(capability.AnySchema()),
		"affected_todo_ids": capability.ArraySchema(capability.StringSchema()),
		"occurred_at_ms":    capability.IntegerSchema(),
		"emitted_at_ms":     capability.IntegerSchema(),
		"event_ids":         capability.ArraySchema(capability.StringSchema()),
		"cursor":            capability.StringSchema(),
	}, "workspace_id", "aggregate_type", "aggregate_id", "topics", "occurred_at_ms", "emitted_at_ms", "event_ids", "cursor")
	syncOutput := capability.ObjectSchema(map[string]any{
		"events":      capability.ArraySchema(eventRecordSchema),
		"batches":     capability.ArraySchema(batchSchema),
		"next_cursor": capability.StringSchema(),
		"has_more":    capability.BooleanSchema(),
	}, "events", "batches", "next_cursor", "has_more")
	ackOutput := capability.ObjectSchema(map[string]any{
		"consumer_id": capability.StringSchema(),
		"cursor":      capability.StringSchema(),
		"advanced":    capability.BooleanSchema(),
	}, "consumer_id", "cursor", "advanced")
	inputID := capability.ObjectSchema(map[string]any{
		"cursor": capability.StringSchema(),
		"limit":  capability.IntegerSchema(),
	})

	return []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name: CapabilitySystemEventsSync, Title: "Sync UI events",
				Description: "Replay durable workspace outbox events and merged UI batches after a consumer cursor.",
				InputSchema: inputID, OutputSchema: syncOutput,
				RequiredScope: capability.ScopeWorkspaceRead, Idempotency: capability.IdempotencyNone,
				EmittedEvents: []string{}, TargetType: "ui_event_consumer", WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				return handleEventsSync(ctx, call, store, clock)
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name: CapabilitySystemEventsAck, Title: "Acknowledge UI events",
				Description: "Monotonically advance one consumer cursor without deleting outbox events.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"cursor": capability.StringSchema(),
				}, "cursor"),
				OutputSchema: ackOutput, RequiredScope: capability.ScopeWorkspaceRead,
				Idempotency: capability.IdempotencyOptional, EmittedEvents: []string{},
				TargetType: "ui_event_consumer", Mutating: true, WorkspaceScoped: true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				return handleEventsAck(ctx, call, store, clock)
			},
		},
	}
}

func handleEventsSync(ctx context.Context, call capability.Call, store UIEventStore, clock platform.Clock) (any, error) {
	if store == nil {
		return nil, platform.NewValidation("events", "unconfigured", "UI event store is required")
	}
	var input eventsSyncInput
	if err := capability.DecodeObject(call.Input, &input); err != nil {
		return nil, err
	}
	consumerID := consumerIDForCall(call)
	limit := input.Limit
	if limit == 0 {
		limit = defaultEventsSyncLimit
	}
	if limit < 1 || limit > maxEventsSyncLimit {
		return nil, platform.NewValidation("limit", "out_of_range", "limit must be between 1 and 200")
	}
	workspaceID := call.Principal.WorkspaceID()
	var cursor eventstream.Cursor
	var cursorToken string
	var err error
	if input.Cursor != "" {
		cursor, err = eventstream.DecodeCursor(input.Cursor, workspaceID)
		if err != nil {
			return nil, err
		}
		cursorToken, err = eventstream.EncodeCursor(cursor)
		if err != nil {
			return nil, err
		}
	} else {
		stored, found, err := store.ConsumerCursor(ctx, workspaceID, consumerID)
		if err != nil {
			return nil, err
		}
		if found {
			cursor = stored
			cursorToken, err = eventstream.EncodeCursor(stored)
			if err != nil {
				return nil, err
			}
		}
	}

	events, err := store.ListEventsAfter(ctx, workspaceID, cursor.Sequence, limit+1)
	if err != nil {
		return nil, err
	}
	hasMore := len(events) > limit
	if hasMore {
		events = events[:limit]
	}

	now := platform.NormalizeTime(clock.Now())
	records := make([]EventRecord, 0, len(events))
	merger := eventstream.NewMerger(0)
	for _, event := range events {
		eventCursor, err := eventstream.CursorForEvent(event)
		if err != nil {
			return nil, err
		}
		encodedCursor, err := eventstream.EncodeCursor(eventCursor)
		if err != nil {
			return nil, err
		}
		records = append(records, EventRecord{
			ID: event.ID.String(), WorkspaceID: eventCursor.WorkspaceID.String(),
			Topic: event.Topic, AggregateType: event.AggregateType, AggregateID: event.AggregateID,
			Payload: append(json.RawMessage(nil), event.Payload...), OccurredAtMs: platform.UnixMillis(platform.NormalizeTime(event.OccurredAt)),
			Cursor: encodedCursor,
		})
		if err := merger.Add(event, now); err != nil {
			return nil, err
		}
	}
	batches := merger.Flush(now, true)
	if batches == nil {
		batches = []eventstream.Batch{}
	}
	nextCursor := cursorToken
	if len(events) > 0 {
		lastCursor, err := eventstream.CursorForEvent(events[len(events)-1])
		if err != nil {
			return nil, err
		}
		nextCursor, err = eventstream.EncodeCursor(lastCursor)
		if err != nil {
			return nil, err
		}
	}
	return EventsSyncData{Events: records, Batches: batches, NextCursor: nextCursor, HasMore: hasMore}, nil
}

func handleEventsAck(ctx context.Context, call capability.Call, store UIEventStore, clock platform.Clock) (any, error) {
	if store == nil {
		return nil, platform.NewValidation("events", "unconfigured", "UI event store is required")
	}
	var input eventsAckInput
	if err := capability.DecodeObject(call.Input, &input); err != nil {
		return nil, err
	}
	consumerID := consumerIDForCall(call)
	if input.Cursor == "" {
		return nil, platform.NewValidation("cursor", "required", "cursor is required")
	}
	workspaceID := call.Principal.WorkspaceID()
	cursor, err := eventstream.DecodeCursor(input.Cursor, workspaceID)
	if err != nil {
		return nil, err
	}
	now := platform.NormalizeTime(clock.Now())
	effective, advanced, err := store.AdvanceConsumerCursor(ctx, workspaceID, consumerID, cursor, now)
	if err != nil {
		return nil, err
	}
	encoded, err := eventstream.EncodeCursor(effective)
	if err != nil {
		return nil, err
	}
	return EventsAckData{ConsumerID: consumerID, Cursor: encoded, Advanced: advanced}, nil
}

func consumerIDForCall(call capability.Call) string {
	return call.Principal.User.ID.String()
}
