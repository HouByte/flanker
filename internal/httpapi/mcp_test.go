package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/storage/sqlite"
	"github.com/HouByte/flanker/internal/todo"
)

func TestMCPToolsResourcesScopesAndIdempotency(t *testing.T) {
	h := newTestHarness(t)
	session, _ := h.connectMCP(fullToken, "", nil)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tools, err := session.ListTools(ctx, &mcp.ListToolsParams{})
	if err != nil {
		t.Fatalf("ListTools(): %v", err)
	}
	if len(tools.Tools) != len(toolNames) {
		t.Fatalf("tool count = %d, want %d", len(tools.Tools), len(toolNames))
	}
	names := make(map[string]bool)
	for _, tool := range tools.Tools {
		names[tool.Name] = true
		if _, ok := tool.Meta["io.flanker/descriptor"]; !ok {
			t.Fatalf("tool %s missing descriptor metadata", tool.Name)
		}
		schema := schemaMap(t, tool)
		properties, _ := schema["properties"].(map[string]any)
		if _, ok := properties["workspace_id"]; !ok {
			t.Fatalf("tool %s schema missing workspace_id", tool.Name)
		}
		if _, ok := schema["additionalProperties"]; !ok {
			t.Fatalf("tool %s schema does not close additional properties", tool.Name)
		}
	}
	for _, name := range toolNames {
		if !names[name] {
			t.Fatalf("tools/list missing %s", name)
		}
	}
	createSchema := schemaMap(t, findTool(t, tools.Tools, "todo_create"))
	if !containsAny(createSchema["required"], "workspace_id") || !containsAny(createSchema["required"], "idempotency_key") {
		t.Fatalf("todo_create required fields = %#v", createSchema["required"])
	}
	searchSchema := schemaMap(t, findTool(t, tools.Tools, "todo_search"))
	searchProps, _ := searchSchema["properties"].(map[string]any)
	if _, ok := searchProps["idempotency_key"]; ok {
		t.Fatalf("todo_search exposes idempotency_key: %#v", searchProps)
	}
	updateTool := findTool(t, tools.Tools, "todo_update")
	updateDescriptor, ok := updateTool.Meta["io.flanker/descriptor"].(map[string]any)
	if !ok {
		t.Fatalf("todo_update descriptor metadata = %#v", updateTool.Meta)
	}
	conditionalScopes, ok := updateDescriptor["conditional_scopes"].([]any)
	if !ok || len(conditionalScopes) != 1 {
		t.Fatalf("todo_update conditional scopes = %#v", updateDescriptor["conditional_scopes"])
	}
	condition, _ := conditionalScopes[0].(map[string]any)
	if condition["field"] != "status" || condition["scope"] != string(capability.ScopeTodoComplete) {
		t.Fatalf("todo_update condition = %#v", condition)
	}

	templates, err := session.ListResourceTemplates(ctx, &mcp.ListResourceTemplatesParams{})
	if err != nil {
		t.Fatalf("ListResourceTemplates(): %v", err)
	}
	templateURIs := make(map[string]bool)
	for _, template := range templates.ResourceTemplates {
		templateURIs[template.URITemplate] = true
	}
	if !templateURIs["flanker://workspaces/{workspace_id}/todos"] || !templateURIs["flanker://workspaces/{workspace_id}/todos/{todo_id}"] {
		t.Fatalf("resource templates = %+v", templateURIs)
	}

	result, _ := callTool(t, session, "todo_create", map[string]any{
		"workspace_id": h.workspaceID.String(),
		"title":        "Created by MCP",
	})
	if !result.IsError || toolErrorCode(t, result) != "idempotency_key_required" {
		t.Fatalf("todo_create without key = %+v, error = %s", result, toolErrorCode(t, result))
	}
	createdArgs := map[string]any{
		"workspace_id":    h.workspaceID.String(),
		"idempotency_key": "mcp-create-key-1",
		"title":           "Created by MCP",
	}
	result, body := callTool(t, session, "todo_create", createdArgs)
	if result.IsError || result.StructuredContent == nil {
		t.Fatalf("todo_create result = %+v, body = %s", result, body)
	}
	var created todo.TodoDTO
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decode created Todo: %v, body = %s", err, body)
	}
	fullGrant, err := h.auth.ResolveAuthorization([]string{"Bearer " + fullToken})
	if err != nil {
		t.Fatalf("resolve full grant: %v", err)
	}
	clientID := fullGrant.Fingerprint()
	if created.CreatedByType != string(identity.ActorMCPClient) || created.CreatedByID != clientID {
		t.Fatalf("MCP created_by = %s/%s, want mcp_client/%s", created.CreatedByType, created.CreatedByID, clientID)
	}
	if created.SourceType != string(todo.SourceMCP) || created.SourceID == nil || *created.SourceID != clientID {
		t.Fatalf("MCP source = %s/%v, want mcp/%s", created.SourceType, created.SourceID, clientID)
	}
	if created.ID == "" || created.Revision != 1 || created.Title != "Created by MCP" {
		t.Fatalf("created Todo = %+v", created)
	}
	result, replayBody := callTool(t, session, "todo_create", createdArgs)
	if result.IsError {
		t.Fatalf("todo_create replay = %s", replayBody)
	}
	var replayed todo.TodoDTO
	if err := json.Unmarshal(replayBody, &replayed); err != nil {
		t.Fatalf("decode replay: %v", err)
	}
	if replayed.ID != created.ID || replayed.Revision != created.Revision {
		t.Fatalf("replayed Todo = %+v, original = %+v", replayed, created)
	}
	result, body = callTool(t, session, "todo_create", map[string]any{
		"workspace_id":    h.workspaceID.String(),
		"idempotency_key": "mcp-create-key-1",
		"title":           "Different title",
	})
	if !result.IsError || toolErrorCode(t, result) != "idempotency_conflict" {
		t.Fatalf("todo_create reuse different body = %+v, body = %s", result, body)
	}

	result, body = callTool(t, session, "todo_read", map[string]any{
		"workspace_id": h.workspaceID.String(), "todo_id": created.ID,
	})
	if result.IsError {
		t.Fatalf("todo_read = %s", body)
	}
	var detail todo.TodoDetailDTO
	if err := json.Unmarshal(body, &detail); err != nil || detail.ID != created.ID {
		t.Fatalf("read detail = %+v, err = %v", detail, err)
	}

	result, body = callTool(t, session, "todo_search", map[string]any{
		"workspace_id": h.workspaceID.String(), "statuses": []string{"open"}, "limit": 10,
	})
	if result.IsError {
		t.Fatalf("todo_search = %s", body)
	}
	var page todo.TodoPageDTO
	if err := json.Unmarshal(body, &page); err != nil || len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("search page = %+v, err = %v", page, err)
	}

	result, body = callTool(t, session, "todo_list_tags", map[string]any{"workspace_id": h.workspaceID.String()})
	if result.IsError {
		t.Fatalf("todo_list_tags = %s", body)
	}
	var tags todo.TagListDTO
	if err := json.Unmarshal(body, &tags); err != nil || tags.Items == nil {
		t.Fatalf("tags = %+v, err = %v", tags, err)
	}

	result, body = callTool(t, session, "todo_update", map[string]any{
		"workspace_id":      h.workspaceID.String(),
		"todo_id":           created.ID,
		"expected_revision": 1,
		"title":             "Updated by MCP",
	})
	if result.IsError {
		t.Fatalf("todo_update = %s", body)
	}
	var updated todo.TodoDTO
	if err := json.Unmarshal(body, &updated); err != nil || updated.Revision != 2 || updated.Title != "Updated by MCP" {
		t.Fatalf("updated Todo = %+v, err = %v", updated, err)
	}
	result, body = callTool(t, session, "todo_update", map[string]any{
		"workspace_id":      h.workspaceID.String(),
		"todo_id":           created.ID,
		"expected_revision": 1,
		"title":             "Stale",
	})
	if !result.IsError || toolErrorCode(t, result) != "revision_conflict" || !strings.Contains(string(body), `"current_revision":2`) {
		t.Fatalf("stale update = %+v, body = %s", result, body)
	}

	result, body = callTool(t, session, "todo_complete", map[string]any{
		"workspace_id": h.workspaceID.String(), "todo_id": created.ID, "expected_revision": 2,
	})
	if result.IsError {
		t.Fatalf("todo_complete = %s", body)
	}
	var completed todo.TodoDTO
	if err := json.Unmarshal(body, &completed); err != nil || completed.Status != string(todo.StatusDone) || completed.Revision != 3 {
		t.Fatalf("completed Todo = %+v, err = %v", completed, err)
	}
	result, body = callTool(t, session, "todo_reopen", map[string]any{
		"workspace_id": h.workspaceID.String(), "todo_id": created.ID, "expected_revision": 3,
	})
	if result.IsError {
		t.Fatalf("todo_reopen = %s", body)
	}
	var reopened todo.TodoDTO
	if err := json.Unmarshal(body, &reopened); err != nil || reopened.Status != string(todo.StatusOpen) || reopened.Revision != 4 {
		t.Fatalf("reopened Todo = %+v, err = %v", reopened, err)
	}

	activityArgs := map[string]any{
		"workspace_id": h.workspaceID.String(), "todo_id": created.ID,
		"expected_revision": 4, "body": "from MCP", "idempotency_key": "mcp-activity-key-1",
	}
	result, body = callTool(t, session, "todo_add_activity", activityArgs)
	if result.IsError {
		t.Fatalf("todo_add_activity = %s", body)
	}
	var activityTodo todo.TodoDTO
	if err := json.Unmarshal(body, &activityTodo); err != nil || activityTodo.Revision != 5 {
		t.Fatalf("activity Todo = %+v, err = %v", activityTodo, err)
	}
	result, body = callTool(t, session, "todo_add_activity", activityArgs)
	if result.IsError {
		t.Fatalf("todo_add_activity replay = %s", body)
	}
	var activityReplay todo.TodoDTO
	if err := json.Unmarshal(body, &activityReplay); err != nil || activityReplay.Revision != 5 {
		t.Fatalf("activity replay = %+v, err = %v", activityReplay, err)
	}

	activityStatus, _, activityBody := h.request(http.MethodGet,
		"/flanker/api/v1/workspaces/"+h.workspaceID.String()+"/todos/"+created.ID+"/activities?limit=20",
		fullToken, nil, nil)
	if activityStatus != http.StatusOK {
		t.Fatalf("read MCP activities status = %d, body = %s", activityStatus, activityBody)
	}
	var activities todo.TodoActivityListDTO
	decodeDataEnvelope(t, activityBody, &activities)
	foundMCPComment := false
	for _, activity := range activities.Items {
		if activity.ActorType != string(identity.ActorMCPClient) || activity.ActorID != clientID {
			t.Fatalf("MCP activity actor = %s/%s, want mcp_client/%s: %+v", activity.ActorType, activity.ActorID, clientID, activity)
		}
		if activity.Body != nil && *activity.Body == "from MCP" {
			foundMCPComment = true
		}
	}
	if !foundMCPComment {
		t.Fatalf("MCP activities = %+v, missing comment", activities)
	}

	auditDB, err := sqlite.Open(context.Background(), h.dbPath)
	if err != nil {
		t.Fatalf("open audit database: %v", err)
	}
	defer auditDB.Close()
	for _, capabilityName := range []string{
		todo.CapabilityTodoCreate, todo.CapabilityTodoUpdate, todo.CapabilityTodoComplete,
		todo.CapabilityTodoReopen, todo.CapabilityTodoAddActivity,
	} {
		var actorType, actorID string
		if err := auditDB.Reader().QueryRowContext(context.Background(),
			`SELECT actor_type, actor_id FROM capability_audit_logs
			 WHERE capability = ? AND outcome = 'allowed'
			 ORDER BY rowid DESC LIMIT 1`,
			capabilityName,
		).Scan(&actorType, &actorID); err != nil {
			t.Fatalf("read %s audit: %v", capabilityName, err)
		}
		if actorType != string(identity.ActorMCPClient) || actorID != clientID {
			t.Fatalf("%s audit actor = %s/%s, want mcp_client/%s", capabilityName, actorType, actorID, clientID)
		}
	}

	result, body = callTool(t, session, "todo_search", map[string]any{
		"workspace_id": h.workspaceID.String(), "scopes": []string{"workspace.todo.write"},
	})
	if !result.IsError || toolErrorCode(t, result) != "invalid_request" {
		t.Fatalf("client scope injection = %+v, body = %s", result, body)
	}
	otherWorkspace, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate workspace ID: %v", err)
	}
	result, body = callTool(t, session, "todo_search", map[string]any{"workspace_id": otherWorkspace.String()})
	if !result.IsError || toolErrorCode(t, result) != "workspace_not_found" {
		t.Fatalf("cross-workspace MCP search = %+v, body = %s", result, body)
	}
	if bytes.Contains(body, []byte("Created by MCP")) {
		t.Fatalf("cross-workspace error leaked Todo data: %s", body)
	}

	collectionURI := fmt.Sprintf("flanker://workspaces/%s/todos", h.workspaceID.String())
	itemURI := fmt.Sprintf("flanker://workspaces/%s/todos/%s", h.workspaceID.String(), created.ID)
	resource, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: collectionURI})
	if err != nil || len(resource.Contents) != 1 {
		t.Fatalf("read collection resource = %+v, err = %v", resource, err)
	}
	var resourcePage todo.TodoPageDTO
	if err := json.Unmarshal([]byte(resource.Contents[0].Text), &resourcePage); err != nil || len(resourcePage.Items) != 1 {
		t.Fatalf("collection resource = %+v, err = %v", resourcePage, err)
	}
	resource, err = session.ReadResource(ctx, &mcp.ReadResourceParams{URI: itemURI})
	if err != nil || len(resource.Contents) != 1 {
		t.Fatalf("read item resource = %+v, err = %v", resource, err)
	}
	if _, err := session.ReadResource(ctx, &mcp.ReadResourceParams{
		URI: fmt.Sprintf("flanker://workspaces/%s/todos/%s", otherWorkspace.String(), created.ID),
	}); err == nil {
		t.Fatal("cross-workspace resource read succeeded")
	}

	limited, _ := h.connectMCP(limitedToken, "", nil)
	result, body = callTool(t, limited, "todo_search", map[string]any{"workspace_id": h.workspaceID.String()})
	if result.IsError {
		t.Fatalf("limited todo_search = %s", body)
	}
	result, body = callTool(t, limited, "todo_create", map[string]any{
		"workspace_id": h.workspaceID.String(), "title": "Denied", "idempotency_key": "limited-create",
	})
	if !result.IsError || toolErrorCode(t, result) != "permission_denied" {
		t.Fatalf("limited todo_create = %+v, body = %s", result, body)
	}
	result, body = callTool(t, limited, "todo_list_tags", map[string]any{"workspace_id": h.workspaceID.String()})
	if !result.IsError || toolErrorCode(t, result) != "permission_denied" {
		t.Fatalf("limited todo_list_tags = %+v, body = %s", result, body)
	}
	writeOnly, _ := h.connectMCP(writeOnlyToken, "", nil)
	for _, testCase := range []struct {
		tool string
		args map[string]any
	}{
		{"todo_complete", map[string]any{"workspace_id": h.workspaceID.String(), "todo_id": created.ID, "expected_revision": 5}},
		{"todo_reopen", map[string]any{"workspace_id": h.workspaceID.String(), "todo_id": created.ID, "expected_revision": 5}},
		{"todo_update", map[string]any{"workspace_id": h.workspaceID.String(), "todo_id": created.ID, "expected_revision": 5, "status": "done"}},
	} {
		result, body = callTool(t, writeOnly, testCase.tool, testCase.args)
		if !result.IsError || toolErrorCode(t, result) != gateway.CodePermissionDenied {
			t.Fatalf("%s without complete scope = %+v, body = %s", testCase.tool, result, body)
		}
	}
	workspaceOnly, _ := h.connectMCP(workspaceToken, "", nil)
	if _, err := workspaceOnly.ReadResource(ctx, &mcp.ReadResourceParams{URI: itemURI}); err == nil {
		t.Fatal("resource read without Todo scope succeeded")
	}

	status, _, body := h.request(http.MethodPost, "/flanker/mcp", "", map[string]string{
		"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
	}, `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`)
	if status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated MCP status = %d, body = %s", status, body)
	}
	optionsHeaders := map[string]string{
		"Origin": "https://portal.example.test", "Access-Control-Request-Method": "POST",
		"Access-Control-Request-Headers": "Authorization, Content-Type, Mcp-Protocol-Version",
	}
	status, headers, body := h.request(http.MethodOptions, "/flanker/mcp", "", optionsHeaders, nil)
	if status != http.StatusNoContent || headers.Get("Access-Control-Allow-Origin") != "https://portal.example.test" {
		t.Fatalf("MCP preflight status = %d, headers = %v, body = %s", status, headers, body)
	}
	badOrigin := map[string]string{"Origin": "https://bad.example.test"}
	status, headers, body = h.request(http.MethodPost, "/flanker/mcp", fullToken, badOrigin, nil)
	if status != http.StatusForbidden || headers.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("MCP disallowed origin status = %d, headers = %v, body = %s", status, headers, body)
	}
}

func TestMCPResourceSubscriptionsAcrossProtocolVersions(t *testing.T) {
	h := newTestHarness(t)
	item := h.createTodoREST("Notify me", "mcp-notify-todo")
	itemURI := fmt.Sprintf("flanker://workspaces/%s/todos/%s", h.workspaceID.String(), item.ID)

	modernUpdates := make(chan string, 8)
	modern, _ := h.connectMCP(fullToken, "2026-07-28", &mcp.ClientOptions{
		ResourceUpdatedHandler: func(_ context.Context, req *mcp.ResourceUpdatedNotificationRequest) {
			if req != nil && req.Params != nil {
				select {
				case modernUpdates <- req.Params.URI:
				default:
				}
			}
		},
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := modern.Subscribe(ctx, &mcp.SubscribeParams{URI: itemURI}); err != nil {
		t.Fatalf("modern Subscribe(): %v", err)
	}
	time.Sleep(100 * time.Millisecond)
	revision := int64(1)
	for i := 0; i < 5; i++ {
		revision++
		h.patchTodoREST(item.ID, revision-1, fmt.Sprintf("Notify me %d", i))
		select {
		case uri := <-modernUpdates:
			if uri != itemURI {
				t.Fatalf("modern notification URI = %q, want %q", uri, itemURI)
			}
			goto modernNotified
		case <-time.After(500 * time.Millisecond):
		}
	}
	t.Fatal("timed out waiting for modern MCP resource notification")
modernNotified:

	legacyUpdates := make(chan string, 8)
	legacy, _ := h.connectMCP(fullToken, "2025-11-25", &mcp.ClientOptions{
		ResourceUpdatedHandler: func(_ context.Context, req *mcp.ResourceUpdatedNotificationRequest) {
			if req != nil && req.Params != nil {
				select {
				case legacyUpdates <- req.Params.URI:
				default:
				}
			}
		},
	})
	legacyCtx, legacyCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer legacyCancel()
	if err := legacy.Subscribe(legacyCtx, &mcp.SubscribeParams{URI: itemURI}); err != nil {
		t.Fatalf("legacy Subscribe(): %v", err)
	}
	revision++
	h.patchTodoREST(item.ID, revision-1, "Legacy notification")
	select {
	case uri := <-legacyUpdates:
		if uri != itemURI {
			t.Fatalf("legacy notification URI = %q, want %q", uri, itemURI)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for legacy MCP resource notification")
	}
	_ = outbox.TopicTodoUpdated
}

func (h *testHarness) patchTodoREST(todoID string, expectedRevision int64, title string) {
	h.t.Helper()
	status, _, body := h.request(http.MethodPatch, "/flanker/api/v1/workspaces/"+h.workspaceID.String()+"/todos/"+todoID, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": fmt.Sprintf(`"rev-%d"`, expectedRevision),
	}, map[string]any{"title": title})
	if status != http.StatusOK {
		h.t.Fatalf("patch Todo status = %d, body = %s", status, body)
	}
}

var toolNames = []string{
	"todo_search", "todo_read", "todo_create", "todo_update",
	"todo_complete", "todo_reopen", "todo_list_tags", "todo_add_activity",
}

func findTool(t *testing.T, tools []*mcp.Tool, name string) *mcp.Tool {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool
		}
	}
	t.Fatalf("tool %s not found", name)
	return nil
}

func schemaMap(t *testing.T, tool *mcp.Tool) map[string]any {
	t.Helper()
	encoded, err := json.Marshal(tool.InputSchema)
	if err != nil {
		t.Fatalf("marshal schema: %v", err)
	}
	var result map[string]any
	if err := json.Unmarshal(encoded, &result); err != nil {
		t.Fatalf("decode schema: %v", err)
	}
	return result
}

func containsAny(raw any, target string) bool {
	values, ok := raw.([]any)
	if !ok {
		return false
	}
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func toolErrorCode(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	body := toolResultJSON(t, result)
	var payload struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("decode tool error: %v, body = %s", err, body)
	}
	return payload.Code
}

func TestMCPCORSExposesAndReusesSessionHeader(t *testing.T) {
	h := newTestHarness(t)
	origin := "https://portal.example.test"
	initBody := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"cors-test","version":"1.0"}}}`
	headers := map[string]string{
		"Origin":       origin,
		"Content-Type": "application/json",
		"Accept":       "application/json, text/event-stream",
	}
	status, responseHeaders, body := h.request(http.MethodPost, "/flanker/mcp", fullToken, headers, initBody)
	if status != http.StatusOK {
		t.Fatalf("MCP initialize status = %d, body = %s", status, body)
	}
	sessionID := responseHeaders.Get("Mcp-Session-Id")
	if sessionID == "" {
		t.Fatalf("MCP initialize did not return Mcp-Session-Id, headers = %v", responseHeaders)
	}
	if responseHeaders.Get("Access-Control-Allow-Origin") != origin {
		t.Fatalf("MCP initialize allow origin = %q", responseHeaders.Get("Access-Control-Allow-Origin"))
	}
	if !strings.Contains(strings.ToLower(responseHeaders.Get("Access-Control-Expose-Headers")), "mcp-session-id") {
		t.Fatalf("MCP initialize expose headers = %q, want Mcp-Session-Id", responseHeaders.Get("Access-Control-Expose-Headers"))
	}

	headers["Mcp-Session-Id"] = sessionID
	headers["MCP-Protocol-Version"] = "2025-06-18"
	status, responseHeaders, body = h.request(http.MethodPost, "/flanker/mcp", fullToken, headers,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`)
	if status != http.StatusOK || !bytes.Contains(body, []byte("todo_search")) {
		t.Fatalf("MCP session reuse status = %d, body = %s", status, body)
	}
	if responseHeaders.Get("Access-Control-Allow-Origin") != origin ||
		!strings.Contains(strings.ToLower(responseHeaders.Get("Access-Control-Expose-Headers")), "mcp-session-id") {
		t.Fatalf("MCP session reuse CORS headers = %v", responseHeaders)
	}
}
