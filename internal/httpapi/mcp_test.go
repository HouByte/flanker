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
		if _, ok := properties["workspace_id"]; ok {
			t.Fatalf("tool %s schema must not expose workspace_id", tool.Name)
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
	if containsAny(createSchema["required"], "workspace_id") || !containsAny(createSchema["required"], "idempotency_key") {
		t.Fatalf("todo_create required fields = %#v", createSchema["required"])
	}
	createProps, _ := createSchema["properties"].(map[string]any)
	for _, derived := range []string{"workspace_id", "source_type", "source_id"} {
		if _, ok := createProps[derived]; ok {
			t.Fatalf("todo_create exposes server-derived field %s", derived)
		}
	}
	searchSchema := schemaMap(t, findTool(t, tools.Tools, "todo_search"))
	searchProps, _ := searchSchema["properties"].(map[string]any)
	if _, ok := searchProps["idempotency_key"]; ok {
		t.Fatalf("todo_search exposes idempotency_key: %#v", searchProps)
	}
	if _, ok := searchSchema["required"]; ok {
		t.Fatalf("todo_search exposes an empty or invalid required list: %#v", searchSchema["required"])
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
	if !templateURIs["flanker://todos"] || !templateURIs["flanker://todos/{todo_id}"] {
		t.Fatalf("resource templates = %+v", templateURIs)
	}

	result, _ := callTool(t, session, "todo_create", map[string]any{
		"title": "Created by MCP",
	})
	if !result.IsError || toolErrorCode(t, result) != "idempotency_key_required" {
		t.Fatalf("todo_create without key = %+v, error = %s", result, toolErrorCode(t, result))
	}
	createdArgs := map[string]any{
		"idempotency_key": "mcp-create-key-1",
		"title":           "Created by MCP",
		"tag_names":       []string{"MCP 自动标签"},
	}
	result, body := callTool(t, session, "todo_create", createdArgs)
	if result.IsError || result.StructuredContent == nil {
		t.Fatalf("todo_create result = %+v, body = %s", result, body)
	}
	var created todo.TodoDTO
	if err := json.Unmarshal(body, &created); err != nil {
		t.Fatalf("decode created Todo: %v, body = %s", err, body)
	}
	fullGrant, err := h.auth.ResolveAPIKey([]string{fullToken})
	if err != nil {
		t.Fatalf("resolve full grant: %v", err)
	}
	clientID := "mcp_client:Codex:" + fullGrant.Fingerprint()
	if created.CreatedByType != string(identity.ActorMCPClient) || created.CreatedByID != clientID {
		t.Fatalf("MCP created_by = %s/%s, want mcp_client/%s", created.CreatedByType, created.CreatedByID, clientID)
	}
	if created.SourceType != string(todo.SourceMCP) || created.SourceID == nil || *created.SourceID != clientID {
		t.Fatalf("MCP source = %s/%v, want mcp/%s", created.SourceType, created.SourceID, clientID)
	}
	if created.ID == "" || created.Revision != 1 || created.Title != "Created by MCP" ||
		len(created.Tags) != 1 || created.Tags[0].Name != "MCP 自动标签" {
		t.Fatalf("created Todo = %+v", created)
	}
	for _, field := range []string{"source_id", "source_type"} {
		result, body = callTool(t, session, "todo_create", map[string]any{
			"idempotency_key": "mcp-source-spoof-" + field,
			"title":           "Caller supplied source",
			field:             "claude",
		})
		if !result.IsError || toolErrorCode(t, result) != "invalid_request" ||
			!strings.Contains(string(body), `"field":"`+field+`"`) {
			t.Fatalf("todo_create accepted caller %s: result=%+v body=%s", field, result, body)
		}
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
		"idempotency_key": "mcp-create-key-1",
		"title":           "Different title",
	})
	if !result.IsError || toolErrorCode(t, result) != "idempotency_conflict" {
		t.Fatalf("todo_create reuse different body = %+v, body = %s", result, body)
	}

	result, body = callTool(t, session, "todo_read", map[string]any{
		"todo_id": created.ID,
	})
	if result.IsError {
		t.Fatalf("todo_read = %s", body)
	}
	var detail todo.TodoDetailDTO
	if err := json.Unmarshal(body, &detail); err != nil || detail.ID != created.ID {
		t.Fatalf("read detail = %+v, err = %v", detail, err)
	}

	result, body = callTool(t, session, "todo_search", map[string]any{
		"statuses": []string{"open"}, "limit": 10,
	})
	if result.IsError {
		t.Fatalf("todo_search = %s", body)
	}
	var page todo.TodoPageDTO
	if err := json.Unmarshal(body, &page); err != nil || len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("search page = %+v, err = %v", page, err)
	}

	result, body = callTool(t, session, "todo_list_tags", map[string]any{})
	if result.IsError {
		t.Fatalf("todo_list_tags = %s", body)
	}
	var tags todo.TagListDTO
	if err := json.Unmarshal(body, &tags); err != nil || tags.Items == nil {
		t.Fatalf("tags = %+v, err = %v", tags, err)
	}

	result, body = callTool(t, session, "todo_update", map[string]any{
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
		"todo_id":           created.ID,
		"expected_revision": 1,
		"title":             "Stale",
	})
	if !result.IsError || toolErrorCode(t, result) != "revision_conflict" || !strings.Contains(string(body), `"current_revision":2`) {
		t.Fatalf("stale update = %+v, body = %s", result, body)
	}

	result, body = callTool(t, session, "todo_complete", map[string]any{
		"todo_id": created.ID, "expected_revision": 2,
	})
	if result.IsError {
		t.Fatalf("todo_complete = %s", body)
	}
	var completed todo.TodoDTO
	if err := json.Unmarshal(body, &completed); err != nil || completed.Status != string(todo.StatusDone) || completed.Revision != 3 {
		t.Fatalf("completed Todo = %+v, err = %v", completed, err)
	}
	result, body = callTool(t, session, "todo_reopen", map[string]any{
		"todo_id": created.ID, "expected_revision": 3,
	})
	if result.IsError {
		t.Fatalf("todo_reopen = %s", body)
	}
	var reopened todo.TodoDTO
	if err := json.Unmarshal(body, &reopened); err != nil || reopened.Status != string(todo.StatusOpen) || reopened.Revision != 4 {
		t.Fatalf("reopened Todo = %+v, err = %v", reopened, err)
	}

	activityArgs := map[string]any{
		"todo_id":           created.ID,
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

	linkArgs := map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 5,
		"relation":          "related",
		"target_type":       "url",
		"target_id":         "https://example.com/docs?q=1",
		"label_snapshot":    "接口文档",
		"idempotency_key":   "mcp-link-key-1",
	}
	result, body = callTool(t, session, "todo_link", linkArgs)
	if result.IsError {
		t.Fatalf("todo_link = %s", body)
	}
	var linked todo.LinkResultDTO
	if err := json.Unmarshal(body, &linked); err != nil || linked.Todo.Revision != 6 {
		t.Fatalf("linked Todo = %+v, err = %v", linked, err)
	}
	if linked.Link.TargetType != "url" || linked.Link.TargetID != "https://example.com/docs?q=1" ||
		linked.Link.LabelSnapshot == nil || *linked.Link.LabelSnapshot != "接口文档" {
		t.Fatalf("linked website = %+v", linked.Link)
	}
	result, body = callTool(t, session, "todo_read", map[string]any{
		"todo_id": created.ID, "include_links": true,
	})
	if result.IsError {
		t.Fatalf("todo_read with links = %s", body)
	}
	var linkedDetail todo.TodoDetailDTO
	if err := json.Unmarshal(body, &linkedDetail); err != nil || linkedDetail.Links == nil ||
		len(*linkedDetail.Links) != 1 || (*linkedDetail.Links)[0].TargetID != "https://example.com/docs?q=1" {
		t.Fatalf("linked detail = %+v, err = %v", linkedDetail, err)
	}
	result, body = callTool(t, session, "todo_search", map[string]any{
		"statuses": []string{"open"}, "limit": 10,
	})
	if result.IsError {
		t.Fatalf("todo_search with links = %s", body)
	}
	var linkedPage todo.TodoPageDTO
	if err := json.Unmarshal(body, &linkedPage); err != nil || len(linkedPage.Items) != 1 ||
		linkedPage.Items[0].Links == nil || len(*linkedPage.Items[0].Links) != 1 ||
		(*linkedPage.Items[0].Links)[0].TargetID != "https://example.com/docs?q=1" {
		t.Fatalf("linked list page = %+v, err = %v", linkedPage, err)
	}
	result, body = callTool(t, session, "todo_unlink", map[string]any{
		"todo_id":           created.ID,
		"link_id":           linked.Link.ID,
		"expected_revision": 6,
	})
	if result.IsError {
		t.Fatalf("todo_unlink = %s", body)
	}
	var unlinked todo.UnlinkResultDTO
	if err := json.Unmarshal(body, &unlinked); err != nil || unlinked.Todo.Revision != 7 ||
		unlinked.RemovedLinkID != linked.Link.ID {
		t.Fatalf("unlinked Todo = %+v, err = %v", unlinked, err)
	}

	result, body = callTool(t, session, "todo_create_tag", map[string]any{"name": "MCP 追加标签"})
	if result.IsError {
		t.Fatalf("todo_create_tag = %s", body)
	}
	var createdTag todo.TagDTO
	if err := json.Unmarshal(body, &createdTag); err != nil || createdTag.Name != "MCP 追加标签" {
		t.Fatalf("created tag = %+v, err = %v", createdTag, err)
	}
	result, body = callTool(t, session, "todo_list_tags", map[string]any{})
	if result.IsError {
		t.Fatalf("todo_list_tags before reorder = %s", body)
	}
	var tagList todo.TagListDTO
	if err := json.Unmarshal(body, &tagList); err != nil || len(tagList.Items) != 2 || tagList.Revision < 1 {
		t.Fatalf("tag list before reorder = %+v, err = %v", tagList, err)
	}
	reorderedIDs := []string{tagList.Items[1].ID, tagList.Items[0].ID}
	result, body = callTool(t, session, "todo_reorder_tags", map[string]any{
		"tag_ids":           reorderedIDs,
		"expected_revision": tagList.Revision,
	})
	if result.IsError {
		t.Fatalf("todo_reorder_tags = %s", body)
	}
	var reordered todo.TagListDTO
	if err := json.Unmarshal(body, &reordered); err != nil || len(reordered.Items) != 2 ||
		reordered.Items[0].ID != reorderedIDs[0] || reordered.Revision != tagList.Revision+1 {
		t.Fatalf("reordered tags = %+v, err = %v", reordered, err)
	}

	result, body = callTool(t, session, "todo_replace_tags", map[string]any{
		"todo_id":           created.ID,
		"expected_revision": 7,
		"tag_ids":           []string{created.Tags[0].ID, createdTag.ID},
	})
	if result.IsError {
		t.Fatalf("todo_replace_tags = %s", body)
	}
	var tagged todo.TodoDTO
	if err := json.Unmarshal(body, &tagged); err != nil || tagged.Revision != 8 || len(tagged.Tags) != 2 {
		t.Fatalf("tagged Todo = %+v, err = %v", tagged, err)
	}
	result, body = callTool(t, session, "todo_rename_tag", map[string]any{
		"tag_id": createdTag.ID, "expected_revision": 1, "name": "MCP 重命名标签",
	})
	if result.IsError {
		t.Fatalf("todo_rename_tag = %s", body)
	}
	var renamedTag todo.TagDTO
	if err := json.Unmarshal(body, &renamedTag); err != nil || renamedTag.Name != "MCP 重命名标签" || renamedTag.Revision != 2 {
		t.Fatalf("renamed tag = %+v, err = %v", renamedTag, err)
	}
	result, body = callTool(t, session, "todo_merge_tags", map[string]any{
		"source_ids":       []string{created.Tags[0].ID},
		"source_revisions": map[string]any{created.Tags[0].ID: 1},
		"target_id":        createdTag.ID,
		"target_revision":  2,
	})
	if result.IsError {
		t.Fatalf("todo_merge_tags = %s", body)
	}
	var merged todo.MergeTagsDTO
	if err := json.Unmarshal(body, &merged); err != nil || merged.Target.ID != createdTag.ID ||
		len(merged.MergedSourceIDs) != 1 || len(merged.AffectedTodoIDs) != 1 {
		t.Fatalf("merged tags = %+v, err = %v", merged, err)
	}
	result, body = callTool(t, session, "todo_delete_tag", map[string]any{
		"tag_id": merged.Target.ID, "expected_revision": merged.Target.Revision,
	})
	if result.IsError {
		t.Fatalf("todo_delete_tag = %s", body)
	}
	var deletedTag todo.DeleteTagDTO
	if err := json.Unmarshal(body, &deletedTag); err != nil || !deletedTag.Deleted || deletedTag.TagID != merged.Target.ID {
		t.Fatalf("deleted tag = %+v, err = %v", deletedTag, err)
	}
	activityStatus, _, activityBody := h.request(http.MethodGet,
		"/flanker/api/v1/todos/"+created.ID+"/activities?limit=20",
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
		todo.CapabilityTodoCreateTag, todo.CapabilityTodoRenameTag, todo.CapabilityTodoReorderTags, todo.CapabilityTodoMergeTags,
		todo.CapabilityTodoDeleteTag, todo.CapabilityTodoReplaceTags,
		todo.CapabilityTodoLink, todo.CapabilityTodoUnlink,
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
		"scopes": []string{"todo.write"},
	})
	if !result.IsError || toolErrorCode(t, result) != "invalid_request" {
		t.Fatalf("client scope injection = %+v, body = %s", result, body)
	}
	result, body = callTool(t, session, "todo_search", map[string]any{
		"workspace_id": "01ARZ3NDEKTSV4RRFFQ69G5FAV",
	})
	if !result.IsError || toolErrorCode(t, result) != "invalid_request" {
		t.Fatalf("legacy workspace_id argument = %+v, body = %s", result, body)
	}

	collectionURI := "flanker://todos"
	itemURI := "flanker://todos/" + created.ID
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
		URI: "flanker://todos/not-a-todo-id",
	}); err == nil {
		t.Fatal("invalid resource URI succeeded")
	}

	limited, _ := h.connectMCP(limitedToken, "", nil)
	result, body = callTool(t, limited, "todo_search", map[string]any{})
	if result.IsError {
		t.Fatalf("limited todo_search = %s", body)
	}
	result, body = callTool(t, limited, "todo_create", map[string]any{
		"title": "Denied", "idempotency_key": "limited-create",
	})
	if !result.IsError || toolErrorCode(t, result) != "permission_denied" {
		t.Fatalf("limited todo_create = %+v, body = %s", result, body)
	}
	result, body = callTool(t, limited, "todo_list_tags", map[string]any{})
	if !result.IsError || toolErrorCode(t, result) != "permission_denied" {
		t.Fatalf("limited todo_list_tags = %+v, body = %s", result, body)
	}
	writeOnly, _ := h.connectMCP(writeOnlyToken, "", nil)
	for _, testCase := range []struct {
		tool string
		args map[string]any
	}{
		{"todo_complete", map[string]any{"todo_id": created.ID, "expected_revision": 5}},
		{"todo_reopen", map[string]any{"todo_id": created.ID, "expected_revision": 5}},
		{"todo_update", map[string]any{"todo_id": created.ID, "expected_revision": 5, "status": "done"}},
	} {
		result, body = callTool(t, writeOnly, testCase.tool, testCase.args)
		if !result.IsError || toolErrorCode(t, result) != gateway.CodePermissionDenied {
			t.Fatalf("%s without complete scope = %+v, body = %s", testCase.tool, result, body)
		}
	}
	systemOnly, _ := h.connectMCP(systemToken, "", nil)
	if _, err := systemOnly.ReadResource(ctx, &mcp.ReadResourceParams{URI: itemURI}); err == nil {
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
		"Access-Control-Request-Headers": "X-API-Key, Content-Type, Mcp-Protocol-Version",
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
	itemURI := "flanker://todos/" + item.ID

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
	status, _, body := h.request(http.MethodPatch, "/flanker/api/v1/todos/"+todoID, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": fmt.Sprintf(`"rev-%d"`, expectedRevision),
	}, map[string]any{"title": title})
	if status != http.StatusOK {
		h.t.Fatalf("patch Todo status = %d, body = %s", status, body)
	}
}

var toolNames = []string{
	"todo_search", "todo_read", "todo_create", "todo_update",
	"todo_complete", "todo_reopen", "todo_list_tags", "todo_reorder_tags", "todo_add_activity",
	"todo_create_tag", "todo_rename_tag", "todo_merge_tags", "todo_delete_tag",
	"todo_set_tag_color", "todo_list_status_labels", "todo_create_status_label",
	"todo_rename_status_label", "todo_archive_status_label",
	"todo_replace_tags", "todo_link", "todo_unlink",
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

func TestMCPClientIdentityWorksAcrossProtocolVersions(t *testing.T) {
	for _, version := range []string{"2026-07-28", "2025-11-25"} {
		t.Run(version, func(t *testing.T) {
			h := newTestHarness(t)
			session, _ := h.connectMCP(fullToken, version, nil)
			result, body := callTool(t, session, "todo_create", map[string]any{
				"idempotency_key": "mcp-identity-" + version,
				"title":           "Identify MCP client",
			})
			if result.IsError {
				t.Fatalf("todo_create = %s", body)
			}
			var created todo.TodoDTO
			if err := json.Unmarshal(body, &created); err != nil {
				t.Fatalf("decode created Todo: %v", err)
			}
			grant, err := h.auth.ResolveAPIKey([]string{fullToken})
			if err != nil {
				t.Fatalf("resolve full grant: %v", err)
			}
			want := "mcp_client:Codex:" + grant.Fingerprint()
			if created.CreatedByID != want || created.SourceID == nil || *created.SourceID != want {
				t.Fatalf("MCP identity = created_by:%s source:%v, want %s", created.CreatedByID, created.SourceID, want)
			}
		})
	}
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

func TestMCPTodoCreateRejectsUnrenderableValues(t *testing.T) {
	h := newTestHarness(t)
	session, _ := h.connectMCP(fullToken, "", nil)

	cases := []struct {
		name  string
		field string
		args  func() map[string]any
	}{
		{
			name:  "due timestamp out of calendar range",
			field: "due_at_ms",
			args: func() map[string]any {
				return map[string]any{"title": "Out of range due", "due_kind": "datetime", "due_at_ms": int64(1e18)}
			},
		},
		{
			name:  "reminder timestamp out of calendar range",
			field: "remind_at_ms",
			args: func() map[string]any {
				return map[string]any{"title": "Out of range reminder", "remind_at_ms": int64(1e18)}
			},
		},
		{
			name:  "due day out of calendar range",
			field: "due_day",
			args: func() map[string]any {
				return map[string]any{"title": "Out of range due day", "due_kind": "date", "due_day": int64(99999999)}
			},
		},
		{
			name:  "title with line break",
			field: "title",
			args: func() map[string]any {
				return map[string]any{"title": "first" + string(rune(10)) + "second"}
			},
		},
		{
			name:  "title with control character",
			field: "title",
			args: func() map[string]any {
				return map[string]any{"title": "bell" + string(rune(7))}
			},
		},
	}
	for index, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := tc.args()
			args["idempotency_key"] = fmt.Sprintf("mcp-invalid-value-%d", index)
			result, body := callTool(t, session, "todo_create", args)
			if !result.IsError || toolErrorCode(t, result) != "validation_failed" ||
				!strings.Contains(string(body), "\"field\":\""+tc.field+"\"") {
				t.Fatalf("todo_create accepted %s: result=%+v body=%s", tc.name, result, body)
			}
		})
	}
}
