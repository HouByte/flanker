package httpapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/storage/sqlite"
	"github.com/HouByte/flanker/internal/todo"
)

func TestWailsRESTAndMCPShareValidationRevisionActivitiesAndPermissions(t *testing.T) {
	h := newTestHarness(t)
	workspaceID := h.workspaceID.String()
	workspaceBase := "/flanker/api/v1/workspaces/" + workspaceID
	session, _ := h.connectMCP(fullToken, "", nil)
	limited, _ := h.connectMCP(limitedToken, "", nil)

	created := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req_shared_wails_create", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, IdempotencyKey: "shared-wails-create",
		Input: json.RawMessage(`{"title":"Shared Todo"}`),
	})
	if created.Revision != 1 || created.Title != "Shared Todo" {
		t.Fatalf("Wails created Todo = %+v", created)
	}

	status, headers, body := h.request(http.MethodGet, workspaceBase+"/todos/"+created.ID, fullToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-1"` {
		t.Fatalf("REST read status = %d, headers = %v, body = %s", status, headers, body)
	}
	var restRead todo.TodoDTO
	decodeDataEnvelope(t, body, &restRead)
	if restRead.ID != created.ID || restRead.Revision != created.Revision {
		t.Fatalf("REST read = %+v", restRead)
	}

	result, body := callTool(t, session, "todo_update", map[string]any{
		"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 1,
		"title": "MCP Updated", "idempotency_key": "shared-mcp-update",
	})
	if result.IsError {
		t.Fatalf("MCP update = %s", body)
	}
	var mcpUpdated todo.TodoDTO
	if err := json.Unmarshal(body, &mcpUpdated); err != nil || mcpUpdated.Revision != 2 {
		t.Fatalf("MCP updated Todo = %+v, err = %v", mcpUpdated, err)
	}

	wailsStale := invokeCoreEnvelope(t, h, gateway.Request{
		RequestID: "req_shared_wails_stale", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoUpdate, Input: json.RawMessage(`{"todo_id":"` + created.ID + `","expected_revision":1,"title":"Wails stale"}`),
	})
	assertRevisionConflict(t, "Wails", wailsStale.Error, 2)

	status, _, body = h.request(http.MethodPatch, workspaceBase+"/todos/"+created.ID, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`,
	}, map[string]any{"title": "REST stale"})
	assertRESTSRevisionConflict(t, status, body, 2)

	result, body = callTool(t, session, "todo_update", map[string]any{
		"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 1, "title": "MCP stale",
	})
	if !result.IsError || !containsJSONCodeAndRevision(t, body, "revision_conflict", 2) {
		t.Fatalf("MCP stale update = %+v, body = %s", result, body)
	}

	wailsEmpty := invokeCoreEnvelope(t, h, gateway.Request{
		RequestID: "req_shared_wails_empty", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoUpdate, Input: json.RawMessage(`{"todo_id":"` + created.ID + `","expected_revision":2}`),
	})
	if wailsEmpty.Error == nil || wailsEmpty.Error.Code != gateway.CodeValidationFailed {
		t.Fatalf("Wails empty update error = %+v", wailsEmpty.Error)
	}
	status, _, body = h.request(http.MethodPatch, workspaceBase+"/todos/"+created.ID, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-2"`,
	}, map[string]any{})
	if status != http.StatusUnprocessableEntity || decodeProblem(t, body)["code"] != gateway.CodeValidationFailed {
		t.Fatalf("REST empty update status = %d, body = %s", status, body)
	}
	result, body = callTool(t, session, "todo_update", map[string]any{
		"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 2,
	})
	if !result.IsError || toolErrorCode(t, result) != gateway.CodeValidationFailed {
		t.Fatalf("MCP empty update = %+v, body = %s", result, body)
	}

	status, headers, body = h.request(http.MethodPost, workspaceBase+"/todos/"+created.ID+"/activities", fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-2"`, "Idempotency-Key": "shared-rest-comment",
	}, map[string]any{"body": "shared comment"})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-3"` {
		t.Fatalf("REST activity status = %d, headers = %v, body = %s", status, headers, body)
	}

	activities := invokeCore[todo.TodoActivityListDTO](t, h, gateway.Request{
		RequestID: "req_shared_wails_activities", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoListActivities, Input: json.RawMessage(`{"todo_id":"` + created.ID + `","limit":20}`),
	})
	foundComment := false
	foundUpdated := false
	for _, activity := range activities.Items {
		if activity.Body != nil && *activity.Body == "shared comment" {
			foundComment = true
		}
		if activity.Kind == string(todo.ActivityUpdated) {
			foundUpdated = true
		}
	}
	if !foundComment || !foundUpdated {
		t.Fatalf("shared activities = %+v", activities)
	}

	completed := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req_shared_wails_complete", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoComplete, Input: json.RawMessage(`{"todo_id":"` + created.ID + `","expected_revision":3}`),
	})
	if completed.Revision != 4 || completed.Status != string(todo.StatusDone) {
		t.Fatalf("Wails completed Todo = %+v", completed)
	}
	result, body = callTool(t, session, "todo_reopen", map[string]any{
		"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 4,
	})
	if result.IsError {
		t.Fatalf("MCP reopen = %s", body)
	}
	var reopened todo.TodoDTO
	if err := json.Unmarshal(body, &reopened); err != nil || reopened.Revision != 5 || reopened.Status != string(todo.StatusOpen) {
		t.Fatalf("reopened Todo = %+v, err = %v", reopened, err)
	}
	status, headers, body = h.request(http.MethodGet, workspaceBase+"/todos/"+created.ID, fullToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-5"` {
		t.Fatalf("REST final read status = %d, headers = %v, body = %s", status, headers, body)
	}

	status, _, body = h.request(http.MethodPost, "/flanker/api/v1/workspaces/"+workspaceID+"/todos", limitedToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "limited-rest-create",
	}, map[string]any{"title": "Denied REST"})
	if status != http.StatusForbidden || decodeProblem(t, body)["code"] != gateway.CodePermissionDenied {
		t.Fatalf("REST limited create status = %d, body = %s", status, body)
	}
	result, body = callTool(t, limited, "todo_create", map[string]any{
		"workspace_id": workspaceID, "title": "Denied MCP", "idempotency_key": "limited-mcp-create",
	})
	if !result.IsError || toolErrorCode(t, result) != gateway.CodePermissionDenied {
		t.Fatalf("MCP limited create = %+v, body = %s", result, body)
	}
	allowed := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req_shared_wails_allowed", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoCreate, IdempotencyKey: "shared-wails-allowed",
		Input: json.RawMessage(`{"title":"Allowed Wails"}`),
	})
	if allowed.ID == "" || allowed.Revision != 1 {
		t.Fatalf("Wails owner create = %+v", allowed)
	}
	assertFullLifecycleConsistency(t, h, session, limitedToken, workspaceID, workspaceBase)
}

func invokeCore[T any](t *testing.T, h *testHarness, req gateway.Request) T {
	t.Helper()
	envelope := invokeCoreEnvelope(t, h, req)
	if envelope.Error != nil {
		t.Fatalf("core invoke %s error = %+v", req.Capability, envelope.Error)
	}
	var dst T
	if err := json.Unmarshal(envelope.Data, &dst); err != nil {
		t.Fatalf("decode core response: %v, data = %s", err, envelope.Data)
	}
	return dst
}

func invokeCoreEnvelope(t *testing.T, h *testHarness, req gateway.Request) gateway.Envelope {
	t.Helper()
	encoded, err := json.Marshal(req)
	if err != nil {
		t.Fatalf("marshal core request: %v", err)
	}
	return h.core.InvokeJSON(context.Background(), encoded, req.RequestID)
}

func assertRevisionConflict(t *testing.T, surface string, apiErr *gateway.Error, current int64) {
	t.Helper()
	if apiErr == nil || apiErr.Code != gateway.CodeRevisionConflict || apiErr.CurrentRevision == nil || int64(*apiErr.CurrentRevision) != current {
		t.Fatalf("%s revision conflict = %+v, want current %d", surface, apiErr, current)
	}
}

func assertRESTSRevisionConflict(t *testing.T, status int, body []byte, current int64) {
	t.Helper()
	if status != http.StatusPreconditionFailed {
		t.Fatalf("REST revision conflict status = %d, body = %s", status, body)
	}
	problem := decodeProblem(t, body)
	if problem["code"] != gateway.CodeRevisionConflict || problem["current_revision"] != float64(current) {
		t.Fatalf("REST revision conflict = %s", body)
	}
}

func containsJSONCodeAndRevision(t *testing.T, body []byte, code string, revision int64) bool {
	t.Helper()
	var payload struct {
		Code            string `json:"code"`
		CurrentRevision *int64 `json:"current_revision"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode tool error %s: %v", body, err)
	}
	return payload.Code == code && payload.CurrentRevision != nil && int64(*payload.CurrentRevision) == revision
}

func assertFullLifecycleConsistency(
	t *testing.T,
	h *testHarness,
	session *mcp.ClientSession,
	limitedTokenValue string,
	workspaceID string,
	workspaceBase string,
) {
	t.Helper()
	status, headers, body := h.request(http.MethodPost, workspaceBase+"/todos", fullToken, map[string]string{
		"Content-Type":    "application/json",
		"Idempotency-Key": "lifecycle-rest-create",
	}, map[string]any{
		"title":     "生命周期一致性",
		"note":      "REST 创建",
		"tag_names": []string{"生命周期", "共享"},
	})
	if status != http.StatusCreated || headers.Get("ETag") != `"rev-1"` {
		t.Fatalf("REST create status=%d headers=%v body=%s", status, headers, body)
	}
	var created todo.TodoDTO
	decodeDataEnvelope(t, body, &created)
	if created.Revision != 1 || len(created.Tags) != 2 || headers.Get("Location") != workspaceBase+"/todos/"+created.ID {
		t.Fatalf("REST created Todo = %+v, Location=%q", created, headers.Get("Location"))
	}
	lifecycleTagID := findTagID(t, created.Tags, "生命周期")
	sharedTagID := findTagID(t, created.Tags, "共享")

	assertTodoAcrossSurfaces(t, h, workspaceID, created.ID, session)

	status, headers, body = h.request(http.MethodPut, workspaceBase+"/todos/"+created.ID+"/tags", fullToken, map[string]string{
		"Content-Type":    "application/json",
		"If-Match":        `"rev-1"`,
		"Idempotency-Key": "lifecycle-rest-replace-tags",
	}, map[string]any{"tag_ids": []string{lifecycleTagID}})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-2"` {
		t.Fatalf("REST replace tags status=%d headers=%v body=%s", status, headers, body)
	}
	var replaced todo.TodoDTO
	decodeDataEnvelope(t, body, &replaced)
	if replaced.Revision != 2 || len(replaced.Tags) != 1 || replaced.Tags[0].ID != lifecycleTagID {
		t.Fatalf("REST replaced Todo = %+v", replaced)
	}
	assertTodoAcrossSurfaces(t, h, workspaceID, created.ID, session)

	updated := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req-lifecycle-wails-update", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoUpdate,
		Input:      json.RawMessage(`{"todo_id":"` + created.ID + `","expected_revision":2,"title":"生命周期已更新","note":"跨端一致","priority":"P2"}`),
	})
	if updated.Revision != 3 || updated.Title != "生命周期已更新" || updated.Priority == nil || *updated.Priority != "P2" {
		t.Fatalf("Wails updated Todo = %+v", updated)
	}
	assertTodoAcrossSurfaces(t, h, workspaceID, created.ID, session)

	status, headers, body = h.request(http.MethodPost, workspaceBase+"/todos/"+created.ID+"/activities", fullToken, map[string]string{
		"Content-Type":    "application/json",
		"If-Match":        `"rev-3"`,
		"Idempotency-Key": "lifecycle-rest-comment",
	}, map[string]any{"body": "REST 评论"})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-4"` {
		t.Fatalf("REST comment status=%d headers=%v body=%s", status, headers, body)
	}
	result, body := callTool(t, session, "todo_add_activity", map[string]any{
		"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 4,
		"body": "MCP 评论", "idempotency_key": "lifecycle-mcp-comment",
	})
	if result.IsError {
		t.Fatalf("MCP comment = %s", body)
	}
	var mcpCommented todo.TodoDTO
	if err := json.Unmarshal(body, &mcpCommented); err != nil || mcpCommented.Revision != 5 {
		t.Fatalf("MCP commented Todo = %+v, err=%v", mcpCommented, err)
	}

	activitiesREST := fetchRESTActivities(t, h, workspaceBase+"/todos/"+created.ID+"/activities?limit=200")
	activitiesWails := invokeCore[todo.TodoActivityListDTO](t, h, gateway.Request{
		RequestID: "req-lifecycle-wails-activities", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoListActivities,
		Input:      json.RawMessage(`{"todo_id":"` + created.ID + `","limit":200}`),
	})
	if !reflect.DeepEqual(activitiesREST, activitiesWails) || len(activitiesWails.Items) != 5 {
		t.Fatalf("activity mismatch REST=%+v Wails=%+v", activitiesREST, activitiesWails)
	}
	foundRESTComment, foundMCPComment := false, false
	for _, activity := range activitiesWails.Items {
		if activity.Body != nil && *activity.Body == "REST 评论" && activity.ActorType == string(identity.ActorUser) {
			foundRESTComment = true
		}
		if activity.Body != nil && *activity.Body == "MCP 评论" && activity.ActorType == string(identity.ActorMCPClient) {
			foundMCPComment = true
		}
	}
	if !foundRESTComment || !foundMCPComment {
		t.Fatalf("activity actors missing REST=%v MCP=%v items=%+v", foundRESTComment, foundMCPComment, activitiesWails.Items)
	}

	result, body = callTool(t, session, "todo_complete", map[string]any{
		"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 5,
		"idempotency_key": "lifecycle-mcp-complete",
	})
	if result.IsError {
		t.Fatalf("MCP complete = %s", body)
	}
	var completed todo.TodoDTO
	if err := json.Unmarshal(body, &completed); err != nil || completed.Revision != 6 || completed.Status != string(todo.StatusDone) {
		t.Fatalf("MCP completed Todo = %+v, err=%v", completed, err)
	}
	assertTodoAcrossSurfaces(t, h, workspaceID, created.ID, session)

	status, headers, body = h.request(http.MethodPost, workspaceBase+"/todos/"+created.ID+"/reopen", fullToken, map[string]string{
		"Content-Type":    "application/json",
		"If-Match":        `"rev-6"`,
		"Idempotency-Key": "lifecycle-rest-reopen",
	}, map[string]any{})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-7"` {
		t.Fatalf("REST reopen status=%d headers=%v body=%s", status, headers, body)
	}
	var reopened todo.TodoDTO
	decodeDataEnvelope(t, body, &reopened)
	if reopened.Revision != 7 || reopened.Status != string(todo.StatusOpen) || reopened.ClosedAtMs != nil {
		t.Fatalf("REST reopened Todo = %+v", reopened)
	}
	assertTodoAcrossSurfaces(t, h, workspaceID, created.ID, session)

	wailsStale := invokeCoreEnvelope(t, h, gateway.Request{
		RequestID: "req-lifecycle-wails-stale", WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoUpdate,
		Input:      json.RawMessage(`{"todo_id":"` + created.ID + `","expected_revision":6,"title":"stale"}`),
	})
	assertRevisionConflict(t, "Wails lifecycle", wailsStale.Error, 7)
	status, _, body = h.request(http.MethodPatch, workspaceBase+"/todos/"+created.ID, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-6"`,
	}, map[string]any{"title": "REST stale"})
	assertRESTSRevisionConflict(t, status, body, 7)
	result, body = callTool(t, session, "todo_update", map[string]any{
		"workspace_id": workspaceID, "todo_id": created.ID, "expected_revision": 6, "title": "MCP stale",
	})
	if !result.IsError || !containsJSONCodeAndRevision(t, body, "revision_conflict", 7) {
		t.Fatalf("MCP lifecycle stale conflict = %+v body=%s", result, body)
	}

	status, _, body = h.request(http.MethodPut, workspaceBase+"/todos/"+created.ID+"/tags", limitedTokenValue, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-7"`, "Idempotency-Key": "lifecycle-limited-tags",
	}, map[string]any{"tag_ids": []string{sharedTagID}})
	if status != http.StatusForbidden || decodeProblem(t, body)["code"] != gateway.CodePermissionDenied {
		t.Fatalf("REST limited tag write status=%d body=%s", status, body)
	}

	assertWorkspaceIsolation(t, h, workspaceBase, workspaceID, created.ID, session)
}

func assertTodoAcrossSurfaces(
	t *testing.T,
	h *testHarness,
	workspaceID string,
	todoID string,
	session *mcp.ClientSession,
) todo.TodoDTO {
	t.Helper()
	base := "/flanker/api/v1/workspaces/" + workspaceID

	status, headers, body := h.request(http.MethodGet, base+"/todos/"+todoID, fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("REST Todo read status=%d body=%s", status, body)
	}
	var restTodo todo.TodoDTO
	decodeDataEnvelope(t, body, &restTodo)
	if headers.Get("ETag") != fmt.Sprintf("\"rev-%d\"", restTodo.Revision) {
		t.Fatalf("REST ETag=%q for revision %d", headers.Get("ETag"), restTodo.Revision)
	}

	wailsTodo := invokeCore[todo.TodoDTO](t, h, gateway.Request{
		RequestID: "req-lifecycle-wails-read-" + fmt.Sprint(restTodo.Revision), WorkspaceID: workspaceID,
		Capability: todo.CapabilityTodoGet, Input: json.RawMessage(`{"todo_id":"` + todoID + `"}`),
	})
	result, mcpBody := callTool(t, session, "todo_read", map[string]any{
		"workspace_id": workspaceID, "todo_id": todoID,
	})
	if result.IsError {
		t.Fatalf("MCP Todo read = %s", mcpBody)
	}
	var mcpTodo todo.TodoDTO
	if err := json.Unmarshal(mcpBody, &mcpTodo); err != nil {
		t.Fatalf("decode MCP Todo read %s: %v", mcpBody, err)
	}
	if !reflect.DeepEqual(restTodo, wailsTodo) || !reflect.DeepEqual(restTodo, mcpTodo) {
		t.Fatalf("cross-surface Todo mismatch REST=%+v Wails=%+v MCP=%+v", restTodo, wailsTodo, mcpTodo)
	}
	return restTodo
}

func fetchRESTActivities(t *testing.T, h *testHarness, path string) todo.TodoActivityListDTO {
	t.Helper()
	status, _, body := h.request(http.MethodGet, path, fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("REST activities status=%d body=%s", status, body)
	}
	var activities todo.TodoActivityListDTO
	decodeDataEnvelope(t, body, &activities)
	return activities
}

func assertWorkspaceIsolation(
	t *testing.T,
	h *testHarness,
	firstWorkspaceBase string,
	firstWorkspaceID string,
	firstTodoID string,
	firstSession *mcp.ClientSession,
) {
	t.Helper()
	secondPrincipal, secondToken := addSecondWorkspace(t, h)
	secondWorkspaceID := secondPrincipal.WorkspaceID().String()
	secondBase := "/flanker/api/v1/workspaces/" + secondWorkspaceID
	secondSession, _ := h.connectMCP(secondToken, "", nil)

	status, _, body := h.request(http.MethodGet, firstWorkspaceBase+"/todos/"+firstTodoID, secondToken, nil, nil)
	if status != http.StatusNotFound || decodeProblem(t, body)["code"] != gateway.CodeWorkspaceNotFound {
		t.Fatalf("cross-workspace REST read status=%d body=%s", status, body)
	}
	status, _, body = h.request(http.MethodGet, secondBase+"/todos/"+firstTodoID, fullToken, nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("first token read under second workspace status=%d body=%s", status, body)
	}
	status, _, body = h.request(http.MethodGet, secondBase+"/todos?limit=10", secondToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("second workspace list status=%d body=%s", status, body)
	}
	var emptyPage todo.TodoPageDTO
	decodeDataEnvelope(t, body, &emptyPage)
	if len(emptyPage.Items) != 0 {
		t.Fatalf("second workspace unexpectedly sees Todos: %+v", emptyPage)
	}

	secondMCPRead, secondMCPBody := callTool(t, secondSession, "todo_read", map[string]any{
		"workspace_id": firstWorkspaceID, "todo_id": firstTodoID,
	})
	if !secondMCPRead.IsError || toolErrorCode(t, secondMCPRead) != gateway.CodeWorkspaceNotFound {
		t.Fatalf("cross-workspace MCP read = %+v body=%s", secondMCPRead, secondMCPBody)
	}
	firstMCPRead, firstMCPBody := callTool(t, firstSession, "todo_read", map[string]any{
		"workspace_id": secondWorkspaceID, "todo_id": firstTodoID,
	})
	if !firstMCPRead.IsError || toolErrorCode(t, firstMCPRead) != gateway.CodeWorkspaceNotFound {
		t.Fatalf("first MCP read under second workspace = %+v body=%s", firstMCPRead, firstMCPBody)
	}

	wrongWorkspace := invokeCoreEnvelope(t, h, gateway.Request{
		RequestID: "req-lifecycle-workspace-isolation", WorkspaceID: secondWorkspaceID,
		Capability: todo.CapabilityTodoList, Input: json.RawMessage(`{}`),
	})
	if wrongWorkspace.Error == nil || wrongWorkspace.Error.Code != gateway.CodeWorkspaceNotFound {
		t.Fatalf("Wails cross-workspace list error = %+v", wrongWorkspace.Error)
	}
}

func addSecondWorkspace(t *testing.T, h *testHarness) (identity.Principal, string) {
	t.Helper()
	ids := platform.NewULIDGenerator()
	workspaceID, err := ids.NewID()
	if err != nil {
		t.Fatalf("generate second workspace ID: %v", err)
	}
	userID, err := ids.NewID()
	if err != nil {
		t.Fatalf("generate second user ID: %v", err)
	}
	now := platform.NormalizeTime(time.Now())
	nowMs := platform.UnixMillis(now)
	db, err := sqlite.Open(context.Background(), h.dbPath)
	if err != nil {
		t.Fatalf("open database for second workspace: %v", err)
	}
	if err := db.WriteTx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO workspaces (id, name, slug, status, default_timezone, settings, revision, created_at_ms, updated_at_ms)
			 VALUES (?, 'Second Workspace', 'second', 'active', 'UTC', NULL, 1, ?, ?)`,
			workspaceID.String(), nowMs, nowMs,
		); err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO users (id, display_name, primary_email, email_key, timezone, locale, status, revision, created_at_ms, updated_at_ms, deleted_at_ms)
			 VALUES (?, 'Second User', NULL, NULL, NULL, 'zh-CN', 'active', 1, ?, ?, NULL)`,
			userID.String(), nowMs, nowMs,
		); err != nil {
			return err
		}
		_, err := tx.ExecContext(
			context.Background(),
			`INSERT INTO workspace_members (workspace_id, user_id, role, status, joined_at_ms, updated_at_ms)
			 VALUES (?, ?, 'owner', 'active', ?, ?)`,
			workspaceID.String(), userID.String(), nowMs, nowMs,
		)
		return err
	}); err != nil {
		_ = db.Close()
		t.Fatalf("insert second workspace: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close second workspace database: %v", err)
	}

	principal := h.core.Principal()
	principal.Workspace = identity.Workspace{
		ID: workspaceID, Name: "Second Workspace", Slug: "second", Status: identity.WorkspaceActive,
		DefaultTimezone: "UTC", Revision: platform.InitialRevision, CreatedAt: now, UpdatedAt: now,
	}
	principal.User = identity.User{
		ID: userID, DisplayName: "Second User", Locale: "zh-CN", Status: identity.UserActive,
		Revision: platform.InitialRevision, CreatedAt: now, UpdatedAt: now,
	}
	principal.Membership = identity.WorkspaceMember{
		WorkspaceID: workspaceID, UserID: userID, Role: identity.RoleOwner, Status: identity.MemberActive,
		JoinedAt: now, UpdatedAt: now,
	}
	principal.Actor = identity.Actor{Type: identity.ActorUser, ID: userID.String()}
	const secondToken = "flanker-second-workspace-test-token"
	if err := h.auth.AddToken(secondToken, auth.Grant{Principal: principal, Scopes: capability.AllScopes()}); err != nil {
		t.Fatalf("add second workspace token: %v", err)
	}
	return principal, secondToken
}

func findTagID(t *testing.T, tags []todo.TagDTO, name string) string {
	t.Helper()
	for _, tag := range tags {
		if tag.Name == name {
			return tag.ID
		}
	}
	t.Fatalf("tag %q not found in %+v", name, tags)
	return ""
}
