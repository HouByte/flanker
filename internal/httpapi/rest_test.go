package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

func TestRESTAuthSessionAndCORS(t *testing.T) {
	h := newTestHarness(t)

	status, headers, body := h.request(http.MethodGet, "/flanker/api/v1/session", "", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("missing auth status = %d, body = %s", status, body)
	}
	if headers.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("problem Content-Type = %q", headers.Get("Content-Type"))
	}
	if headers.Get("WWW-Authenticate") != "" {
		t.Fatalf("WWW-Authenticate = %q", headers.Get("WWW-Authenticate"))
	}
	problem := decodeProblem(t, body)
	if problem["code"] != "unauthenticated" || problem["request_id"] == "" {
		t.Fatalf("problem = %#v", problem)
	}
	if bytes.Contains(body, []byte(fullToken)) {
		t.Fatalf("response leaked token: %s", body)
	}

	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/session?access_token="+fullToken, "", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("query token status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/session", "not-a-token", nil, nil)
	if status != http.StatusUnauthorized {
		t.Fatalf("invalid auth status = %d, body = %s", status, body)
	}

	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/session", limitedToken, nil, nil)
	if status != http.StatusForbidden {
		t.Fatalf("limited session status = %d, body = %s", status, body)
	}
	if decodeProblem(t, body)["code"] != "permission_denied" {
		t.Fatalf("limited session problem = %s", body)
	}

	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/session", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("session status = %d, body = %s", status, body)
	}
	var sessionData struct {
		Workspace struct {
			ID string `json:"id"`
		} `json:"workspace"`
		Scopes []string `json:"scopes"`
	}
	decodeDataEnvelope(t, body, &sessionData)
	if sessionData.Workspace.ID != h.workspaceID.String() || len(sessionData.Scopes) != 6 {
		t.Fatalf("session data = %+v", sessionData)
	}

	preflightHeaders := map[string]string{
		"Origin":                         "https://portal.example.test",
		"Access-Control-Request-Method":  "GET",
		"Access-Control-Request-Headers": "X-API-Key, Content-Type",
	}
	status, headers, body = h.request(http.MethodOptions, "/flanker/api/v1/session", "", preflightHeaders, nil)
	if status != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("preflight status = %d, body = %s", status, body)
	}
	if headers.Get("Access-Control-Allow-Origin") != "https://portal.example.test" {
		t.Fatalf("preflight allow origin = %q", headers.Get("Access-Control-Allow-Origin"))
	}
	if strings.Contains(headers.Get("Access-Control-Allow-Origin"), "*") || !strings.Contains(headers.Get("Vary"), "Origin") {
		t.Fatalf("preflight CORS headers = %v", headers)
	}
	if !strings.Contains(strings.ToLower(headers.Get("Access-Control-Allow-Headers")), "x-api-key") {
		t.Fatalf("preflight allowed headers = %q", headers.Get("Access-Control-Allow-Headers"))
	}

	disallowed := map[string]string{"Origin": "https://evil.example.test"}
	status, headers, body = h.request(http.MethodGet, "/flanker/api/v1/session", fullToken, disallowed, nil)
	if status != http.StatusForbidden || headers.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("disallowed origin status = %d, headers = %v, body = %s", status, headers, body)
	}
	if decodeProblem(t, body)["code"] != "origin_forbidden" {
		t.Fatalf("disallowed origin problem = %s", body)
	}

	allowed := map[string]string{"Origin": "https://portal.example.test"}
	status, headers, _ = h.request(http.MethodGet, "/flanker/api/v1/session", fullToken, allowed, nil)
	if status != http.StatusOK || headers.Get("Access-Control-Allow-Origin") != "https://portal.example.test" {
		t.Fatalf("allowed origin status = %d, headers = %v", status, headers)
	}

	status, _, body = h.request(http.MethodGet, "/todos", fullToken, nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("root route status = %d, body = %s", status, body)
	}
}

func TestRESTTodoLifecycleConcurrencyAndValidation(t *testing.T) {
	h := newTestHarness(t)
	workspaceBase := "/flanker/api/v1/workspaces/" + h.workspaceID.String()
	workspacePath := workspaceBase + "/todos"
	jsonHeaders := map[string]string{"Content-Type": "application/json; charset=utf-8"}

	oversized := `{"title":"` + strings.Repeat("a", 5000) + `"}`
	status, _, body := h.request(http.MethodPost, workspacePath, fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "oversized",
	}, oversized)
	if status != http.StatusRequestEntityTooLarge || decodeProblem(t, body)["code"] != "request_too_large" {
		t.Fatalf("oversized body status = %d, body = %s", status, body)
	}

	status, _, body = h.request(http.MethodPost, workspacePath, fullToken, jsonHeaders, map[string]any{"title": "Missing key"})
	if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "idempotency_key_required" {
		t.Fatalf("missing idempotency status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodPost, workspacePath, limitedToken, jsonHeaders, map[string]any{"title": "Denied"})
	if status != http.StatusForbidden || decodeProblem(t, body)["code"] != "permission_denied" {
		t.Fatalf("limited create status = %d, body = %s", status, body)
	}

	createHeaders := map[string]string{
		"Content-Type":    "application/json; charset=utf-8",
		"Idempotency-Key": "todo-create-key-1",
	}
	status, headers, body := h.request(http.MethodPost, workspacePath, fullToken, createHeaders, map[string]any{"title": "First Todo", "note": "initial"})
	if status != http.StatusCreated {
		t.Fatalf("create status = %d, body = %s", status, body)
	}
	if headers.Get("ETag") != `"rev-1"` || !strings.HasPrefix(headers.Get("Location"), workspaceBase+"/todos/") {
		t.Fatalf("create headers = %v", headers)
	}
	var created todo.TodoDTO
	decodeDataEnvelope(t, body, &created)
	if created.ID == "" || created.Title != "First Todo" || created.Revision != 1 || created.Status != string(todo.StatusOpen) {
		t.Fatalf("created Todo = %+v", created)
	}
	firstBody := append([]byte(nil), body...)
	status, headers, body = h.request(http.MethodPost, workspacePath, fullToken, createHeaders, map[string]any{"title": "First Todo", "note": "initial"})
	if status != http.StatusCreated || headers.Get("ETag") != `"rev-1"` {
		t.Fatalf("idempotent replay status = %d, headers = %v, body = %s", status, headers, body)
	}
	var replayed todo.TodoDTO
	decodeDataEnvelope(t, body, &replayed)
	if replayed.ID != created.ID || replayed.Revision != created.Revision {
		t.Fatalf("replayed Todo = %+v, original = %+v", replayed, created)
	}
	if !bytes.Contains(firstBody, []byte(created.ID)) {
		t.Fatalf("first body missing created ID")
	}

	status, _, body = h.request(http.MethodPost, workspacePath, fullToken, createHeaders, map[string]any{"title": "Different title"})
	if status != http.StatusConflict || decodeProblem(t, body)["code"] != "idempotency_conflict" {
		t.Fatalf("idempotency conflict status = %d, body = %s", status, body)
	}

	time.Sleep(2 * time.Millisecond)
	secondHeaders := map[string]string{"Content-Type": "application/json", "Idempotency-Key": "todo-create-key-2"}
	status, _, body = h.request(http.MethodPost, workspacePath, fullToken, secondHeaders, map[string]any{"title": "Second Todo"})
	if status != http.StatusCreated {
		t.Fatalf("second create status = %d, body = %s", status, body)
	}
	var second todo.TodoDTO
	decodeDataEnvelope(t, body, &second)

	status, _, body = h.request(http.MethodGet, workspacePath+"?status=open&limit=1", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", status, body)
	}
	var page todo.TodoPageDTO
	decodeDataEnvelope(t, body, &page)
	if len(page.Items) != 1 || !page.HasMore || page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	status, _, body = h.request(http.MethodGet, workspacePath+"?status=open&limit=1&cursor="+*page.NextCursor, fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("second page status = %d, body = %s", status, body)
	}
	var page2 todo.TodoPageDTO
	decodeDataEnvelope(t, body, &page2)
	if len(page2.Items) != 1 || page2.Items[0].ID == page.Items[0].ID {
		t.Fatalf("second page = %+v", page2)
	}

	status, _, body = h.request(http.MethodGet, workspacePath+"?statuses=open", fullToken, nil, nil)
	if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_query" {
		t.Fatalf("unknown query status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodGet, workspacePath+"?limit=1&limit=2", fullToken, nil, nil)
	if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_query" {
		t.Fatalf("repeated scalar query status = %d, body = %s", status, body)
	}
	for _, query := range []string{"limit=0", "limit=-1", "limit=201", "limit="} {
		status, _, body = h.request(http.MethodGet, workspacePath+"?"+query, fullToken, nil, nil)
		if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_query" {
			t.Fatalf("invalid explicit query %q status = %d, body = %s", query, status, body)
		}
	}
	status, _, body = h.request(http.MethodGet, workspacePath+"?limit=200", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("maximum limit status = %d, body = %s", status, body)
	}

	itemPath := workspaceBase + "/todos/" + created.ID
	for _, shortCase := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/flanker/api/v1/todos"},
		{http.MethodGet, "/flanker/api/v1/todos/" + created.ID},
		{http.MethodGet, "/flanker/api/v1/todos/" + created.ID + "/tags"},
		{http.MethodGet, "/flanker/api/v1/todos/" + created.ID + "/links"},
		{http.MethodGet, "/flanker/api/v1/todos/" + created.ID + "/activities"},
		{http.MethodPost, "/flanker/api/v1/todos/" + created.ID + "/reopen"},
		{http.MethodGet, "/flanker/api/v1/tags"},
		{http.MethodPatch, "/flanker/api/v1/tags/" + created.ID},
		{http.MethodPost, "/flanker/api/v1/tag-merges"},
	} {
		status, _, body = h.request(shortCase.method, shortCase.path, fullToken, jsonHeaders, map[string]any{})
		if status != http.StatusNotFound {
			t.Fatalf("short non-workspace path %s %s status = %d, body = %s", shortCase.method, shortCase.path, status, body)
		}
	}
	status, headers, body = h.request(http.MethodGet, itemPath, fullToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-1"` {
		t.Fatalf("get status = %d, headers = %v, body = %s", status, headers, body)
	}
	unknownID, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate unknown ID: %v", err)
	}
	status, _, body = h.request(http.MethodGet, workspaceBase+"/todos/"+unknownID.String(), fullToken, nil, nil)
	if status != http.StatusNotFound || decodeProblem(t, body)["code"] != "not_found" {
		t.Fatalf("missing Todo status = %d, body = %s", status, body)
	}
	otherWorkspace, err := platform.NewULIDGenerator().NewID()
	if err != nil {
		t.Fatalf("generate workspace ID: %v", err)
	}
	status, _, body = h.request(http.MethodGet, "/flanker/api/v1/workspaces/"+otherWorkspace.String()+"/todos", fullToken, nil, nil)
	if status != http.StatusNotFound || decodeProblem(t, body)["code"] != "workspace_not_found" {
		t.Fatalf("cross-workspace status = %d, body = %s", status, body)
	}

	status, _, body = h.request(http.MethodPatch, itemPath, fullToken, jsonHeaders, map[string]any{"title": "No precondition"})
	if status != http.StatusPreconditionRequired || decodeProblem(t, body)["code"] != "precondition_required" {
		t.Fatalf("missing If-Match status = %d, body = %s", status, body)
	}
	for _, invalidIfMatch := range []string{
		`W/"rev-1"`, `"rev-01"`, `"rev-+1"`, `"rev-0"`, `"rev--1"`, `"rev-1 "`, `"rev- 1"`,
		`*`, `"rev-1", "rev-2"`,
	} {
		headers := map[string]string{"Content-Type": "application/json", "If-Match": invalidIfMatch}
		status, _, body = h.request(http.MethodPatch, itemPath, fullToken, headers, map[string]any{"title": "Invalid precondition"})
		if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_precondition" {
			t.Fatalf("invalid If-Match %q status = %d, body = %s", invalidIfMatch, status, body)
		}
	}
	staleHeaders := map[string]string{"Content-Type": "application/json", "If-Match": `"rev-99"`}
	status, _, body = h.request(http.MethodPatch, itemPath, fullToken, staleHeaders, map[string]any{"title": "Stale"})
	if status != http.StatusPreconditionFailed {
		t.Fatalf("stale revision status = %d, body = %s", status, body)
	}
	staleProblem := decodeProblem(t, body)
	if staleProblem["code"] != "revision_conflict" || staleProblem["current_revision"] != float64(1) {
		t.Fatalf("stale problem = %s", body)
	}
	wrongTypeHeaders := map[string]string{"Content-Type": "text/plain", "If-Match": `"rev-1"`}
	status, _, body = h.request(http.MethodPatch, itemPath, fullToken, wrongTypeHeaders, map[string]any{"title": "Wrong type"})
	if status != http.StatusUnsupportedMediaType {
		t.Fatalf("wrong Content-Type status = %d, body = %s", status, body)
	}
	unknownHeaders := map[string]string{"Content-Type": "application/json", "If-Match": `"rev-1"`}
	status, _, body = h.request(http.MethodPatch, itemPath, fullToken, unknownHeaders, map[string]any{"bogus": true})
	if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_request" {
		t.Fatalf("unknown body field status = %d, body = %s", status, body)
	}
	updateHeaders := map[string]string{"Content-Type": "application/json", "If-Match": `"rev-1"`, "Idempotency-Key": "todo-update-key-1"}
	status, headers, body = h.request(http.MethodPatch, itemPath, fullToken, updateHeaders, map[string]any{"title": "Updated"})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-2"` {
		t.Fatalf("update status = %d, headers = %v, body = %s", status, headers, body)
	}
	var updated todo.TodoDTO
	decodeDataEnvelope(t, body, &updated)
	if updated.Title != "Updated" || updated.Revision != 2 {
		t.Fatalf("updated Todo = %+v", updated)
	}

	status, _, body = h.request(http.MethodPatch, itemPath, fullToken, staleHeaders, map[string]any{"title": "Still stale"})
	if status != http.StatusPreconditionFailed {
		t.Fatalf("second stale status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodDelete, itemPath, fullToken, nil, nil)
	if status != http.StatusPreconditionRequired {
		t.Fatalf("delete without If-Match status = %d, body = %s", status, body)
	}
	deleteHeaders := map[string]string{"If-Match": `"rev-2"`}
	status, headers, body = h.request(http.MethodDelete, itemPath, fullToken, deleteHeaders, nil)
	if status != http.StatusNoContent || len(body) != 0 || headers.Get("ETag") != `"rev-3"` {
		t.Fatalf("delete status = %d, headers = %v, body = %s", status, headers, body)
	}
	status, _, _ = h.request(http.MethodGet, itemPath, fullToken, nil, nil)
	if status != http.StatusNotFound {
		t.Fatalf("get after delete status = %d", status)
	}
	_ = second
}

func TestRESTTagsActivitiesAndReopen(t *testing.T) {
	h := newTestHarness(t)
	workspaceBase := "/flanker/api/v1/workspaces/" + h.workspaceID.String()
	for _, query := range []string{"limit=0", "limit=201"} {
		status, _, body := h.request(http.MethodGet, workspaceBase+"/tags?"+query, fullToken, nil, nil)
		if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_query" {
			t.Fatalf("invalid tag limit %q status = %d, body = %s", query, status, body)
		}
	}

	status, headers, body := h.request(http.MethodPost, workspaceBase+"/tags", fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "tag-create-1",
	}, map[string]any{"name": "Alpha"})
	if status != http.StatusCreated || headers.Get("ETag") != `"rev-1"` {
		t.Fatalf("create tag status = %d, headers = %v, body = %s", status, headers, body)
	}
	var alpha todo.TagDTO
	decodeDataEnvelope(t, body, &alpha)
	if !strings.HasPrefix(headers.Get("Location"), workspaceBase+"/tags/") {
		t.Fatalf("tag Location = %q", headers.Get("Location"))
	}
	status, _, body = h.request(http.MethodPost, workspaceBase+"/tags", fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "tag-create-2",
	}, map[string]any{"name": "Beta"})
	if status != http.StatusCreated {
		t.Fatalf("create beta tag status = %d, body = %s", status, body)
	}
	var beta todo.TagDTO
	decodeDataEnvelope(t, body, &beta)

	status, _, body = h.request(http.MethodPost, workspaceBase+"/tags", fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "tag-create-too-long",
	}, map[string]any{"name": strings.Repeat("x", 25)})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("overlong tag status = %d, body = %s", status, body)
	}

	status, headers, body = h.request(http.MethodGet, workspaceBase+"/tags?limit=200", fullToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-3"` {
		t.Fatalf("list tags before reorder status = %d, headers = %v, body = %s", status, headers, body)
	}
	var allTags todo.TagListDTO
	decodeDataEnvelope(t, body, &allTags)
	if allTags.Revision != 3 || len(allTags.Items) != 2 {
		t.Fatalf("tag list before reorder = %+v", allTags)
	}
	reorderHeaders := map[string]string{
		"Content-Type": "application/json", "If-Match": headers.Get("ETag"), "Idempotency-Key": "tags-reorder-1",
	}
	status, headers, body = h.request(http.MethodPut, workspaceBase+"/tags/order", fullToken, reorderHeaders, map[string]any{
		"tag_ids": []string{beta.ID, alpha.ID},
	})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-4"` {
		t.Fatalf("reorder tags status = %d, headers = %v, body = %s", status, headers, body)
	}
	var reordered todo.TagListDTO
	decodeDataEnvelope(t, body, &reordered)
	if reordered.Revision != 4 || len(reordered.Items) != 2 || reordered.Items[0].ID != beta.ID || reordered.Items[1].ID != alpha.ID {
		t.Fatalf("reordered tags = %+v", reordered)
	}
	status, _, body = h.request(http.MethodPut, workspaceBase+"/tags/order", fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-3"`, "Idempotency-Key": "tags-reorder-2",
	}, map[string]any{
		"tag_ids": []string{alpha.ID, beta.ID},
	})
	if status != http.StatusPreconditionFailed {
		t.Fatalf("stale reorder tags status = %d, body = %s", status, body)
	}

	status, _, body = h.request(http.MethodGet, workspaceBase+"/tags?q=alp&limit=10", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list tags status = %d, body = %s", status, body)
	}
	var tagList todo.TagListDTO
	decodeDataEnvelope(t, body, &tagList)
	if len(tagList.Items) != 1 || tagList.Items[0].ID != alpha.ID {
		t.Fatalf("tag list = %+v", tagList)
	}

	status, _, body = h.request(http.MethodPost, workspaceBase+"/todos", fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "todo-for-tags",
	}, map[string]any{"title": "Tagged Todo"})
	if status != http.StatusCreated {
		t.Fatalf("create tagged Todo status = %d, body = %s", status, body)
	}
	var item todo.TodoDTO
	decodeDataEnvelope(t, body, &item)
	itemPath := workspaceBase + "/todos/" + item.ID
	for _, query := range []string{"limit=0", "limit=201"} {
		status, _, body := h.request(http.MethodGet, itemPath+"/activities?"+query, fullToken, nil, nil)
		if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "invalid_query" {
			t.Fatalf("invalid activity limit %q status = %d, body = %s", query, status, body)
		}
	}

	putHeaders := map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`, "Idempotency-Key": "replace-tags-1",
	}
	status, headers, body = h.request(http.MethodPut, itemPath+"/tags", fullToken, putHeaders, map[string]any{"tag_ids": []string{alpha.ID}})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-2"` {
		t.Fatalf("replace tags status = %d, headers = %v, body = %s", status, headers, body)
	}
	status, headers, body = h.request(http.MethodGet, itemPath+"/tags", fullToken, nil, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-2"` {
		t.Fatalf("get Todo tags status = %d, headers = %v, body = %s", status, headers, body)
	}
	decodeDataEnvelope(t, body, &tagList)
	if len(tagList.Items) != 1 || tagList.Items[0].ID != alpha.ID {
		t.Fatalf("Todo tags = %+v", tagList)
	}
	status, headers, body = h.request(http.MethodDelete, itemPath+"/tags/"+alpha.ID, fullToken, map[string]string{"If-Match": `"rev-2"`}, nil)
	if status != http.StatusNoContent || headers.Get("ETag") != `"rev-3"` || len(body) != 0 {
		t.Fatalf("remove Todo tag status = %d, headers = %v, body = %s", status, headers, body)
	}
	status, _, body = h.request(http.MethodGet, itemPath+"/tags", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("get tags after remove status = %d, body = %s", status, body)
	}
	decodeDataEnvelope(t, body, &tagList)
	if len(tagList.Items) != 0 {
		t.Fatalf("tags after remove = %+v", tagList)
	}
	status, headers, _ = h.request(http.MethodDelete, itemPath+"/tags/"+alpha.ID, fullToken, map[string]string{"If-Match": `"rev-3"`}, nil)
	if status != http.StatusNoContent || headers.Get("ETag") != `"rev-3"` {
		t.Fatalf("repeat remove status = %d, headers = %v", status, headers)
	}

	status, _, body = h.request(http.MethodPatch, workspaceBase+"/tags/"+alpha.ID, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-1"`,
	}, map[string]any{"name": "Renamed"})
	if status != http.StatusOK {
		t.Fatalf("rename tag status = %d, body = %s", status, body)
	}
	var renamed todo.TagDTO
	decodeDataEnvelope(t, body, &renamed)
	if renamed.Name != "Renamed" || renamed.Revision != 2 {
		t.Fatalf("renamed tag = %+v", renamed)
	}

	status, _, body = h.request(http.MethodPost, workspaceBase+"/tag-merges", fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "merge-tags-1",
	}, map[string]any{
		"source_ids":       []string{beta.ID},
		"source_revisions": map[string]int64{beta.ID: 1},
		"target_name":      "Merged",
	})
	if status != http.StatusOK {
		t.Fatalf("merge tags status = %d, body = %s", status, body)
	}
	var merged todo.MergeTagsDTO
	decodeDataEnvelope(t, body, &merged)
	if merged.Target.Name != "Merged" || len(merged.MergedSourceIDs) != 1 || merged.MergedSourceIDs[0] != beta.ID {
		t.Fatalf("merge result = %+v", merged)
	}

	status, _, body = h.request(http.MethodPost, itemPath+"/activities", fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-3"`,
	}, map[string]any{"body": "missing key"})
	if status != http.StatusBadRequest || decodeProblem(t, body)["code"] != "idempotency_key_required" {
		t.Fatalf("activity without key status = %d, body = %s", status, body)
	}
	activityHeaders := map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-3"`, "Idempotency-Key": "activity-1",
	}
	status, headers, body = h.request(http.MethodPost, itemPath+"/activities", fullToken, activityHeaders, map[string]any{"body": "hello"})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-4"` {
		t.Fatalf("add activity status = %d, headers = %v, body = %s", status, headers, body)
	}
	status, headers, body = h.request(http.MethodPost, itemPath+"/activities", fullToken, activityHeaders, map[string]any{"body": "hello"})
	if status != http.StatusOK || headers.Get("ETag") != `"rev-4"` {
		t.Fatalf("replay activity status = %d, headers = %v, body = %s", status, headers, body)
	}
	status, _, body = h.request(http.MethodGet, itemPath+"/activities?limit=10", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list activities status = %d, body = %s", status, body)
	}
	var activities todo.TodoActivityListDTO
	decodeDataEnvelope(t, body, &activities)
	foundActivity := false
	for _, activity := range activities.Items {
		if activity.Body != nil && *activity.Body == "hello" {
			foundActivity = true
		}
	}
	if !foundActivity {
		t.Fatalf("activities = %+v", activities)
	}
	status, _, body = h.request(http.MethodGet, itemPath+"/links", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list links status = %d, body = %s", status, body)
	}
	var links todo.LinkListDTO
	decodeDataEnvelope(t, body, &links)
	if links.Items == nil || len(links.Items) != 0 {
		t.Fatalf("links = %+v", links)
	}

	status, _, body = h.request(http.MethodPatch, itemPath, fullToken, map[string]string{
		"Content-Type": "application/json", "If-Match": `"rev-4"`,
	}, map[string]any{"status": "done"})
	if status != http.StatusOK {
		t.Fatalf("complete via patch status = %d, body = %s", status, body)
	}
	var completed todo.TodoDTO
	decodeDataEnvelope(t, body, &completed)
	if completed.Revision != 5 || completed.Status != string(todo.StatusDone) {
		t.Fatalf("completed Todo = %+v", completed)
	}
	reopenPath := itemPath + "/reopen"
	status, _, body = h.request(http.MethodPost, reopenPath, fullToken, nil, nil)
	if status != http.StatusPreconditionRequired {
		t.Fatalf("reopen without If-Match status = %d, body = %s", status, body)
	}
	status, headers, body = h.request(http.MethodPost, reopenPath, fullToken, map[string]string{"If-Match": `"rev-5"`}, nil)
	if status != http.StatusOK || headers.Get("ETag") != `"rev-6"` {
		t.Fatalf("reopen status = %d, headers = %v, body = %s", status, headers, body)
	}
	var reopened todo.TodoDTO
	decodeDataEnvelope(t, body, &reopened)
	if reopened.Status != string(todo.StatusOpen) || reopened.Revision != 6 {
		t.Fatalf("reopened Todo = %+v", reopened)
	}

	status, _, body = h.request(http.MethodDelete, workspaceBase+"/tags/"+alpha.ID, fullToken, map[string]string{"If-Match": `"rev-2"`}, nil)
	if status != http.StatusNoContent || len(body) != 0 {
		t.Fatalf("delete tag status = %d, body = %s", status, body)
	}
}

func TestRESTCreateStrictNullabilityAndWailsCompatibility(t *testing.T) {
	h := newTestHarness(t)
	workspaceBase := "/flanker/api/v1/workspaces/" + h.workspaceID.String()
	nonNullable := []string{
		"title", "status", "priority", "due_kind", "due_day", "due_at_ms",
		"remind_at_ms", "owner_user_id", "tag_names", "source_type", "source_id",
	}
	for index, field := range nonNullable {
		body := map[string]any{"title": "Null check"}
		if field == "title" {
			body["title"] = nil
		} else {
			body[field] = nil
		}
		headers := map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": fmt.Sprintf("null-field-%d", index),
		}
		status, _, responseBody := h.request(http.MethodPost, workspaceBase+"/todos", fullToken, headers, body)
		if status != http.StatusUnprocessableEntity {
			t.Fatalf("null %s status = %d, body = %s", field, status, responseBody)
		}
		problem := decodeProblem(t, responseBody)
		problemField, _ := firstProblemError(problem)
		if problem["code"] != gateway.CodeValidationFailed || problemField != field {
			t.Fatalf("null %s problem = %s, field = %q", field, responseBody, problemField)
		}

		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal Wails null %s: %v", field, err)
		}
		response := invokeCoreEnvelope(t, h, gateway.Request{
			RequestID: fmt.Sprintf("req_null_%d", index), WorkspaceID: h.workspaceID.String(),
			Capability: todo.CapabilityTodoCreate, Input: encoded,
			IdempotencyKey: fmt.Sprintf("wails-null-field-%d", index),
		})
		if response.Error == nil || response.Error.Code != gateway.CodeValidationFailed || response.Error.Field != field {
			t.Fatalf("Wails null %s error = %+v", field, response.Error)
		}
	}

	status, _, responseBody := h.request(http.MethodPost, workspaceBase+"/todos", fullToken, map[string]string{
		"Content-Type": "application/json", "Idempotency-Key": "nullable-create",
	}, map[string]any{
		"title": "Nullable fields", "note": nil, "next_action": nil,
		"acceptance_criteria": nil, "status_reason": nil,
	})
	if status != http.StatusCreated {
		t.Fatalf("nullable create status = %d, body = %s", status, responseBody)
	}
	var nullable todo.TodoDTO
	decodeDataEnvelope(t, responseBody, &nullable)
	if nullable.Title != "Nullable fields" || nullable.Note != nil || nullable.StatusReason != nil {
		t.Fatalf("nullable Todo = %+v", nullable)
	}

	wailsExisting := invokeCoreEnvelope(t, h, gateway.Request{
		RequestID: "req_wails_existing_create", WorkspaceID: h.workspaceID.String(),
		Capability: todo.CapabilityTodoCreate, Input: json.RawMessage(`{"title":"Wails existing path"}`),
		IdempotencyKey: "wails-existing-create",
	})
	if wailsExisting.Error != nil {
		t.Fatalf("Wails title-only create error = %+v", wailsExisting.Error)
	}
	wailsUnknown := invokeCoreEnvelope(t, h, gateway.Request{
		RequestID: "req_wails_unknown_field", WorkspaceID: h.workspaceID.String(),
		Capability: todo.CapabilityTodoCreate, Input: json.RawMessage(`{"title":"Unknown field","bogus":true}`),
		IdempotencyKey: "wails-unknown-create",
	})
	if wailsUnknown.Error == nil || wailsUnknown.Error.Code != gateway.CodeValidationFailed || wailsUnknown.Error.Field != "bogus" {
		t.Fatalf("Wails unknown field error = %+v", wailsUnknown.Error)
	}
}

func firstProblemError(problem map[string]any) (string, string) {
	items, _ := problem["errors"].([]any)
	if len(items) == 0 {
		return "", ""
	}
	first, _ := items[0].(map[string]any)
	field, _ := first["field"].(string)
	code, _ := first["code"].(string)
	return field, code
}

func TestRESTTagCategoriesColorAndCustomStatusLabels(t *testing.T) {
	h := newTestHarness(t)
	base := "/flanker/api/v1/workspaces/" + h.workspaceID.String()

	status, _, body := h.request(http.MethodPost, base+"/todo-statuses", fullToken,
		map[string]string{"Content-Type": "application/json; charset=utf-8"}, map[string]any{
			"name": "等外部确认", "bucket": "waiting",
		})
	if status != http.StatusCreated {
		t.Fatalf("create status label status = %d, body = %s", status, body)
	}
	var createdLabel todo.StatusLabelDTO
	decodeDataEnvelope(t, body, &createdLabel)
	if createdLabel.ID == "" || createdLabel.Bucket != "waiting" || createdLabel.Revision != 1 {
		t.Fatalf("created status label = %+v", createdLabel)
	}
	status, _, body = h.request(http.MethodGet, base+"/todo-statuses", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list status labels status = %d, body = %s", status, body)
	}
	var labels todo.StatusLabelListDTO
	decodeDataEnvelope(t, body, &labels)
	if len(labels.Items) != 1 || labels.Items[0].Name != "等外部确认" {
		t.Fatalf("status labels = %+v", labels.Items)
	}
	status, _, body = h.request(http.MethodPatch, base+"/todo-statuses/"+createdLabel.ID, fullToken,
		map[string]string{"Content-Type": "application/json; charset=utf-8", "If-Match": `"rev-1"`}, map[string]any{"name": "等管理员确认"})
	if status != http.StatusOK {
		t.Fatalf("rename status label status = %d, body = %s", status, body)
	}
	var renamedLabel todo.StatusLabelDTO
	decodeDataEnvelope(t, body, &renamedLabel)
	if renamedLabel.Name != "等管理员确认" || renamedLabel.Revision != 2 {
		t.Fatalf("renamed status label = %+v", renamedLabel)
	}
	status, _, body = h.request(http.MethodDelete, base+"/todo-statuses/"+createdLabel.ID, fullToken,
		map[string]string{"If-Match": `"rev-2"`}, nil)
	if status != http.StatusNoContent {
		t.Fatalf("archive status label status = %d, body = %s", status, body)
	}

	status, _, body = h.request(http.MethodPost, base+"/tags", fullToken,
		map[string]string{"Content-Type": "application/json; charset=utf-8"}, map[string]any{"name": "里程碑::v48"})
	if status != http.StatusCreated {
		t.Fatalf("create category tag status = %d, body = %s", status, body)
	}
	var tag48 todo.TagDTO
	decodeDataEnvelope(t, body, &tag48)
	if tag48.Category == nil || *tag48.Category != "里程碑" || tag48.Value != "v48" || tag48.Color == "" {
		t.Fatalf("created category tag = %+v", tag48)
	}
	status, _, body = h.request(http.MethodPost, base+"/tags", fullToken,
		map[string]string{"Content-Type": "application/json; charset=utf-8"}, map[string]any{"name": "里程碑::v49"})
	if status != http.StatusCreated {
		t.Fatalf("create sibling tag status = %d, body = %s", status, body)
	}
	var tag49 todo.TagDTO
	decodeDataEnvelope(t, body, &tag49)
	if tag49.Color != tag48.Color {
		t.Fatalf("sibling colors = v48:%s v49:%s", tag48.Color, tag49.Color)
	}
	status, _, body = h.request(http.MethodPatch, base+"/tags/"+tag48.ID+"/color", fullToken,
		map[string]string{"Content-Type": "application/json; charset=utf-8", "If-Match": `"rev-1"`}, map[string]any{"color": "#B85C75"})
	if status != http.StatusOK {
		t.Fatalf("set tag color status = %d, body = %s", status, body)
	}
	status, _, body = h.request(http.MethodGet, base+"/tags?limit=200", fullToken, nil, nil)
	if status != http.StatusOK {
		t.Fatalf("list tags status = %d, body = %s", status, body)
	}
	var tags todo.TagListDTO
	decodeDataEnvelope(t, body, &tags)
	colors := map[string]string{}
	for _, tag := range tags.Items {
		colors[tag.Name] = tag.Color
	}
	if colors["里程碑::v48"] != "#B85C75" || colors["里程碑::v49"] != "#B85C75" {
		t.Fatalf("category colors after update = %+v", colors)
	}
}
