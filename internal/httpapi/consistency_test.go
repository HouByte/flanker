package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/HouByte/flanker/internal/gateway"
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
