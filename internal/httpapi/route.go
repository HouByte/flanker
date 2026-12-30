package httpapi

import (
	"net/http"
	"sort"
	"strings"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
)

type apiPathKind uint8

const (
	pathSession apiPathKind = iota + 1
	pathTodos
	pathEvents
	pathTags
	pathTagOrder
	pathTodo
	pathTodoReopen
	pathTodoTags
	pathTodoTag
	pathTodoLinks
	pathTodoActivities
	pathTag
	pathTagColor
	pathTagMerges
	pathTodoStatuses
	pathTodoStatus
	pathTranslations
	pathAgentRun
	pathPortalPublications
	pathPortalPublication
	pathPortalQuestions
	pathPortalQuestion
	pathPortalSettings
)

type apiPath struct {
	kind                 apiPathKind
	todoRaw              string
	tagRaw               string
	statusRaw            string
	agentRunRaw          string
	portalPublicationRaw string
	portalQuestionRaw    string
}

type routeContext struct {
	requestID           string
	grant               auth.Grant
	todoID              platform.ID
	tagID               platform.ID
	statusLabelID       platform.ID
	agentRunID          platform.ID
	portalPublicationID platform.ID
	portalQuestionID    platform.ID
	req                 *http.Request
	resp                http.ResponseWriter
}

func parseAPIPath(path string) (apiPath, bool) {
	if path == apiPrefix || !strings.HasPrefix(path, apiPrefix+"/") {
		return apiPath{}, false
	}
	rest := strings.TrimPrefix(path, apiPrefix+"/")
	parts := strings.Split(rest, "/")
	for _, part := range parts {
		if part == "" {
			return apiPath{}, false
		}
	}
	switch {
	case len(parts) == 1 && parts[0] == "session":
		return apiPath{kind: pathSession}, true
	case len(parts) == 1 && parts[0] == "todos":
		return apiPath{kind: pathTodos}, true
	case len(parts) == 2 && parts[0] == "todos" && parts[1] == "events":
		return apiPath{kind: pathEvents}, true
	case len(parts) == 2 && parts[0] == "todos":
		return apiPath{kind: pathTodo, todoRaw: parts[1]}, true
	case len(parts) == 3 && parts[0] == "todos" && parts[2] == "reopen":
		return apiPath{kind: pathTodoReopen, todoRaw: parts[1]}, true
	case len(parts) == 3 && parts[0] == "todos" && parts[2] == "tags":
		return apiPath{kind: pathTodoTags, todoRaw: parts[1]}, true
	case len(parts) == 3 && parts[0] == "todos" && parts[2] == "links":
		return apiPath{kind: pathTodoLinks, todoRaw: parts[1]}, true
	case len(parts) == 3 && parts[0] == "todos" && parts[2] == "activities":
		return apiPath{kind: pathTodoActivities, todoRaw: parts[1]}, true
	case len(parts) == 4 && parts[0] == "todos" && parts[2] == "tags":
		return apiPath{kind: pathTodoTag, todoRaw: parts[1], tagRaw: parts[3]}, true
	case len(parts) == 1 && parts[0] == "tags":
		return apiPath{kind: pathTags}, true
	case len(parts) == 2 && parts[0] == "tags" && parts[1] == "order":
		return apiPath{kind: pathTagOrder}, true
	case len(parts) == 2 && parts[0] == "tags":
		return apiPath{kind: pathTag, tagRaw: parts[1]}, true
	case len(parts) == 3 && parts[0] == "tags" && parts[2] == "color":
		return apiPath{kind: pathTagColor, tagRaw: parts[1]}, true
	case len(parts) == 1 && parts[0] == "tag-merges":
		return apiPath{kind: pathTagMerges}, true
	case len(parts) == 1 && parts[0] == "todo-statuses":
		return apiPath{kind: pathTodoStatuses}, true
	case len(parts) == 2 && parts[0] == "todo-statuses":
		return apiPath{kind: pathTodoStatus, statusRaw: parts[1]}, true
	case len(parts) == 1 && parts[0] == "translations":
		return apiPath{kind: pathTranslations}, true
	case len(parts) == 2 && parts[0] == "agent-runs":
		return apiPath{kind: pathAgentRun, agentRunRaw: parts[1]}, true
	case len(parts) == 1 && parts[0] == "portal-publications":
		return apiPath{kind: pathPortalPublications}, true
	case len(parts) == 2 && parts[0] == "portal-publications":
		return apiPath{kind: pathPortalPublication, portalPublicationRaw: parts[1]}, true
	case len(parts) == 1 && parts[0] == "portal-questions":
		return apiPath{kind: pathPortalQuestions}, true
	case len(parts) == 2 && parts[0] == "portal-questions":
		return apiPath{kind: pathPortalQuestion, portalQuestionRaw: parts[1]}, true
	case len(parts) == 1 && parts[0] == "portal-settings":
		return apiPath{kind: pathPortalSettings}, true
	default:
		return apiPath{}, false
	}
}

func allowedMethods(kind apiPathKind) []string {
	switch kind {
	case pathSession:
		return []string{http.MethodGet}
	case pathTodos:
		return []string{http.MethodGet, http.MethodPost}
	case pathEvents:
		return []string{http.MethodGet}
	case pathTags:
		return []string{http.MethodGet, http.MethodPost}
	case pathTagOrder:
		return []string{http.MethodPut}
	case pathTodo:
		return []string{http.MethodDelete, http.MethodGet, http.MethodPatch}
	case pathTodoReopen:
		return []string{http.MethodPost}
	case pathTodoTags:
		return []string{http.MethodGet, http.MethodPut}
	case pathTodoTag:
		return []string{http.MethodDelete}
	case pathTodoLinks:
		return []string{http.MethodGet}
	case pathTodoActivities:
		return []string{http.MethodGet, http.MethodPost}
	case pathTag:
		return []string{http.MethodDelete, http.MethodPatch}
	case pathTagColor:
		return []string{http.MethodPatch}
	case pathTagMerges:
		return []string{http.MethodPost}
	case pathTodoStatuses:
		return []string{http.MethodGet, http.MethodPost}
	case pathTodoStatus:
		return []string{http.MethodDelete, http.MethodPatch}
	case pathTranslations:
		return []string{http.MethodPost}
	case pathAgentRun:
		return []string{http.MethodGet}
	case pathPortalPublications:
		return []string{http.MethodGet, http.MethodPost}
	case pathPortalPublication:
		return []string{http.MethodDelete, http.MethodGet, http.MethodPatch}
	case pathPortalQuestions, pathPortalQuestion:
		return []string{http.MethodGet}
	case pathPortalSettings:
		return []string{http.MethodGet, http.MethodPatch}
	default:
		return nil
	}
}

func routeRequiredScope(kind apiPathKind, method string) capability.Scope {
	switch kind {
	case pathSession:
		return capability.ScopeSystemRead
	case pathTodos:
		if method == http.MethodGet {
			return capability.ScopeTodoRead
		}
		return capability.ScopeTodoWrite
	case pathEvents:
		return capability.ScopeTodoRead
	case pathTags:
		if method == http.MethodGet {
			return capability.ScopeTagRead
		}
		return capability.ScopeTagWrite
	case pathTagOrder:
		return capability.ScopeTagWrite
	case pathTodo:
		if method == http.MethodGet {
			return capability.ScopeTodoRead
		}
		return capability.ScopeTodoWrite
	case pathTodoReopen:
		return capability.ScopeTodoComplete
	case pathTodoTags:
		if method == http.MethodGet {
			return capability.ScopeTodoRead
		}
		return capability.ScopeTodoWrite
	case pathTodoTag, pathTodoActivities:
		if method == http.MethodGet {
			return capability.ScopeTodoRead
		}
		return capability.ScopeTodoWrite
	case pathTodoLinks:
		return capability.ScopeTodoRead
	case pathTag, pathTagColor, pathTagMerges:
		return capability.ScopeTagWrite
	case pathTodoStatuses:
		if method == http.MethodGet {
			return capability.ScopeTodoRead
		}
		return capability.ScopeTodoWrite
	case pathTodoStatus:
		return capability.ScopeTodoWrite
	case pathTranslations:
		return capability.ScopeAgentRun
	case pathAgentRun:
		return capability.ScopeAgentRead
	case pathPortalPublications:
		if method == http.MethodGet {
			return capability.ScopePortalRead
		}
		return capability.ScopePortalWrite
	case pathPortalPublication:
		if method == http.MethodGet {
			return capability.ScopePortalRead
		}
		return capability.ScopePortalWrite
	case pathPortalQuestions, pathPortalQuestion:
		return capability.ScopePortalRead
	case pathPortalSettings:
		if method == http.MethodGet {
			return capability.ScopePortalRead
		}
		return capability.ScopePortalWrite
	default:
		return ""
	}
}

func (s *Server) serveAPI(w http.ResponseWriter, r *http.Request, requestID string) {
	path, ok := parseAPIPath(r.URL.Path)
	if !ok {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusNotFound, code: gateway.CodeNotFound,
			title: "Not found", detail: "resource was not found",
		})
		return
	}
	methods := allowedMethods(path.kind)
	if !containsString(methods, r.Method) {
		w.Header().Set("Allow", strings.Join(methods, ", "))
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusMethodNotAllowed, code: "method_not_allowed",
			title: "Method not allowed", detail: "method is not allowed for this resource",
		})
		return
	}
	grant, ok := s.authenticate(w, r, requestID)
	if !ok {
		return
	}
	route := routeContext{requestID: requestID, grant: grant, req: r, resp: w}

	if path.todoRaw != "" {
		parsed, err := platform.ParseID(path.todoRaw)
		if err != nil {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
				title: "Invalid request", detail: "todo_id must be a canonical ULID", field: "todo_id", fieldCode: "invalid_id",
			})
			return
		}
		route.todoID = parsed
	}
	if path.tagRaw != "" {
		parsed, err := platform.ParseID(path.tagRaw)
		if err != nil {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
				title: "Invalid request", detail: "tag_id must be a canonical ULID", field: "tag_id", fieldCode: "invalid_id",
			})
			return
		}
		route.tagID = parsed
	}
	if path.agentRunRaw != "" {
		parsed, err := platform.ParseID(path.agentRunRaw)
		if err != nil {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
				title: "Invalid request", detail: "run_id must be a canonical ULID", field: "run_id", fieldCode: "invalid_id",
			})
			return
		}
		route.agentRunID = parsed
	}
	if path.portalPublicationRaw != "" {
		parsed, err := platform.ParseID(path.portalPublicationRaw)
		if err != nil {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
				title: "Invalid request", detail: "publication_id must be a canonical ULID", field: "publication_id", fieldCode: "invalid_id",
			})
			return
		}
		route.portalPublicationID = parsed
	}
	if path.portalQuestionRaw != "" {
		parsed, err := platform.ParseID(path.portalQuestionRaw)
		if err != nil {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
				title: "Invalid request", detail: "question_id must be a canonical ULID", field: "question_id", fieldCode: "invalid_id",
			})
			return
		}
		route.portalQuestionID = parsed
	}
	if path.statusRaw != "" {
		parsed, err := platform.ParseID(path.statusRaw)
		if err != nil {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
				title: "Invalid request", detail: "status_label_id must be a canonical ULID", field: "status_label_id", fieldCode: "invalid_id",
			})
			return
		}
		route.statusLabelID = parsed
	}

	scope := routeRequiredScope(path.kind, r.Method)
	if scope != "" && !grant.HasScope(scope) {
		writeProblem(w, r, requestID, problemSpec{
			status: http.StatusForbidden, code: gateway.CodePermissionDenied,
			title: "Permission denied", detail: "the token lacks the required scope",
		})
		return
	}

	switch path.kind {
	case pathSession:
		s.handleSession(route)
	case pathTodos:
		if r.Method == http.MethodGet {
			s.handleListTodos(route)
		} else {
			s.handleCreateTodo(route)
		}
	case pathEvents:
		s.handleEvents(route)
	case pathTags:
		if r.Method == http.MethodGet {
			s.handleListTags(route)
		} else {
			s.handleCreateTag(route)
		}
	case pathTagOrder:
		s.handleReorderTags(route)
	case pathTodo:
		switch r.Method {
		case http.MethodGet:
			s.handleGetTodo(route)
		case http.MethodPatch:
			s.handlePatchTodo(route)
		case http.MethodDelete:
			s.handleDeleteTodo(route)
		}
	case pathTodoReopen:
		s.handleReopenTodo(route)
	case pathTodoTags:
		if r.Method == http.MethodGet {
			s.handleGetTodoTags(route)
		} else {
			s.handlePutTodoTags(route)
		}
	case pathTodoTag:
		s.handleDeleteTodoTag(route)
	case pathTodoLinks:
		s.handleListLinks(route)
	case pathTodoActivities:
		if r.Method == http.MethodGet {
			s.handleListActivities(route)
		} else {
			s.handleAddActivity(route)
		}
	case pathTag:
		if r.Method == http.MethodPatch {
			s.handlePatchTag(route)
		} else {
			s.handleDeleteTag(route)
		}
	case pathTagColor:
		s.handlePatchTagColor(route)
	case pathTagMerges:
		s.handleMergeTags(route)
	case pathTodoStatuses:
		if r.Method == http.MethodGet {
			s.handleListStatusLabels(route)
		} else {
			s.handleCreateStatusLabel(route)
		}
	case pathTodoStatus:
		if r.Method == http.MethodPatch {
			s.handlePatchStatusLabel(route)
		} else {
			s.handleDeleteStatusLabel(route)
		}
	case pathTranslations:
		s.handleCreateTranslation(route)
	case pathAgentRun:
		s.handleGetAgentRun(route)
	case pathPortalPublications:
		if r.Method == http.MethodGet {
			s.handleListPortalPublications(route)
		} else {
			s.handleCreatePortalPublication(route)
		}
	case pathPortalPublication:
		switch r.Method {
		case http.MethodGet:
			s.handleGetPortalPublication(route)
		case http.MethodPatch:
			s.handlePatchPortalPublication(route)
		case http.MethodDelete:
			s.handleDeletePortalPublication(route)
		}
	case pathPortalQuestions:
		s.handleListPortalQuestions(route)
	case pathPortalQuestion:
		s.handleGetPortalQuestion(route)
	case pathPortalSettings:
		if r.Method == http.MethodGet {
			s.handleGetPortalSettings(route)
		} else {
			s.handlePatchPortalSettings(route)
		}
	}
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func sortedAllowedMethods(kind apiPathKind) string {
	methods := allowedMethods(kind)
	sort.Strings(methods)
	return strings.Join(methods, ", ")
}
