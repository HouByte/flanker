package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

type recordingBatchSink struct {
	batches []eventstream.Batch
}

func (s *recordingBatchSink) Publish(_ context.Context, batches []eventstream.Batch) error {
	s.batches = append(s.batches, batches...)
	return nil
}

func TestM2OutboxDispatcherIsWorkspaceIsolated(t *testing.T) {
	h := newM2Harness(t)
	other := h.newOtherPrincipal("dispatch-other")
	ctx := context.Background()

	if _, err := h.todoService.Create(ctx, h.principal, todo.CreateInput{Title: "Workspace A Todo"}); err != nil {
		t.Fatalf("create A Todo: %v", err)
	}
	if _, err := h.todoService.Create(ctx, other, todo.CreateInput{Title: "Workspace B Todo"}); err != nil {
		t.Fatalf("create B Todo: %v", err)
	}

	workspaceA := h.principal.WorkspaceID()
	workspaceB := other.WorkspaceID()
	pendingA, err := h.outbox.Pending(ctx, workspaceA, h.clock.Now(), 100)
	if err != nil {
		t.Fatalf("Pending(workspace A) error = %v", err)
	}
	if len(pendingA) == 0 {
		t.Fatal("workspace A had no pending events")
	}
	for _, event := range pendingA {
		if event.WorkspaceID == nil || *event.WorkspaceID != workspaceA {
			t.Fatalf("workspace A pending leaked event %+v", event)
		}
	}

	pendingB, err := h.outbox.Pending(ctx, workspaceB, h.clock.Now(), 100)
	if err != nil {
		t.Fatalf("Pending(workspace B) error = %v", err)
	}
	if len(pendingB) == 0 {
		t.Fatal("workspace B had no pending events")
	}

	foreignID := pendingB[0].ID
	if err := h.outbox.MarkPublished(ctx, workspaceA, []platform.ID{foreignID}, h.clock.Now()); err != nil {
		t.Fatalf("MarkPublished with foreign event ID error = %v", err)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND id = ? AND status = 'pending'`, workspaceB, foreignID); got != 1 {
		t.Fatalf("foreign event was marked published through workspace A: %d", got)
	}

	sink := &recordingBatchSink{}
	dispatcher, err := eventstream.NewDispatcher(h.outbox, eventstream.NewMerger(0), sink, eventstream.DispatchConfig{
		WorkspaceID: workspaceA,
		Clock:       h.clock,
	})
	if err != nil {
		t.Fatalf("NewDispatcher() error = %v", err)
	}
	if err := dispatcher.DispatchOnce(ctx); err != nil {
		t.Fatalf("DispatchOnce() error = %v", err)
	}
	if len(sink.batches) == 0 {
		t.Fatal("dispatcher published no batches for workspace A")
	}
	for _, batch := range sink.batches {
		if batch.WorkspaceID != workspaceA.String() {
			t.Fatalf("dispatcher published another workspace batch: %+v", batch)
		}
	}

	remainingA, err := h.outbox.Pending(ctx, workspaceA, h.clock.Now(), 100)
	if err != nil {
		t.Fatalf("Pending(A) after dispatch: %v", err)
	}
	if len(remainingA) != 0 {
		t.Fatalf("workspace A pending events after dispatch = %d, want 0", len(remainingA))
	}
	remainingB, err := h.outbox.Pending(ctx, workspaceB, h.clock.Now(), 100)
	if err != nil {
		t.Fatalf("Pending(B) after A dispatch: %v", err)
	}
	if len(remainingB) != len(pendingB) {
		t.Fatalf("workspace B pending events = %d, want %d", len(remainingB), len(pendingB))
	}
}

func TestM2SystemEventsSyncAckSequenceAndIsolation(t *testing.T) {
	h := newM2Harness(t)
	otherWorkspacePrincipal := h.newOtherPrincipal("events-other")
	workspaceA := h.principal.WorkspaceID()
	workspaceB := otherWorkspacePrincipal.WorkspaceID()
	firstConsumerID := h.principal.User.ID.String()

	if _, err := h.todoService.Create(context.Background(), otherWorkspacePrincipal, todo.CreateInput{Title: "Other workspace event"}); err != nil {
		t.Fatalf("create other workspace Todo: %v", err)
	}
	created := createTodoViaGateway(t, h, "Cursor Todo", "cursor-create-key")
	updatedResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_cursor_update", WorkspaceID: workspaceA.String(),
		Capability: todo.CapabilityTodoUpdate,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 1, "title": "Cursor Todo Updated",
		}),
	})
	_ = decodeSuccess[todo.TodoDTO](t, updatedResponse)

	outboxBefore := queryInt(t, h.testEnv, `SELECT count(*) FROM outbox_events WHERE workspace_id = ?`, workspaceA)
	syncResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_sync_1", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{"limit": 100}),
	})
	rawSync := string(mustSuccess(t, syncResponse))
	if !strings.Contains(rawSync, `"event_ids"`) || !strings.Contains(rawSync, `"cursor"`) || !strings.Contains(rawSync, `"next_cursor"`) {
		t.Fatalf("sync response lacks stable batch/cursor metadata: %s", rawSync)
	}
	page := decodeSuccess[gateway.EventsSyncData](t, syncResponse)
	if len(page.Events) != 2 || page.HasMore || page.NextCursor == "" {
		t.Fatalf("first sync page = %+v", page)
	}
	for _, event := range page.Events {
		if event.WorkspaceID != workspaceA.String() || event.Cursor == "" {
			t.Fatalf("sync event leaked workspace or lacked cursor: %+v", event)
		}
	}
	if len(page.Batches) != 1 {
		t.Fatalf("merged sync batch count = %d, want 1 (%+v)", len(page.Batches), page.Batches)
	}
	batch := page.Batches[0]
	if batch.WorkspaceID != workspaceA.String() || batch.TodoID != created.ID || batch.Revision != 2 ||
		len(batch.EventIDs) != 2 || batch.Cursor == "" {
		t.Fatalf("merged sync batch = %+v", batch)
	}
	if strings.Join(batch.Topics, ",") != "todo.created,todo.updated" {
		t.Fatalf("merged sync topics = %v", batch.Topics)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM ui_event_consumers WHERE workspace_id = ? AND consumer_id = ?`, workspaceA, firstConsumerID); got != 0 {
		t.Fatalf("sync peek created %d consumer rows", got)
	}

	spoofedConsumer := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_sync_spoof_consumer", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{"consumer_id": "spoof", "limit": 100}),
	})
	spoofError := mustGatewayError(t, spoofedConsumer, gateway.CodeValidationFailed)
	if spoofError.Field != "consumer_id" {
		t.Fatalf("spoofed consumer error = %+v, want unknown consumer_id field", spoofError)
	}

	firstCursor := page.Events[0].Cursor
	secondCursor := page.Events[1].Cursor
	firstPosition, err := eventstream.DecodeCursor(firstCursor, workspaceA)
	if err != nil {
		t.Fatalf("decode first cursor: %v", err)
	}
	secondPosition, err := eventstream.DecodeCursor(secondCursor, workspaceA)
	if err != nil {
		t.Fatalf("decode second cursor: %v", err)
	}
	if firstPosition.Sequence <= 0 || secondPosition.Sequence <= firstPosition.Sequence {
		t.Fatalf("cursor sequences = %d then %d, want increasing positive sequences", firstPosition.Sequence, secondPosition.Sequence)
	}

	ackFirst := decodeSuccess[gateway.EventsAckData](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_ack_1", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsAck,
		Input:      inputJSON(t, map[string]any{"cursor": firstCursor}),
	}))
	if !ackFirst.Advanced || ackFirst.Cursor != firstCursor {
		t.Fatalf("first ack = %+v", ackFirst)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM ui_event_consumers WHERE workspace_id = ? AND consumer_id = ? AND last_sequence = ?`, workspaceA, firstConsumerID, firstPosition.Sequence); got != 1 {
		t.Fatalf("first ack did not persist user consumer row with sequence %d", firstPosition.Sequence)
	}

	secondUser := h.principal
	secondUser.User.ID = h.mustID()
	secondUser.Membership.UserID = secondUser.User.ID
	secondUser.Actor = identity.Actor{Type: identity.ActorUser, ID: secondUser.User.ID.String()}
	secondUserID := secondUser.User.ID.String()
	otherUserPage := decodeSuccess[gateway.EventsSyncData](t, invokeM2(t, h.gateway, secondUser, gateway.Request{
		RequestID: "req_events_sync_second_user", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{"limit": 100}),
	}))
	if len(otherUserPage.Events) != 2 {
		t.Fatalf("second user sync events = %d, want independent 2 events", len(otherUserPage.Events))
	}
	ackSecondUser := decodeSuccess[gateway.EventsAckData](t, invokeM2(t, h.gateway, secondUser, gateway.Request{
		RequestID: "req_events_ack_second_user", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsAck,
		Input:      inputJSON(t, map[string]any{"cursor": secondCursor}),
	}))
	if !ackSecondUser.Advanced || ackSecondUser.ConsumerID != secondUserID {
		t.Fatalf("second user ack = %+v", ackSecondUser)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM ui_event_consumers WHERE workspace_id = ? AND consumer_id = ? AND last_sequence = ?`, workspaceA, firstConsumerID, firstPosition.Sequence); got != 1 {
		t.Fatalf("second user changed first user consumer cursor")
	}

	resumed := decodeSuccess[gateway.EventsSyncData](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_sync_resumed", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{"limit": 100}),
	}))
	if len(resumed.Events) != 1 || resumed.Events[0].ID != page.Events[1].ID {
		t.Fatalf("resumed sync from persisted sequence cursor = %+v", resumed)
	}
	if resumed.NextCursor != secondCursor {
		t.Fatalf("resumed next cursor = %q, want %q", resumed.NextCursor, secondCursor)
	}
	ackSecond := decodeSuccess[gateway.EventsAckData](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_ack_2", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsAck,
		Input:      inputJSON(t, map[string]any{"cursor": secondCursor}),
	}))
	if !ackSecond.Advanced || ackSecond.Cursor != secondCursor {
		t.Fatalf("second ack = %+v", ackSecond)
	}

	regression := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_ack_rollback", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsAck,
		Input:      inputJSON(t, map[string]any{"cursor": firstCursor}),
	})
	regressionErr := mustGatewayError(t, regression, gateway.CodeConflict)
	if len(regressionErr.Errors) == 0 || regressionErr.Errors[0].Code != "cursor_regression" {
		t.Fatalf("cursor regression error = %+v", regressionErr)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM ui_event_consumers WHERE workspace_id = ? AND consumer_id = ? AND last_sequence = ?`, workspaceA, firstConsumerID, secondPosition.Sequence); got != 1 {
		t.Fatalf("cursor regression changed stored sequence cursor")
	}

	repeatAck := decodeSuccess[gateway.EventsAckData](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_ack_repeat", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsAck,
		Input:      inputJSON(t, map[string]any{"cursor": secondCursor}),
	}))
	if repeatAck.Advanced || repeatAck.Cursor != secondCursor {
		t.Fatalf("repeat ack = %+v", repeatAck)
	}

	forgedCursor, err := eventstream.EncodeCursor(eventstream.Cursor{WorkspaceID: workspaceA, Sequence: 999999})
	if err != nil {
		t.Fatalf("encode forged cursor: %v", err)
	}
	forgedAck := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_ack_forged", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsAck,
		Input:      inputJSON(t, map[string]any{"cursor": forgedCursor}),
	})
	mustGatewayError(t, forgedAck, gateway.CodeInvalidCursor)

	emptyPage := decodeSuccess[gateway.EventsSyncData](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_sync_empty", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{}),
	}))
	if len(emptyPage.Events) != 0 || len(emptyPage.Batches) != 0 || emptyPage.NextCursor != secondCursor || emptyPage.HasMore {
		t.Fatalf("empty sync page = %+v", emptyPage)
	}

	otherPage := decodeSuccess[gateway.EventsSyncData](t, invokeM2(t, h.gateway, otherWorkspacePrincipal, gateway.Request{
		RequestID: "req_events_sync_other", WorkspaceID: workspaceB.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{}),
	}))
	if len(otherPage.Events) == 0 {
		t.Fatal("other workspace sync returned no events")
	}
	for _, event := range otherPage.Events {
		if event.WorkspaceID != workspaceB.String() {
			t.Fatalf("other workspace sync leaked event %+v", event)
		}
	}
	crossWorkspaceCursor := otherPage.Events[0].Cursor
	crossAck := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_events_ack_cross_workspace", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsAck,
		Input:      inputJSON(t, map[string]any{"cursor": crossWorkspaceCursor}),
	})
	mustGatewayError(t, crossAck, gateway.CodeInvalidCursor)

	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM outbox_events WHERE workspace_id = ?`, workspaceA); got != outboxBefore {
		t.Fatalf("ack deleted outbox events: before=%d after=%d", outboxBefore, got)
	}

	noWorkspaceRead := wrapM2Harness(t, h.testEnv, gateway.StaticScopeResolver{
		ScopesFor: func(identity.Principal) []capability.Scope {
			return []capability.Scope{
				capability.ScopeTodoRead, capability.ScopeTodoWrite, capability.ScopeTodoComplete,
				capability.ScopeTagRead, capability.ScopeTagWrite,
			}
		},
	})
	scopeDenied := invokeM2(t, noWorkspaceRead.gateway, h.principal, gateway.Request{
		RequestID: "req_events_sync_no_scope", WorkspaceID: workspaceA.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{}),
	})
	mustGatewayError(t, scopeDenied, gateway.CodePermissionDenied)
}

func TestM2TodoDetailReadUsesSingleSnapshot(t *testing.T) {
	env := newTestEnv(t)
	ctx := context.Background()
	workspaceID := env.principal.WorkspaceID()
	created, err := env.todoService.Create(ctx, env.principal, todo.CreateInput{Title: "Snapshot detail"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	links := todo.NewLinkService(env.todos, env.todos, env.ids, env.clock)
	_, linked, err := links.Add(ctx, env.principal, created.ID, 1, todo.AddLinkInput{
		Relation: "related", TargetType: "conversation", TargetID: "conv-snapshot",
	})
	if err != nil {
		t.Fatalf("Link Add() error = %v", err)
	}

	seamCalled := false
	env.todos.beforeDetailLinks = func() {
		if seamCalled {
			return
		}
		seamCalled = true
		updatedAt := platform.UnixMillis(env.clock.Now().Add(time.Second))
		err := env.db.WriteTx(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE todos SET revision = 3, updated_at_ms = ? WHERE workspace_id = ? AND id = ?`,
				updatedAt, workspaceID.String(), created.ID.String(),
			); err != nil {
				return err
			}
			_, err := tx.ExecContext(
				ctx,
				`DELETE FROM todo_links WHERE workspace_id = ? AND todo_id = ? AND id = ?`,
				workspaceID.String(), created.ID.String(), linked.ID.String(),
			)
			return err
		})
		if err != nil {
			t.Errorf("concurrent detail mutation: %v", err)
		}
	}
	t.Cleanup(func() { env.todos.beforeDetailLinks = nil })

	detail, linkList, err := env.todos.GetTodoWithLinks(ctx, workspaceID, created.ID)
	if err != nil {
		t.Fatalf("GetTodoWithLinks() error = %v", err)
	}
	if !seamCalled {
		t.Fatal("detail snapshot test seam was not called")
	}
	if detail.Revision != 2 || len(linkList) != 1 || linkList[0].ID != linked.ID {
		t.Fatalf("detail snapshot = revision:%d links:%+v, want consistent revision 2 with one link", detail.Revision, linkList)
	}

	env.todos.beforeDetailLinks = nil
	fresh, freshLinks, err := env.todos.GetTodoWithLinks(ctx, workspaceID, created.ID)
	if err != nil {
		t.Fatalf("fresh GetTodoWithLinks() error = %v", err)
	}
	if fresh.Revision != 3 || len(freshLinks) != 0 {
		t.Fatalf("fresh detail = revision:%d links:%+v, want revision 3 with no links", fresh.Revision, freshLinks)
	}
}

func TestM2MutationCleansExpiredIdempotency(t *testing.T) {
	h := newM2Harness(t)
	now := h.clock.Now()
	nowMs := platform.UnixMillis(now)
	workspaceID := h.principal.WorkspaceID()

	expiredKey := gateway.IdempotencyKey{
		WorkspaceID: workspaceID, PrincipalHash: strings.Repeat("a", 64),
		Capability: todo.CapabilityTodoUpdate, KeyHash: "expired-key-hash",
	}
	liveKey := gateway.IdempotencyKey{
		WorkspaceID: workspaceID, PrincipalHash: strings.Repeat("b", 64),
		Capability: todo.CapabilityTodoUpdate, KeyHash: "live-key-hash",
	}
	for _, record := range []gateway.IdempotencyRecord{
		{
			IdempotencyKey: expiredKey, RequestHash: "expired-request",
			ResultJSON:  json.RawMessage(`{"expired":true}`),
			CreatedAtMs: nowMs - 2000, UpdatedAtMs: nowMs - 2000, ExpiresAtMs: nowMs,
		},
		{
			IdempotencyKey: liveKey, RequestHash: "live-request",
			ResultJSON:  json.RawMessage(`{"live":true}`),
			CreatedAtMs: nowMs - 1000, UpdatedAtMs: nowMs - 1000, ExpiresAtMs: nowMs + 3600000,
		},
	} {
		if err := h.store.SaveIdempotency(context.Background(), record); err != nil {
			t.Fatalf("save fixture idempotency record: %v", err)
		}
	}

	createTodoViaGateway(t, h, "Triggers cleanup", "fresh-random-key")

	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM capability_idempotency WHERE key_hash = ?`, expiredKey.KeyHash); got != 0 {
		t.Fatalf("expired idempotency row count = %d, want 0", got)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM capability_idempotency WHERE key_hash = ?`, liveKey.KeyHash); got != 1 {
		t.Fatalf("live idempotency row count = %d, want 1", got)
	}
}

func TestM2TagCreationActorBoundaries(t *testing.T) {
	h := newM2Harness(t)
	ctx := context.Background()
	if _, err := h.tagService.Ensure(ctx, h.principal, []string{"existing"}); err != nil {
		t.Fatalf("seed existing tag: %v", err)
	}

	for _, actorType := range []identity.ActorType{identity.ActorAgent, identity.ActorMCPClient} {
		actor := h.principal
		actor.Actor = identity.Actor{Type: actorType, ID: string(actorType) + "-tag-test"}
		newTag := "new-" + string(actorType)
		canCreate := actorType == identity.ActorMCPClient

		_, err := h.todoService.Create(ctx, actor, todo.CreateInput{
			Title: "Service create " + string(actorType), TagNames: []string{newTag},
		})
		if canCreate && err != nil {
			t.Fatalf("Service Create(%s) error = %v, want nil", actorType, err)
		}
		if !canCreate && !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("Service Create(%s) error = %v, want forbidden", actorType, err)
		}
		wantTags := 0
		if canCreate {
			wantTags = 1
		}
		if got := queryInt(t, h.testEnv, `SELECT count(*) FROM tags WHERE normalized_key = ?`, newTag); got != wantTags {
			t.Fatalf("Service Create(%s) created %d tags, want %d", actorType, got, wantTags)
		}

		existingAttachment, err := h.todoService.Create(ctx, actor, todo.CreateInput{
			Title: "Service existing " + string(actorType), TagNames: []string{"existing"},
		})
		if err != nil {
			t.Fatalf("Service Create(%s, existing tag) error = %v", actorType, err)
		}
		if len(existingAttachment.Tags) != 1 || existingAttachment.Tags[0].Name != "existing" {
			t.Fatalf("existing tag attachment = %+v", existingAttachment.Tags)
		}

		gatewayTag := "gateway-" + string(actorType)
		created := invokeM2(t, h.gateway, actor, gateway.Request{
			RequestID: "req_" + string(actorType) + "_tag_create", WorkspaceID: h.principal.WorkspaceID().String(),
			Capability: todo.CapabilityTodoCreate,
			Input: inputJSON(t, map[string]any{
				"title": "Gateway create " + string(actorType), "tag_names": []string{gatewayTag},
			}),
			IdempotencyKey: "gateway-" + string(actorType) + "-key",
		})
		wantGatewayTags := 0
		if canCreate {
			if created.Error != nil {
				t.Fatalf("gateway Create(%s) error = %+v", actorType, created.Error)
			}
			wantGatewayTags = 1
		} else {
			mustGatewayError(t, created, gateway.CodePermissionDenied)
		}
		if got := queryInt(t, h.testEnv, `SELECT count(*) FROM tags WHERE normalized_key = ?`, gatewayTag); got != wantGatewayTags {
			t.Fatalf("gateway Create(%s) created %d tags, want %d", actorType, got, wantGatewayTags)
		}

		allowed := invokeM2(t, h.gateway, actor, gateway.Request{
			RequestID: "req_" + string(actorType) + "_existing", WorkspaceID: h.principal.WorkspaceID().String(),
			Capability: todo.CapabilityTodoCreate,
			Input: inputJSON(t, map[string]any{
				"title": "Gateway existing " + string(actorType), "tag_names": []string{"existing"},
			}),
			IdempotencyKey: "gateway-" + string(actorType) + "-existing-key",
		})
		_ = decodeSuccess[todo.TodoDTO](t, allowed)
	}
}

func TestM2SystemEventsSyncUsesCommitSequenceForOutOfOrderTimestamps(t *testing.T) {
	h := newM2Harness(t)
	ctx := context.Background()
	workspaceID := h.principal.WorkspaceID()
	todoID := h.mustID()
	base := h.clock.Now()
	later := base.Add(time.Hour)
	earlier := base
	middle := base.Add(30 * time.Minute)

	makeEvent := func(occurredAt time.Time, revision platform.Revision) outbox.Event {
		t.Helper()
		event, err := outbox.NewEvent(
			h.mustID(), &workspaceID, outbox.TopicTodoUpdated, outbox.AggregateTodo, todoID.String(),
			outbox.TodoEventPayload{
				WorkspaceID: workspaceID.String(), TodoID: todoID.String(), Revision: revision,
				Status: "open", ActorType: "user", ActorID: h.principal.User.ID.String(),
			},
			occurredAt,
		)
		if err != nil {
			t.Fatalf("outbox.NewEvent() error = %v", err)
		}
		return event
	}

	first := makeEvent(later, 1)
	second := makeEvent(earlier, 2)
	third := makeEvent(middle, 3)
	err := h.db.WriteTx(ctx, func(tx *sql.Tx) error {
		var err error
		if first, err = insertOutboxTx(ctx, tx, first); err != nil {
			return err
		}
		if second, err = insertOutboxTx(ctx, tx, second); err != nil {
			return err
		}
		if third, err = insertOutboxTx(ctx, tx, third); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("insert out-of-order outbox events: %v", err)
	}
	if !(first.Sequence > 0 && second.Sequence > first.Sequence && third.Sequence > second.Sequence) {
		t.Fatalf("insert sequences = %d, %d, %d, want increasing sequences", first.Sequence, second.Sequence, third.Sequence)
	}

	pageOne := decodeSuccess[gateway.EventsSyncData](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_sequence_page_1", WorkspaceID: workspaceID.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{"limit": 1}),
	}))
	if len(pageOne.Events) != 1 || pageOne.Events[0].ID != first.ID.String() || !pageOne.HasMore {
		t.Fatalf("first sequence page = %+v", pageOne)
	}
	cursor, err := eventstream.DecodeCursor(pageOne.NextCursor, workspaceID)
	if err != nil || cursor.Sequence != first.Sequence {
		t.Fatalf("first page cursor = %+v, err = %v, want sequence %d", cursor, err, first.Sequence)
	}

	pageTwo := decodeSuccess[gateway.EventsSyncData](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_sequence_page_2", WorkspaceID: workspaceID.String(),
		Capability: gateway.CapabilitySystemEventsSync,
		Input:      inputJSON(t, map[string]any{"cursor": pageOne.NextCursor, "limit": 10}),
	}))
	if len(pageTwo.Events) != 2 || pageTwo.Events[0].ID != second.ID.String() || pageTwo.Events[1].ID != third.ID.String() {
		t.Fatalf("second sequence page = %+v, want earlier-committed events in sequence order", pageTwo)
	}
	if pageTwo.Events[0].OccurredAtMs >= pageOne.Events[0].OccurredAtMs {
		t.Fatalf("out-of-order event timestamp = %d, first event timestamp = %d", pageTwo.Events[0].OccurredAtMs, pageOne.Events[0].OccurredAtMs)
	}

	direct, err := h.outbox.ListEventsAfter(ctx, workspaceID, first.Sequence, 10)
	if err != nil {
		t.Fatalf("ListEventsAfter() error = %v", err)
	}
	if len(direct) != 2 || direct[0].ID != second.ID || direct[1].ID != third.ID ||
		direct[0].Sequence != second.Sequence || direct[1].Sequence != third.Sequence {
		t.Fatalf("ListEventsAfter(sequence) = %+v", direct)
	}
}
