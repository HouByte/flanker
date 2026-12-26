package sqlite

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

type m2Harness struct {
	*testEnv
	gateway *gateway.Gateway
	store   *GatewayStore
	links   *todo.LinkService
	defs    []capability.Definition
}

func newM2Harness(t *testing.T) *m2Harness {
	t.Helper()
	return wrapM2Harness(t, newTestEnv(t), gateway.OwnerScopeResolver{})
}

func wrapM2Harness(t *testing.T, env *testEnv, resolver gateway.ScopeResolver) *m2Harness {
	t.Helper()
	links := todo.NewLinkService(env.todos, env.todos, env.ids, env.clock)
	defs := todo.CapabilityDefinitions(env.todoService, env.tagService, links, env.statusLabelService)
	store := NewGatewayStore(env.db)
	gw, err := gateway.New(defs, store, gateway.Options{
		Clock:  env.clock,
		IDs:    env.ids,
		Scopes: resolver,
		Events: env.outbox,
	})
	if err != nil {
		t.Fatalf("gateway.New() error = %v", err)
	}
	return &m2Harness{testEnv: env, gateway: gw, store: store, links: links, defs: defs}
}

func invokeM2(t *testing.T, gw *gateway.Gateway, principal identity.Principal, request gateway.Request) gateway.Envelope {
	t.Helper()
	if request.RequestID == "" {
		request.RequestID = "req_" + strings.ReplaceAll(t.Name(), "/", "_")
	}
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal gateway request: %v", err)
	}
	return gw.InvokeJSON(context.Background(), principal, encoded, request.RequestID)
}

func inputJSON(t *testing.T, value any) json.RawMessage {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal request input: %v", err)
	}
	return encoded
}

func mustSuccess(t *testing.T, response gateway.Envelope) json.RawMessage {
	t.Helper()
	if response.Error != nil {
		t.Fatalf("gateway error = %+v", response.Error)
	}
	if len(response.Data) == 0 || !json.Valid(response.Data) {
		t.Fatalf("gateway returned invalid data: %q", string(response.Data))
	}
	return response.Data
}

func decodeSuccess[T any](t *testing.T, response gateway.Envelope) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(mustSuccess(t, response), &value); err != nil {
		t.Fatalf("decode gateway data: %v", err)
	}
	return value
}

func mustGatewayError(t *testing.T, response gateway.Envelope, code string) *gateway.Error {
	t.Helper()
	if response.Error == nil {
		t.Fatalf("gateway succeeded with data %s, want error %s", string(response.Data), code)
	}
	if response.Error.Code != code {
		t.Fatalf("gateway error code = %q, want %q (%+v)", response.Error.Code, code, response.Error)
	}
	return response.Error
}

func createTodoViaGateway(t *testing.T, h *m2Harness, title, key string) todo.TodoDTO {
	t.Helper()
	response := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID:      "req_create_" + strings.ReplaceAll(title, " ", "_"),
		WorkspaceID:    h.principal.WorkspaceID().String(),
		Capability:     todo.CapabilityTodoCreate,
		Input:          inputJSON(t, map[string]any{"title": title}),
		IdempotencyKey: key,
	})
	return decodeSuccess[todo.TodoDTO](t, response)
}

func queryInt(t *testing.T, env *testEnv, query string, args ...any) int {
	t.Helper()
	var count int
	if err := env.db.Reader().QueryRowContext(context.Background(), query, args...).Scan(&count); err != nil {
		t.Fatalf("query count (%s): %v", query, err)
	}
	return count
}

type auditRow struct {
	WorkspaceID string
	Capability  string
	TargetType  string
	TargetID    string
	ActorType   string
	ActorID     string
	Outcome     string
	ErrorCode   string
	Replayed    int
	DurationMS  int64
}

func auditForRequest(t *testing.T, env *testEnv, requestID string) auditRow {
	t.Helper()
	var row auditRow
	var workspaceID sql.NullString
	err := env.db.Reader().QueryRowContext(
		context.Background(),
		`SELECT workspace_id, capability, target_type, target_id, actor_type, actor_id, outcome,
		        error_code, replayed, duration_ms
		 FROM capability_audit_logs WHERE request_id = ? ORDER BY created_at_ms DESC, id DESC LIMIT 1`,
		requestID,
	).Scan(
		&workspaceID, &row.Capability, &row.TargetType, &row.TargetID, &row.ActorType,
		&row.ActorID, &row.Outcome, &row.ErrorCode, &row.Replayed, &row.DurationMS,
	)
	if err != nil {
		t.Fatalf("load audit row for %q: %v", requestID, err)
	}
	row.WorkspaceID = workspaceID.String
	return row
}

func TestM2GatewayDiscoversCapabilitiesAndSession(t *testing.T) {
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()

	capsResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_caps", WorkspaceID: workspaceID,
		Capability: "system.capabilities", Input: json.RawMessage(`{}`),
	})
	caps := decodeSuccess[gateway.CapabilitiesData](t, capsResponse)
	if len(caps.Capabilities) != 28 {
		t.Fatalf("capability count = %d, want 28", len(caps.Capabilities))
	}
	byName := make(map[string]gateway.DescriptorData, len(caps.Capabilities))
	names := make([]string, 0, len(caps.Capabilities))
	for _, descriptor := range caps.Capabilities {
		byName[descriptor.Name] = descriptor
		names = append(names, descriptor.Name)
	}
	sort.Strings(names)
	wantNames := []string{
		"session.get", "system.capabilities", gateway.CapabilitySystemEventsSync, gateway.CapabilitySystemEventsAck,
		todo.CapabilityTodoAddActivity, todo.CapabilityTodoComplete, todo.CapabilityTodoCreate,
		todo.CapabilityTodoDelete, todo.CapabilityTodoDeleteTag, todo.CapabilityTodoGet,
		todo.CapabilityTodoLink, todo.CapabilityTodoList, todo.CapabilityTodoListActivities,
		todo.CapabilityTodoListLinks,
		todo.CapabilityTodoMergeTags, todo.CapabilityTodoReopen, todo.CapabilityTodoRenameTag,
		todo.CapabilityTodoReplaceTags, todo.CapabilityTodoReorderTags, todo.CapabilityTodoSearchTags, todo.CapabilityTodoUnlink,
		todo.CapabilityTodoUpdate, todo.CapabilityTodoCreateTag,
		todo.CapabilityTodoSetTagColor, todo.CapabilityTodoListStatusLabels,
		todo.CapabilityTodoCreateStatusLabel, todo.CapabilityTodoRenameStatusLabel,
		todo.CapabilityTodoArchiveStatusLabel,
	}
	sort.Strings(wantNames)
	if strings.Join(names, ",") != strings.Join(wantNames, ",") {
		t.Fatalf("capability names = %v, want %v", names, wantNames)
	}
	for _, name := range []string{todo.CapabilityTodoCreate, todo.CapabilityTodoLink, todo.CapabilityTodoAddActivity} {
		descriptor := byName[name]
		if !descriptor.IdempotencyRequired || descriptor.Idempotency != capability.IdempotencyRequired {
			t.Fatalf("%s idempotency = %+v", name, descriptor)
		}
	}
	if byName[todo.CapabilityTodoComplete].RequiredScope != capability.ScopeTodoComplete {
		t.Fatalf("todo.complete scope = %q", byName[todo.CapabilityTodoComplete].RequiredScope)
	}
	if byName[todo.CapabilityTodoSearchTags].RequiredScope != capability.ScopeTagRead {
		t.Fatalf("todo.search_tags scope = %q", byName[todo.CapabilityTodoSearchTags].RequiredScope)
	}
	if byName[todo.CapabilityTodoReorderTags].RequiredScope != capability.ScopeTagWrite {
		t.Fatalf("todo.reorder_tags scope = %q", byName[todo.CapabilityTodoReorderTags].RequiredScope)
	}

	sessionResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_session", Capability: "session.get", Input: json.RawMessage(`{}`),
	})
	session := decodeSuccess[gateway.SessionData](t, sessionResponse)
	if session.Workspace.ID != workspaceID || session.Role != "owner" || len(session.Scopes) != len(capability.AllScopes()) {
		t.Fatalf("session = %+v", session)
	}

	listResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_empty_list", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoList, Input: json.RawMessage(`{}`),
	})
	page := decodeSuccess[todo.TodoPageDTO](t, listResponse)
	if page.Items == nil || len(page.Items) != 0 || page.NextCursor != nil || page.HasMore {
		t.Fatalf("empty page = %+v", page)
	}
}

func TestM2GatewayAuthorizationWorkspaceActorAndAudit(t *testing.T) {
	ctx := context.Background()
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()
	other := h.newOtherPrincipal("other")

	mismatchResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_mismatch", WorkspaceID: other.WorkspaceID().String(),
		Capability: todo.CapabilityTodoList, Input: json.RawMessage(`{}`),
	})
	mustGatewayError(t, mismatchResponse, gateway.CodeWorkspaceNotFound)
	mismatchAudit := auditForRequest(t, h.testEnv, "req_mismatch")
	if mismatchAudit.Outcome != string(gateway.OutcomeDenied) || mismatchAudit.ErrorCode != gateway.CodeWorkspaceNotFound {
		t.Fatalf("mismatch audit = %+v", mismatchAudit)
	}

	readOnly := wrapM2Harness(t, h.testEnv, gateway.StaticScopeResolver{
		ScopesFor: func(identity.Principal) []capability.Scope {
			return []capability.Scope{capability.ScopeTodoRead}
		},
	})
	scopeResponse := invokeM2(t, readOnly.gateway, h.principal, gateway.Request{
		RequestID: "req_scope_denied", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, Input: inputJSON(t, map[string]any{"title": "Denied"}),
		IdempotencyKey: "scope-key",
	})
	mustGatewayError(t, scopeResponse, gateway.CodePermissionDenied)
	scopeAudit := auditForRequest(t, h.testEnv, "req_scope_denied")
	if scopeAudit.Outcome != string(gateway.OutcomeDenied) || scopeAudit.ErrorCode != gateway.CodePermissionDenied {
		t.Fatalf("scope audit = %+v", scopeAudit)
	}

	writeOnly := wrapM2Harness(t, h.testEnv, gateway.StaticScopeResolver{
		ScopesFor: func(identity.Principal) []capability.Scope {
			return []capability.Scope{capability.ScopeTodoWrite}
		},
	})
	taggedCreate := invokeM2(t, writeOnly.gateway, h.principal, gateway.Request{
		RequestID: "req_tagged_create_without_tag_scope", WorkspaceID: workspaceID,
		Capability:     todo.CapabilityTodoCreate,
		Input:          inputJSON(t, map[string]any{"title": "Tagged without tag scope", "tag_names": []string{"blocked-tag"}}),
		IdempotencyKey: "tag-scope-create-key",
	})
	mustGatewayError(t, taggedCreate, gateway.CodePermissionDenied)
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM tags WHERE workspace_id = ? AND normalized_key = 'blocked-tag'`, workspaceID); got != 0 {
		t.Fatalf("denied tagged create wrote %d tags", got)
	}
	lifecycleTodo, err := h.todoService.Create(ctx, h.principal, todo.CreateInput{Title: "Lifecycle scope"})
	if err != nil {
		t.Fatalf("create lifecycle Todo: %v", err)
	}
	bypassResponse := invokeM2(t, writeOnly.gateway, h.principal, gateway.Request{
		RequestID: "req_update_complete_bypass", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoUpdate,
		Input: inputJSON(t, map[string]any{
			"todo_id": lifecycleTodo.ID, "expected_revision": 1, "status": "done",
		}),
	})
	mustGatewayError(t, bypassResponse, gateway.CodePermissionDenied)
	afterBypass, err := h.todoService.Get(ctx, h.principal, lifecycleTodo.ID)
	if err != nil {
		t.Fatalf("reload Todo after denied update: %v", err)
	}
	if afterBypass.Status != todo.StatusOpen || afterBypass.Revision != 1 {
		t.Fatalf("denied update changed Todo: %+v", afterBypass)
	}

	otherCreatedResponse := invokeM2(t, h.gateway, other, gateway.Request{
		RequestID: "req_other_create", WorkspaceID: other.WorkspaceID().String(), Capability: todo.CapabilityTodoCreate,
		Input: inputJSON(t, map[string]any{"title": "Other workspace private Todo"}), IdempotencyKey: "other-workspace-key",
	})
	otherTodo := decodeSuccess[todo.TodoDTO](t, otherCreatedResponse)
	otherLink := decodeSuccess[todo.LinkResultDTO](t, invokeM2(t, h.gateway, other, gateway.Request{
		RequestID: "req_other_link", WorkspaceID: other.WorkspaceID().String(), Capability: todo.CapabilityTodoLink,
		Input: inputJSON(t, map[string]any{
			"todo_id": otherTodo.ID, "expected_revision": 1, "relation": "related",
			"target_type": "conversation", "target_id": "conv-other",
		}),
		IdempotencyKey: "other-link-key",
	}))
	crossWorkspaceLinks := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_cross_workspace_links", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoListLinks,
		Input: inputJSON(t, map[string]any{"todo_id": otherTodo.ID}),
	})
	mustGatewayError(t, crossWorkspaceLinks, gateway.CodeNotFound)
	crossWorkspaceUnlink := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_cross_workspace_unlink", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoUnlink,
		Input: inputJSON(t, map[string]any{
			"todo_id": otherTodo.ID, "link_id": otherLink.Link.ID, "expected_revision": 2,
		}),
	})
	mustGatewayError(t, crossWorkspaceUnlink, gateway.CodeNotFound)
	crossWorkspaceGet := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_cross_workspace_get", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": otherTodo.ID}),
	})
	mustGatewayError(t, crossWorkspaceGet, gateway.CodeNotFound)
	if strings.Contains(string(crossWorkspaceGet.Data), otherTodo.Title) {
		t.Fatalf("cross-workspace response leaked Todo data: %s", crossWorkspaceGet.Data)
	}

	agent := h.principal
	agent.Actor = identity.Actor{Type: identity.ActorAgent, ID: "agent-1"}
	actorResponse := invokeM2(t, h.gateway, agent, gateway.Request{
		RequestID: "req_actor_denied", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoComplete,
		Input: inputJSON(t, map[string]any{
			"todo_id": h.mustID().String(), "expected_revision": 1,
		}),
	})
	mustGatewayError(t, actorResponse, gateway.CodeActorNotAllowed)
	actorAudit := auditForRequest(t, h.testEnv, "req_actor_denied")
	if actorAudit.Outcome != string(gateway.OutcomeDenied) || actorAudit.ActorType != string(identity.ActorAgent) {
		t.Fatalf("actor audit = %+v", actorAudit)
	}

	suspended := h.principal
	suspended.Membership.Status = identity.MemberSuspended
	inactiveResponse := invokeM2(t, h.gateway, suspended, gateway.Request{
		RequestID: "req_inactive", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoList, Input: json.RawMessage(`{}`),
	})
	mustGatewayError(t, inactiveResponse, gateway.CodeUnauthenticated)
	inactiveAudit := auditForRequest(t, h.testEnv, "req_inactive")
	if inactiveAudit.Outcome != string(gateway.OutcomeDenied) || inactiveAudit.ErrorCode != gateway.CodeUnauthenticated {
		t.Fatalf("inactive audit = %+v", inactiveAudit)
	}

	allowedResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_allowed_read", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoList, Input: json.RawMessage(`{}`),
	})
	_ = mustSuccess(t, allowedResponse)
	allowedAudit := auditForRequest(t, h.testEnv, "req_allowed_read")
	if allowedAudit.Outcome != string(gateway.OutcomeAllowed) || allowedAudit.ErrorCode != "" ||
		allowedAudit.Capability != todo.CapabilityTodoList {
		t.Fatalf("allowed audit = %+v", allowedAudit)
	}

	// The audit table stores metadata only; raw bodies and idempotency keys have no columns.
	rows, err := h.db.Reader().QueryContext(ctx, `PRAGMA table_info(capability_audit_logs)`)
	if err != nil {
		t.Fatalf("pragma audit table: %v", err)
	}
	defer rows.Close()
	columns := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, columnType string
		var notNull, pk int
		var defaultValue sql.NullString
		if err := rows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			t.Fatalf("scan audit column: %v", err)
		}
		columns[name] = true
	}
	if columns["input"] || columns["request_body"] || columns["idempotency_key"] {
		t.Fatalf("audit table includes forbidden payload columns: %v", columns)
	}
}

func TestM2TodoAndTagCapabilitiesEndToEnd(t *testing.T) {
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()

	missingKey := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_missing_create_key", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, Input: inputJSON(t, map[string]any{"title": "No key"}),
	})
	mustGatewayError(t, missingKey, gateway.CodeIdempotencyKeyRequired)
	if count := queryInt(t, h.testEnv, `SELECT count(*) FROM todos WHERE title = ?`, "No key"); count != 0 {
		t.Fatalf("create without idempotency key wrote %d rows", count)
	}

	createdResponse := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_create", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoCreate,
		Input: inputJSON(t, map[string]any{
			"title": "Ship M2", "priority": "P1", "tag_names": []string{"alpha", "beta"},
			"due_kind": "datetime", "due_at_ms": int64(1797900000000),
		}),
		IdempotencyKey: "create-key",
	})
	created := decodeSuccess[todo.TodoDTO](t, createdResponse)
	if created.Revision != 1 || created.Status != "open" || len(created.Tags) != 2 || created.Priority == nil || *created.Priority != "P1" {
		t.Fatalf("created Todo = %+v", created)
	}

	getWithoutLinks := decodeSuccess[todo.TodoDetailDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_get_plain", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "include_links": false}),
	}))
	if getWithoutLinks.ID != created.ID || getWithoutLinks.Links != nil {
		t.Fatalf("plain get = %+v", getWithoutLinks)
	}
	getPlainRaw := mustSuccess(t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_get_plain_2", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "include_links": false}),
	}))
	if strings.Contains(string(getPlainRaw), `"links"`) {
		t.Fatalf("todo.get without include_links contained links: %s", getPlainRaw)
	}

	getWithLinks := decodeSuccess[todo.TodoDetailDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_get_links", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "include_links": true}),
	}))
	if getWithLinks.Links == nil || len(*getWithLinks.Links) != 0 {
		t.Fatalf("get with links = %+v", getWithLinks)
	}

	list := decodeSuccess[todo.TodoPageDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_list_filtered", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoList,
		Input: inputJSON(t, map[string]any{
			"q": "Ship", "tags_all": []string{"alpha"}, "statuses": []string{"open"}, "limit": 10,
		}),
	}))
	if len(list.Items) != 1 || list.Items[0].ID != created.ID || list.HasMore || list.NextCursor != nil {
		t.Fatalf("filtered list = %+v", list)
	}

	updated := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_update", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoUpdate,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 1, "title": "Ship M2 faster", "note": "updated",
		}),
	}))
	if updated.Revision != 2 || updated.Title != "Ship M2 faster" || updated.Note == nil || *updated.Note != "updated" {
		t.Fatalf("updated Todo = %+v", updated)
	}

	completed := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_complete", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoComplete,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "expected_revision": 2}),
	}))
	if completed.Revision != 3 || completed.Status != "done" || completed.ClosedAtMs == nil {
		t.Fatalf("completed Todo = %+v", completed)
	}

	reopened := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_reopen", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoReopen,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "expected_revision": 3}),
	}))
	if reopened.Revision != 4 || reopened.Status != "open" || reopened.ClosedAtMs != nil {
		t.Fatalf("reopened Todo = %+v", reopened)
	}

	outboxBeforeLink := queryInt(t, h.testEnv, `SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND aggregate_type = 'todo' AND aggregate_id = ?`, workspaceID, created.ID)
	activityBeforeLink := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_activities WHERE workspace_id = ? AND todo_id = ?`, workspaceID, created.ID)

	missingLinkKey := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_link_no_key", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoLink,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 4, "relation": "related",
			"target_type": "conversation", "target_id": "conv-1",
		}),
	})
	mustGatewayError(t, missingLinkKey, gateway.CodeIdempotencyKeyRequired)

	linkResult := decodeSuccess[todo.LinkResultDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_link", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoLink,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 4, "relation": "related",
			"target_type": "conversation", "target_id": "conv-1", "target_revision": 7,
			"label_snapshot": "Design thread",
		}),
		IdempotencyKey: "link-key",
	}))
	if linkResult.Todo.Revision != 5 || linkResult.Link.Relation != "related" ||
		linkResult.Link.TargetRevision == nil || *linkResult.Link.TargetRevision != 7 ||
		linkResult.Link.LabelSnapshot == nil || *linkResult.Link.LabelSnapshot != "Design thread" {
		t.Fatalf("link result = %+v", linkResult)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_links WHERE todo_id = ?`, created.ID); got != 1 {
		t.Fatalf("link row count = %d, want 1", got)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_activities WHERE todo_id = ? AND kind = ?`, created.ID, string(todo.ActivityLinkAdded)); got != 1 {
		t.Fatalf("link_added activity count = %d, want 1", got)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND aggregate_type = 'todo' AND aggregate_id = ?`, workspaceID, created.ID); got != outboxBeforeLink+1 {
		t.Fatalf("outbox count after link = %d, want %d", got, outboxBeforeLink+1)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_activities WHERE todo_id = ?`, created.ID); got != activityBeforeLink+1 {
		t.Fatalf("activity count after link = %d, want %d", got, activityBeforeLink+1)
	}
	replayedLink := decodeSuccess[todo.LinkResultDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_link_replay", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoLink,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 4, "relation": "related",
			"target_type": "conversation", "target_id": "conv-1", "target_revision": 7,
			"label_snapshot": "Design thread",
		}),
		IdempotencyKey: "link-key",
	}))
	if replayedLink.Link.ID != linkResult.Link.ID || replayedLink.Todo.Revision != 5 {
		t.Fatalf("replayed link result = %+v", replayedLink)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_links WHERE todo_id = ?`, created.ID); got != 1 {
		t.Fatalf("link replay created extra rows: %d", got)
	}

	detail := decodeSuccess[todo.TodoDetailDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_get_linked", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "include_links": true}),
	}))
	if detail.Links == nil || len(*detail.Links) != 1 || (*detail.Links)[0].ID != linkResult.Link.ID {
		t.Fatalf("linked detail = %+v", detail)
	}
	links := decodeSuccess[todo.LinkListDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_list_links", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoListLinks,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID}),
	}))
	if len(links.Items) != 1 || links.Items[0].ID != linkResult.Link.ID {
		t.Fatalf("list links = %+v", links)
	}

	duplicateLink := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_duplicate_link", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoLink,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 5, "relation": "related",
			"target_type": "conversation", "target_id": "conv-1",
		}),
		IdempotencyKey: "link-duplicate-key",
	})
	conflict := mustGatewayError(t, duplicateLink, gateway.CodeConflict)
	if len(conflict.Errors) == 0 || conflict.Errors[0].Code != "link_exists" {
		t.Fatalf("duplicate link error = %+v", conflict)
	}
	if got := queryInt(t, h.testEnv, `SELECT revision FROM todos WHERE id = ?`, created.ID); got != 5 {
		t.Fatalf("revision after rejected duplicate link = %d, want 5", got)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM outbox_events WHERE workspace_id = ? AND aggregate_type = 'todo' AND aggregate_id = ?`, workspaceID, created.ID); got != outboxBeforeLink+1 {
		t.Fatalf("outbox changed after rejected duplicate link: %d", got)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_activities WHERE todo_id = ?`, created.ID); got != activityBeforeLink+1 {
		t.Fatalf("activity changed after rejected duplicate link: %d", got)
	}

	staleLink := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_stale_link", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoLink,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 4, "relation": "blocked_by",
			"target_type": "todo", "target_id": "other",
		}),
		IdempotencyKey: "link-stale-key",
	})
	staleErr := mustGatewayError(t, staleLink, gateway.CodeRevisionConflict)
	if staleErr.CurrentRevision == nil || *staleErr.CurrentRevision != 5 {
		t.Fatalf("stale link current revision = %v, want 5", staleErr.CurrentRevision)
	}

	unlinked := decodeSuccess[todo.UnlinkResultDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_unlink", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoUnlink,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "link_id": linkResult.Link.ID, "expected_revision": 5,
		}),
		IdempotencyKey: "unlink-key",
	}))
	if unlinked.Todo.Revision != 6 || unlinked.RemovedLinkID != linkResult.Link.ID {
		t.Fatalf("unlink result = %+v", unlinked)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_links WHERE todo_id = ?`, created.ID); got != 0 {
		t.Fatalf("link rows after unlink = %d", got)
	}

	missingActivityKey := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_activity_no_key", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoAddActivity,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "expected_revision": 6, "body": "No key"}),
	})
	mustGatewayError(t, missingActivityKey, gateway.CodeIdempotencyKeyRequired)
	activityResult := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_activity", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoAddActivity,
		Input:          inputJSON(t, map[string]any{"todo_id": created.ID, "expected_revision": 6, "body": "Looks good"}),
		IdempotencyKey: "activity-key",
	}))
	if activityResult.Revision != 7 {
		t.Fatalf("activity revision = %d, want 7", activityResult.Revision)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_activities WHERE todo_id = ? AND kind = 'comment'`, created.ID); got != 1 {
		t.Fatalf("comment activity count = %d", got)
	}
	replayedActivity := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_activity_replay", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoAddActivity,
		Input:          inputJSON(t, map[string]any{"todo_id": created.ID, "expected_revision": 6, "body": "Looks good"}),
		IdempotencyKey: "activity-key",
	}))
	if replayedActivity.Revision != 7 {
		t.Fatalf("activity replay revision = %d, want 7", replayedActivity.Revision)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todo_activities WHERE todo_id = ? AND kind = 'comment'`, created.ID); got != 1 {
		t.Fatalf("activity replay duplicated comments: %d", got)
	}

	gamma := decodeSuccess[todo.TagDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_create_tag", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoCreateTag,
		Input: inputJSON(t, map[string]any{"name": "gamma"}),
	}))
	if gamma.NormalizedKey != "gamma" {
		t.Fatalf("created tag = %+v", gamma)
	}
	replaced := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_replace_tags", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoReplaceTags,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 7, "tag_ids": []string{gamma.ID},
		}),
	}))
	if replaced.Revision != 8 || len(replaced.Tags) != 1 || replaced.Tags[0].ID != gamma.ID {
		t.Fatalf("replace tags = %+v", replaced)
	}
	searched := decodeSuccess[todo.TagListDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_search_tags", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoSearchTags,
		Input: inputJSON(t, map[string]any{"q": "gam", "limit": 10}),
	}))
	if len(searched.Items) != 1 || searched.Items[0].ID != gamma.ID {
		t.Fatalf("tag search = %+v", searched)
	}
	renamed := decodeSuccess[todo.TagDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_rename_tag", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoRenameTag,
		Input: inputJSON(t, map[string]any{"tag_id": gamma.ID, "expected_revision": 1, "name": "Gamma Renamed"}),
	}))
	if renamed.Name != "Gamma Renamed" || renamed.NormalizedKey != "gamma renamed" || renamed.Revision != 2 {
		t.Fatalf("renamed tag = %+v", renamed)
	}

	delta := decodeSuccess[todo.TagDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_create_delta", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoCreateTag,
		Input: inputJSON(t, map[string]any{"name": "delta"}),
	}))
	replacedAgain := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_replace_tags_delta", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoReplaceTags,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 8, "tag_ids": []string{delta.ID},
		}),
	}))
	if replacedAgain.Revision != 9 {
		t.Fatalf("second replace tags revision = %d, want 9", replacedAgain.Revision)
	}
	mergeResult := decodeSuccess[todo.MergeTagsDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_merge_tags", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoMergeTags,
		Input: inputJSON(t, map[string]any{
			"source_ids":       []string{delta.ID},
			"source_revisions": map[string]int{delta.ID: 1},
			"target_id":        gamma.ID,
			"target_revision":  2,
		}),
	}))
	if mergeResult.Target.ID != gamma.ID || mergeResult.Target.Revision != 3 || len(mergeResult.MergedSourceIDs) != 1 ||
		len(mergeResult.AffectedTodoIDs) != 1 || mergeResult.AffectedTodoIDs[0] != created.ID {
		t.Fatalf("merge result = %+v", mergeResult)
	}
	afterMerge := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_get_after_merge", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID}),
	}))
	if len(afterMerge.Tags) != 1 || afterMerge.Tags[0].ID != gamma.ID || afterMerge.Revision != 9 {
		t.Fatalf("Todo after tag merge = %+v", afterMerge)
	}
	deletedTag := decodeSuccess[todo.DeleteTagDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_delete_tag", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoDeleteTag,
		Input: inputJSON(t, map[string]any{"tag_id": gamma.ID, "expected_revision": 3}),
	}))
	if !deletedTag.Deleted || deletedTag.TagID != gamma.ID {
		t.Fatalf("delete tag = %+v", deletedTag)
	}
	afterDeleteTag := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_get_after_delete_tag", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID}),
	}))
	if len(afterDeleteTag.Tags) != 0 || afterDeleteTag.Revision != 9 {
		t.Fatalf("Todo after delete tag = %+v", afterDeleteTag)
	}

	deletedTodo := decodeSuccess[todo.DeleteTodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_delete_todo", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoDelete,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID, "expected_revision": 9}),
	}))
	if !deletedTodo.Deleted || deletedTodo.Revision != 10 {
		t.Fatalf("delete Todo = %+v", deletedTodo)
	}
	missingTodo := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_get_deleted", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoGet,
		Input: inputJSON(t, map[string]any{"todo_id": created.ID}),
	})
	mustGatewayError(t, missingTodo, gateway.CodeNotFound)
}

func TestM2GatewayIdempotencyReplayConflictConcurrencyRetentionAndHashes(t *testing.T) {
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()
	rawKey := "super-secret-idempotency-key"

	firstRaw := fmt.Sprintf(`{"request_id":"req_idem_1","workspace_id":%q,"capability":"todo.create","idempotency_key":%q,"input":{"title":"Replay","priority":"P2"}}`, workspaceID, rawKey)
	first := h.gateway.InvokeJSON(context.Background(), h.principal, []byte(firstRaw), "req_idem_1")
	firstTodo := decodeSuccess[todo.TodoDTO](t, first)

	secondRaw := fmt.Sprintf(`{"request_id":"req_idem_2","workspace_id":%q,"capability":"todo.create","idempotency_key":%q,"input":{"priority":"P2","title":"Replay"}}`, workspaceID, rawKey)
	second := h.gateway.InvokeJSON(context.Background(), h.principal, []byte(secondRaw), "req_idem_2")
	secondTodo := decodeSuccess[todo.TodoDTO](t, second)
	if secondTodo.ID != firstTodo.ID {
		t.Fatalf("replayed Todo ID = %q, want %q", secondTodo.ID, firstTodo.ID)
	}
	replayAudit := auditForRequest(t, h.testEnv, "req_idem_2")
	if replayAudit.Replayed != 1 || replayAudit.Outcome != string(gateway.OutcomeAllowed) || replayAudit.TargetID != firstTodo.ID {
		t.Fatalf("replay audit = %+v", replayAudit)
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todos WHERE title = 'Replay'`); got != 1 {
		t.Fatalf("replay created %d Todos, want 1", got)
	}

	conflictRaw := fmt.Sprintf(`{"request_id":"req_idem_conflict","workspace_id":%q,"capability":"todo.create","idempotency_key":%q,"input":{"title":"Different"}}`, workspaceID, rawKey)
	conflict := h.gateway.InvokeJSON(context.Background(), h.principal, []byte(conflictRaw), "req_idem_conflict")
	mustGatewayError(t, conflict, gateway.CodeIdempotencyConflict)

	var keyHash, principalHash string
	if err := h.db.Reader().QueryRowContext(
		context.Background(),
		`SELECT key_hash, principal_hash FROM capability_idempotency LIMIT 1`,
	).Scan(&keyHash, &principalHash); err != nil {
		t.Fatalf("query idempotency hashes: %v", err)
	}
	if keyHash == rawKey || len(keyHash) != 64 || len(principalHash) != 64 {
		t.Fatalf("stored hashes = key:%q principal:%q", keyHash, principalHash)
	}

	const concurrentRequests = 8
	results := make(chan gateway.Envelope, concurrentRequests)
	var wg sync.WaitGroup
	for i := 0; i < concurrentRequests; i++ {
		wg.Add(1)
		go func(index int) {
			defer wg.Done()
			request := gateway.Request{
				RequestID:      fmt.Sprintf("req_concurrent_%d", index),
				WorkspaceID:    workspaceID,
				Capability:     todo.CapabilityTodoCreate,
				Input:          inputJSON(t, map[string]any{"title": "Concurrent"}),
				IdempotencyKey: "concurrent-key",
			}
			encoded, _ := json.Marshal(request)
			results <- h.gateway.InvokeJSON(context.Background(), h.principal, encoded, request.RequestID)
		}(i)
	}
	wg.Wait()
	close(results)
	ids := map[string]bool{}
	for response := range results {
		if response.Error != nil {
			t.Fatalf("concurrent request error = %+v", response.Error)
		}
		var item todo.TodoDTO
		if err := json.Unmarshal(response.Data, &item); err != nil {
			t.Fatalf("decode concurrent response: %v", err)
		}
		ids[item.ID] = true
	}
	if len(ids) != 1 {
		t.Fatalf("concurrent idempotent requests returned %d IDs, want 1", len(ids))
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todos WHERE title = 'Concurrent'`); got != 1 {
		t.Fatalf("concurrent requests created %d Todos, want 1", got)
	}

	expireRequest := gateway.Request{
		RequestID:      "req_expire_1",
		WorkspaceID:    workspaceID,
		Capability:     todo.CapabilityTodoCreate,
		Input:          inputJSON(t, map[string]any{"title": "Expiring"}),
		IdempotencyKey: "expiring-key",
	}
	firstExpire := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, expireRequest))
	h.clock.Advance(gateway.DefaultIdempotencyRetention + time.Millisecond)
	expireRequest.RequestID = "req_expire_2"
	secondExpire := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, expireRequest))
	if secondExpire.ID == firstExpire.ID {
		t.Fatal("expired idempotency key replayed the old result")
	}
	if got := queryInt(t, h.testEnv, `SELECT count(*) FROM todos WHERE title = 'Expiring'`); got != 2 {
		t.Fatalf("expired key created %d Todos, want 2", got)
	}
}

func TestM2GatewayIdempotencyPersistsAcrossRestart(t *testing.T) {
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()
	request := gateway.Request{
		RequestID:      "req_restart_1",
		WorkspaceID:    workspaceID,
		Capability:     todo.CapabilityTodoCreate,
		Input:          inputJSON(t, map[string]any{"title": "Persisted idempotency"}),
		IdempotencyKey: "restart-key",
	}
	created := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, request))

	reopened := h.reopen()
	restarted := wrapM2Harness(t, reopened, gateway.OwnerScopeResolver{})
	request.RequestID = "req_restart_2"
	replayed := decodeSuccess[todo.TodoDTO](t, invokeM2(t, restarted.gateway, restarted.principal, request))
	if replayed.ID != created.ID {
		t.Fatalf("replay after restart returned %q, want %q", replayed.ID, created.ID)
	}
	if got := queryInt(t, reopened, `SELECT count(*) FROM todos WHERE title = 'Persisted idempotency'`); got != 1 {
		t.Fatalf("restart replay created %d Todos, want 1", got)
	}
}

func TestM2GatewayUnknownFieldsAndStableErrorCodes(t *testing.T) {
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()

	unknownInput := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_unknown_input", WorkspaceID: workspaceID,
		Capability:     todo.CapabilityTodoCreate,
		Input:          inputJSON(t, map[string]any{"title": "Unknown field", "mystery": true}),
		IdempotencyKey: "unknown-input-key",
	})
	validation := mustGatewayError(t, unknownInput, gateway.CodeValidationFailed)
	if validation.Field != "mystery" || len(validation.Errors) == 0 || validation.Errors[0].Code != "unknown_field" {
		t.Fatalf("unknown input error = %+v", validation)
	}

	raw := []byte(`{"request_id":"req_unknown_top","workspace_id":"` + workspaceID + `","capability":"todo.list","input":{},"scopes":["workspace.todo.complete"]}`)
	topLevel := h.gateway.InvokeJSON(context.Background(), h.principal, raw, "req_unknown_top")
	if topLevel.Error == nil || topLevel.Error.Code != gateway.CodeInvalidRequest {
		t.Fatalf("top-level unknown field error = %+v", topLevel.Error)
	}
	if audit := auditForRequest(t, h.testEnv, "req_unknown_top"); audit.Outcome != string(gateway.OutcomeFailed) || audit.ErrorCode != gateway.CodeInvalidRequest {
		t.Fatalf("invalid request audit = %+v", audit)
	}

	createTodoViaGateway(t, h, "Tag conflict base", "tag-conflict-base")
	firstTag := decodeSuccess[todo.TagDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_tag_one", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoCreateTag,
		Input: inputJSON(t, map[string]any{"name": "First"}),
	}))
	_ = decodeSuccess[todo.TagDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_tag_two", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoCreateTag,
		Input: inputJSON(t, map[string]any{"name": "Second"}),
	}))
	tagConflict := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_tag_rename_conflict", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoRenameTag,
		Input: inputJSON(t, map[string]any{"tag_id": firstTag.ID, "expected_revision": firstTag.Revision, "name": "Second"}),
	})
	conflictErr := mustGatewayError(t, tagConflict, gateway.CodeConflict)
	if len(conflictErr.Errors) == 0 || conflictErr.Errors[0].Code != "tag_name_conflict" {
		t.Fatalf("tag conflict error = %+v", conflictErr)
	}

	staleRename := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_stale_tag_rename", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoRenameTag,
		Input: inputJSON(t, map[string]any{"tag_id": firstTag.ID, "expected_revision": 99, "name": "Stale"}),
	})
	if err := mustGatewayError(t, staleRename, gateway.CodeRevisionConflict); err.CurrentRevision == nil || *err.CurrentRevision != 1 {
		t.Fatalf("stale tag rename error = %+v", err)
	}
	staleDelete := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_stale_tag_delete", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoDeleteTag,
		Input: inputJSON(t, map[string]any{"tag_id": firstTag.ID, "expected_revision": 99}),
	})
	if err := mustGatewayError(t, staleDelete, gateway.CodeRevisionConflict); err.CurrentRevision == nil || *err.CurrentRevision != 1 {
		t.Fatalf("stale tag delete error = %+v", err)
	}

	invalidSort := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_bad_sort", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoList,
		Input: inputJSON(t, map[string]any{"sort": "title:asc"}),
	})
	mustGatewayError(t, invalidSort, gateway.CodeInvalidSort)

	badCursor := invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_bad_cursor", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoList,
		Input: inputJSON(t, map[string]any{"cursor": "not-a-cursor"}),
	})
	mustGatewayError(t, badCursor, gateway.CodeInvalidCursor)

}

func TestM2MigrationCreatesGatewayTablesAndIndexes(t *testing.T) {
	env := newTestEnv(t)
	for _, name := range []string{
		"capability_idempotency", "capability_audit_logs", "ui_event_consumers",
	} {
		if got := queryInt(t, env, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, name); got != 1 {
			t.Fatalf("gateway table %s count = %d, want 1", name, got)
		}
	}
	for _, name := range []string{
		"ix_capability_idempotency_expires",
		"ix_capability_audit_workspace_created",
		"ix_capability_audit_request",
		"ix_capability_audit_outcome",
		"ix_ui_event_consumers_updated",
		"ux_outbox_workspace_sequence",
		"ux_outbox_global_sequence",
		"ix_outbox_pending_workspace_sequence",
	} {
		if got := queryInt(t, env, `SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, name); got != 1 {
			t.Fatalf("gateway index %s count = %d, want 1", name, got)
		}
	}
	var latest int
	if err := env.db.Reader().QueryRowContext(context.Background(), `SELECT max(version) FROM schema_migrations`).Scan(&latest); err != nil {
		t.Fatalf("read latest migration version: %v", err)
	}
	if latest != 10 {
		t.Fatalf("latest migration version = %d, want 10", latest)
	}
}

func TestM2GatewayWorksOnSingleConnectionMemorySQLite(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	db, err := Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open(:memory:) error = %v", err)
	}
	defer db.Close()
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate(:memory:) error = %v", err)
	}
	clock := newTestClock()
	ids := platform.NewULIDGeneratorWith(clock.Now, rand.Reader)
	principal, err := identity.NewBootstrapper(NewIdentityStore(db), ids, clock).Run(ctx)
	if err != nil {
		t.Fatalf("bootstrap memory principal: %v", err)
	}
	todos := NewTodoStore(db, ids)
	tags := NewTagStore(db)
	todoService := todo.NewService(todos, ids, clock)
	tagService := todo.NewTagService(tags, ids, clock)
	links := todo.NewLinkService(todos, todos, ids, clock)
	statusLabelService := todo.NewStatusLabelService(todos, ids, clock)
	defs := todo.CapabilityDefinitions(todoService, tagService, links, statusLabelService)
	gw, err := gateway.New(defs, NewGatewayStore(db), gateway.Options{
		Clock: clock, IDs: ids, Scopes: gateway.OwnerScopeResolver{}, Events: NewOutboxStore(db),
	})
	if err != nil {
		t.Fatalf("gateway.New() error = %v", err)
	}

	createRequest := gateway.Request{
		RequestID: "req_memory_create", WorkspaceID: principal.WorkspaceID().String(),
		Capability: todo.CapabilityTodoCreate, Input: json.RawMessage(`{"title":"Memory gateway"}`),
		IdempotencyKey: "memory-key",
	}
	encoded, _ := json.Marshal(createRequest)
	created := decodeSuccess[todo.TodoDTO](t, gw.InvokeJSON(ctx, principal, encoded, createRequest.RequestID))

	getRequest := gateway.Request{
		RequestID: "req_memory_get", WorkspaceID: principal.WorkspaceID().String(),
		Capability: todo.CapabilityTodoGet, Input: inputJSON(t, map[string]any{"todo_id": created.ID}),
	}
	encoded, _ = json.Marshal(getRequest)
	got := decodeSuccess[todo.TodoDetailDTO](t, gw.InvokeJSON(ctx, principal, encoded, getRequest.RequestID))
	if got.ID != created.ID || got.Title != "Memory gateway" {
		t.Fatalf("memory gateway Todo = %+v", got)
	}
}

func TestM2MigrationUpgradesExistingM1Database(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "upgrade.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if len(migrations) < 5 {
		t.Fatalf("embedded migrations = %d, want at least 5", len(migrations))
	}
	if err := migrateSet(ctx, db, migrations[:1], time.Now); err != nil {
		t.Fatalf("migrateSet(M1) error = %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate(upgrade) error = %v", err)
	}
	rows, err := db.Reader().QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query migration versions: %v", err)
	}
	defer rows.Close()
	versions := []int{}
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan migration version: %v", err)
		}
		versions = append(versions, version)
	}
	if len(versions) != 10 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 || versions[5] != 6 || versions[6] != 7 || versions[7] != 8 || versions[8] != 9 || versions[9] != 10 {
		t.Fatalf("migration versions after upgrade = %v, want [1 2 3 4 5 6 7 8 9 10]", versions)
	}
	for _, table := range []string{"capability_idempotency", "capability_audit_logs", "ui_event_consumers"} {
		if got := queryInt(t, &testEnv{db: db}, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table); got != 1 {
			t.Fatalf("table %s count after upgrade = %d, want 1", table, got)
		}
	}
}

func TestM3MigrationUpgradesEarlyM2Database(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "early-m2-upgrade.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if len(migrations) < 3 {
		t.Fatalf("embedded migrations = %d, want at least 3", len(migrations))
	}
	if err := migrateSet(ctx, db, migrations[:2], time.Now); err != nil {
		t.Fatalf("migrateSet(early M2) error = %v", err)
	}
	if got := queryInt(t, &testEnv{db: db}, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'ui_event_consumers'`); got != 0 {
		t.Fatalf("early M2 migration unexpectedly created ui_event_consumers: %d", got)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate(early M2 -> latest) error = %v", err)
	}
	if got := queryInt(t, &testEnv{db: db}, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'ui_event_consumers'`); got != 1 {
		t.Fatalf("ui_event_consumers count after M3 = %d, want 1", got)
	}
	rows, err := db.Reader().QueryContext(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("query upgrade versions: %v", err)
	}
	defer rows.Close()
	versions := []int{}
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			t.Fatalf("scan upgrade version: %v", err)
		}
		versions = append(versions, version)
	}
	if len(versions) != 10 || versions[0] != 1 || versions[1] != 2 || versions[2] != 3 || versions[3] != 4 || versions[4] != 5 || versions[5] != 6 || versions[6] != 7 || versions[7] != 8 || versions[8] != 9 || versions[9] != 10 {
		t.Fatalf("upgrade versions = %v, want [1 2 3 4 5 6 7 8 9 10]", versions)
	}
	columns := map[string]bool{}
	columnRows, err := db.Reader().QueryContext(ctx, `PRAGMA table_info(ui_event_consumers)`)
	if err != nil {
		t.Fatalf("pragma ui_event_consumers: %v", err)
	}
	defer columnRows.Close()
	for columnRows.Next() {
		var cid, notNull, pk int
		var name, columnType string
		var defaultValue sql.NullString
		if err := columnRows.Scan(&cid, &name, &columnType, &notNull, &defaultValue, &pk); err != nil {
			t.Fatalf("scan ui_event_consumers column: %v", err)
		}
		columns[name] = true
	}
	if !columns["last_sequence"] || columns["last_occurred_at_ms"] || columns["last_event_id"] {
		t.Fatalf("ui_event_consumers columns = %v, want last_sequence-only cursor state", columns)
	}
}

func TestTagRevisionMigrationBackfillsExistingTags(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "tag-revision-upgrade.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if len(migrations) < 5 {
		t.Fatalf("embedded migrations = %d, want at least 5", len(migrations))
	}
	if err := migrateSet(ctx, db, migrations[:3], time.Now); err != nil {
		t.Fatalf("migrateSet(pre-revision) error = %v", err)
	}

	clock := newTestClock()
	ids := platform.NewULIDGeneratorWith(clock.Now, rand.Reader)
	principal, err := identity.NewBootstrapper(NewIdentityStore(db), ids, clock).Run(ctx)
	if err != nil {
		t.Fatalf("bootstrap pre-revision database: %v", err)
	}
	tagID, err := ids.NewID()
	if err != nil {
		t.Fatalf("generate tag ID: %v", err)
	}
	nowMs := platform.UnixMillis(clock.Now())
	if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO tags (id, workspace_id, name, normalized_key, created_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			tagID.String(), principal.WorkspaceID().String(), "Legacy", "legacy", nowMs, nowMs,
		)
		return err
	}); err != nil {
		t.Fatalf("insert pre-revision tag: %v", err)
	}

	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate() upgrade error = %v", err)
	}
	var revision platform.Revision
	if err := db.Reader().QueryRowContext(ctx, `SELECT revision FROM tags WHERE id = ?`, tagID.String()).Scan(&revision); err != nil {
		t.Fatalf("read backfilled tag revision: %v", err)
	}
	if revision != platform.InitialRevision {
		t.Fatalf("backfilled tag revision = %d, want %d", revision, platform.InitialRevision)
	}
}

func TestM2GatewayTodoUpdateClearsNullableFields(t *testing.T) {
	h := newM2Harness(t)
	workspaceID := h.principal.WorkspaceID().String()
	remindAt := platform.UnixMillis(h.clock.Now().Add(time.Hour))
	created := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_nullable_create", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoCreate,
		Input: inputJSON(t, map[string]any{
			"title": "Clearable fields", "note": "note", "priority": "P2", "remind_at_ms": remindAt,
		}),
		IdempotencyKey: "nullable-create-key",
	}))
	if created.Note == nil || created.Priority == nil || created.RemindAtMs == nil {
		t.Fatalf("created nullable fields = %+v", created)
	}

	updated := decodeSuccess[todo.TodoDTO](t, invokeM2(t, h.gateway, h.principal, gateway.Request{
		RequestID: "req_nullable_update", WorkspaceID: workspaceID, Capability: todo.CapabilityTodoUpdate,
		Input: inputJSON(t, map[string]any{
			"todo_id": created.ID, "expected_revision": 1,
			"note": nil, "priority": nil, "remind_at_ms": nil,
		}),
	}))
	if updated.Revision != 2 || updated.Note != nil || updated.Priority != nil || updated.RemindAtMs != nil {
		t.Fatalf("cleared nullable fields = %+v", updated)
	}
}
