package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

var (
	emptyFields = fieldSet()

	createTodoFields = fieldSet(
		"title", "note", "next_action", "acceptance_criteria", "status", "status_label_id", "status_reason",
		"priority", "due_kind", "due_day", "due_at_ms", "remind_at_ms", "owner_user_id",
		"tag_names", "source_type", "source_id",
	)

	updateTodoFields = fieldSet(
		"title", "note", "next_action", "acceptance_criteria", "status", "status_label_id", "status_reason",
		"priority", "due_kind", "due_day", "due_at_ms", "remind_at_ms", "owner_user_id",
	)

	replaceTagFields        = fieldSet("tag_ids")
	activityFields          = fieldSet("body")
	createTagFields         = fieldSet("name")
	reorderTagsFields       = fieldSet("tag_ids")
	renameTagFields         = fieldSet("name")
	setTagColorFields       = fieldSet("color")
	mergeTagsFields         = fieldSet("source_ids", "source_revisions", "target_id", "target_revision", "target_name")
	createStatusLabelFields = fieldSet("name", "bucket")
	renameStatusLabelFields = fieldSet("name")

	listTodoQueryRules = map[string]queryRule{
		"status":           {kind: queryString, repeated: true},
		"owner_user_id":    {kind: queryString},
		"owner_unassigned": {kind: queryBoolean},
		"source_type":      {kind: queryString, repeated: true},
		"source_id":        {kind: queryString},
		"due_kind":         {kind: queryString},
		"due_day_from":     {kind: queryInteger},
		"due_day_to":       {kind: queryInteger},
		"due_at_from_ms":   {kind: queryInteger},
		"due_at_to_ms":     {kind: queryInteger},
		"tags_all":         {kind: queryString, repeated: true},
		"tags_any":         {kind: queryString, repeated: true},
		"tags_none":        {kind: queryString, repeated: true},
		"q":                {kind: queryString},
		"sort":             {kind: queryString},
		"limit":            {kind: queryInteger, bounded: true, min: 1, max: 200},
		"cursor":           {kind: queryString},
	}

	listTagQueryRules = map[string]queryRule{
		"q":     {kind: queryString},
		"limit": {kind: queryInteger, bounded: true, min: 1, max: 200},
	}

	listActivityQueryRules = map[string]queryRule{
		"limit": {kind: queryInteger, bounded: true, min: 1, max: 200},
	}
)

func fieldSet(values ...string) map[string]struct{} {
	result := make(map[string]struct{}, len(values))
	for _, value := range values {
		result[value] = struct{}{}
	}
	return result
}

func (s *Server) handleSession(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, "", "session.get", json.RawMessage(`{}`), "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleListTodos(route routeContext) {
	query, err := parseQuery(route.req, listTodoQueryRules)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input := make(map[string]any, len(query))
	for key, value := range query {
		switch key {
		case "status":
			input["statuses"] = value
		case "source_type":
			input["source_types"] = value
		default:
			input[key] = value
		}
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoList, encoded, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleCreateTodo(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, createTodoFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, nil)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoCreate, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	id, ok := responseID(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	revision, ok := responseRevision(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("Location", apiPrefix+"/workspaces/"+route.workspace.String()+"/todos/"+id)
	route.resp.Header().Set("ETag", etagForRevision(revision))
	writeJSON(route.resp, http.StatusCreated, route.requestID, response.Data)
}

func (s *Server) handleGetTodo(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{"todo_id": route.todoID.String()})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoGet, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handlePatchTodo(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, updateTodoFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"todo_id":           route.todoID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoUpdate, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleDeleteTodo(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"todo_id":           route.todoID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoDelete, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	route.resp.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleReopenTodo(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	if _, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, true, emptyFields); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"todo_id":           route.todoID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoReopen, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleGetTodoTags(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{"todo_id": route.todoID.String()})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoGet, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	var detail todo.TodoDetailDTO
	if err := json.Unmarshal(response.Data, &detail); err != nil {
		s.writeInternal(route)
		return
	}
	tags := detail.Tags
	if tags == nil {
		tags = []todo.TagDTO{}
	}
	route.resp.Header().Set("ETag", etagForRevision(detail.Revision))
	writeJSON(route.resp, http.StatusOK, route.requestID, todo.TagListDTO{Items: tags})
}

func (s *Server) handlePutTodoTags(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, replaceTagFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"todo_id":           route.todoID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoReplaceTags, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleDeleteTodoTag(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	getInput, err := marshalCapabilityInput(nil, map[string]any{"todo_id": route.todoID.String()})
	if err != nil {
		s.writeInternal(route)
		return
	}
	getResponse := s.invoke(route, route.workspace.String(), todo.CapabilityTodoGet, getInput, "")
	if getResponse.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, getResponse.Error)
		return
	}
	var detail todo.TodoDetailDTO
	if err := json.Unmarshal(getResponse.Data, &detail); err != nil {
		s.writeInternal(route)
		return
	}
	if detail.Revision != expected {
		writeProblem(route.resp, route.req, route.requestID, problemSpec{
			status: http.StatusPreconditionFailed, code: gateway.CodeRevisionConflict,
			title: "Revision conflict", detail: "resource was changed by another operation",
			currentRevision: &detail.Revision,
			errors: []gateway.FieldError{{
				Field: "If-Match", Code: "stale_revision", Message: fmt.Sprintf("current revision is %d", detail.Revision),
			}},
		})
		return
	}
	remaining := make([]string, 0, len(detail.Tags))
	removed := false
	for _, tag := range detail.Tags {
		if tag.ID == route.tagID.String() {
			removed = true
			continue
		}
		remaining = append(remaining, tag.ID)
	}
	if !removed {
		route.resp.Header().Set("ETag", etagForRevision(detail.Revision))
		route.resp.WriteHeader(http.StatusNoContent)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"todo_id":           route.todoID.String(),
		"expected_revision": int64(expected),
		"tag_ids":           remaining,
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoReplaceTags, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	route.resp.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleListLinks(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{"todo_id": route.todoID.String()})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoListLinks, input, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleListActivities(route routeContext) {
	query, err := parseQuery(route.req, listActivityQueryRules)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input := map[string]any{"todo_id": route.todoID.String()}
	if limit, ok := query["limit"]; ok {
		input["limit"] = limit
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoListActivities, encoded, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleAddActivity(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, activityFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"todo_id":           route.todoID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoAddActivity, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleListTags(route routeContext) {
	query, err := parseQuery(route.req, listTagQueryRules)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	encoded, err := json.Marshal(query)
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoSearchTags, encoded, "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	var list struct {
		Revision platform.Revision `json:"revision"`
	}
	if err := json.Unmarshal(response.Data, &list); err != nil || !list.Revision.Valid() {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("ETag", etagForRevision(list.Revision))
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleReorderTags(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, reorderTagsFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoReorderTags, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	var list struct {
		Revision platform.Revision `json:"revision"`
	}
	if err := json.Unmarshal(response.Data, &list); err != nil || !list.Revision.Valid() {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("ETag", etagForRevision(list.Revision))
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleCreateTag(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, createTagFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, nil)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoCreateTag, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	id, ok := responseID(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	revision, ok := responseRevision(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("Location", apiPrefix+"/workspaces/"+route.workspace.String()+"/tags/"+id)
	route.resp.Header().Set("ETag", etagForRevision(revision))
	writeJSON(route.resp, http.StatusCreated, route.requestID, response.Data)
}

func (s *Server) handlePatchTag(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, renameTagFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"tag_id":            route.tagID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoRenameTag, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleDeleteTag(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"tag_id":            route.tagID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoDeleteTag, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	route.resp.WriteHeader(http.StatusNoContent)
}

func (s *Server) handlePatchTagColor(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, setTagColorFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"tag_id":            route.tagID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoSetTagColor, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleListStatusLabels(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoListStatusLabels, json.RawMessage(`{}`), "")
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleCreateStatusLabel(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, createStatusLabelFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, nil)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoCreateStatusLabel, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	id, ok := responseID(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	revision, ok := responseRevision(response.Data)
	if !ok {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("Location", apiPrefix+"/workspaces/"+route.workspace.String()+"/todo-statuses/"+id)
	route.resp.Header().Set("ETag", etagForRevision(revision))
	writeJSON(route.resp, http.StatusCreated, route.requestID, response.Data)
}

func (s *Server) handlePatchStatusLabel(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, renameStatusLabelFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, map[string]any{
		"status_label_id":   route.statusLabelID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoRenameStatusLabel, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	if revision, ok := responseRevision(response.Data); ok {
		route.resp.Header().Set("ETag", etagForRevision(revision))
	}
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) handleDeleteStatusLabel(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	expected, err := parseIfMatch(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(nil, map[string]any{
		"status_label_id":   route.statusLabelID.String(),
		"expected_revision": int64(expected),
	})
	if err != nil {
		s.writeInternal(route)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoArchiveStatusLabel, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	route.resp.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMergeTags(route routeContext) {
	if _, err := parseQuery(route.req, nil); err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	idem, err := idempotencyKey(route.req)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	body, err := readJSONObject(route.resp, route.req, s.maxBodyBytes, false, mergeTagsFields)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	input, err := marshalCapabilityInput(body, nil)
	if err != nil {
		writeRequestError(route.resp, route.req, route.requestID, err)
		return
	}
	response := s.invoke(route, route.workspace.String(), todo.CapabilityTodoMergeTags, input, idem)
	if response.Error != nil {
		writeGatewayProblem(route.resp, route.req, route.requestID, response.Error)
		return
	}
	var merged struct {
		Target struct {
			Revision platform.Revision `json:"revision"`
		} `json:"target"`
	}
	if err := json.Unmarshal(response.Data, &merged); err != nil || !merged.Target.Revision.Valid() {
		s.writeInternal(route)
		return
	}
	route.resp.Header().Set("ETag", etagForRevision(merged.Target.Revision))
	writeJSON(route.resp, http.StatusOK, route.requestID, response.Data)
}

func (s *Server) invoke(
	route routeContext,
	workspaceID string,
	capabilityName string,
	input json.RawMessage,
	idempotencyKey string,
) gateway.Envelope {
	if len(strings.TrimSpace(string(input))) == 0 {
		input = json.RawMessage(`{}`)
	}
	return s.invoker.InvokeAuthorized(route.req.Context(), route.grant.Principal, route.grant.Scopes, gateway.Request{
		RequestID:      route.requestID,
		WorkspaceID:    workspaceID,
		Capability:     capabilityName,
		Input:          input,
		IdempotencyKey: idempotencyKey,
	})
}

func (s *Server) writeInternal(route routeContext) {
	writeProblem(route.resp, route.req, route.requestID, problemSpec{
		status: http.StatusInternalServerError, code: gateway.CodeInternal,
		title: http.StatusText(http.StatusInternalServerError), detail: "an internal error occurred",
	})
}
