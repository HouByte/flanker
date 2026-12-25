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
	pathWorkspaceTodos
	pathWorkspaceEvents
	pathWorkspaceTags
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
	pathWorkspaceTodoStatuses
	pathTodoStatus
)

type apiPath struct {
	kind         apiPathKind
	workspaceRaw string
	todoRaw      string
	tagRaw       string
	statusRaw    string
}

type routeContext struct {
	requestID     string
	grant         auth.Grant
	workspace     platform.ID
	todoID        platform.ID
	tagID         platform.ID
	statusLabelID platform.ID
	req           *http.Request
	resp          http.ResponseWriter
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
	if len(parts) == 1 && parts[0] == "session" {
		return apiPath{kind: pathSession}, true
	}
	if len(parts) < 3 || parts[0] != "workspaces" {
		return apiPath{}, false
	}
	workspaceRaw := parts[1]
	switch {
	case len(parts) == 3 && parts[2] == "todos":
		return apiPath{kind: pathWorkspaceTodos, workspaceRaw: workspaceRaw}, true
	case len(parts) == 3 && parts[2] == "tags":
		return apiPath{kind: pathWorkspaceTags, workspaceRaw: workspaceRaw}, true
	case len(parts) == 4 && parts[2] == "tags" && parts[3] == "order":
		return apiPath{kind: pathTagOrder, workspaceRaw: workspaceRaw}, true
	case len(parts) == 3 && parts[2] == "tag-merges":
		return apiPath{kind: pathTagMerges, workspaceRaw: workspaceRaw}, true
	case len(parts) == 4 && parts[2] == "todos" && parts[3] == "events":
		return apiPath{kind: pathWorkspaceEvents, workspaceRaw: workspaceRaw}, true
	case len(parts) == 4 && parts[2] == "todos":
		return apiPath{kind: pathTodo, workspaceRaw: workspaceRaw, todoRaw: parts[3]}, true
	case len(parts) == 4 && parts[2] == "tags":
		return apiPath{kind: pathTag, workspaceRaw: workspaceRaw, tagRaw: parts[3]}, true
	case len(parts) == 5 && parts[2] == "tags" && parts[4] == "color":
		return apiPath{kind: pathTagColor, workspaceRaw: workspaceRaw, tagRaw: parts[3]}, true
	case len(parts) == 3 && parts[2] == "todo-statuses":
		return apiPath{kind: pathWorkspaceTodoStatuses, workspaceRaw: workspaceRaw}, true
	case len(parts) == 4 && parts[2] == "todo-statuses":
		return apiPath{kind: pathTodoStatus, workspaceRaw: workspaceRaw, statusRaw: parts[3]}, true
	case len(parts) == 5 && parts[2] == "todos" && parts[4] == "reopen":
		return apiPath{kind: pathTodoReopen, workspaceRaw: workspaceRaw, todoRaw: parts[3]}, true
	case len(parts) == 5 && parts[2] == "todos" && parts[4] == "tags":
		return apiPath{kind: pathTodoTags, workspaceRaw: workspaceRaw, todoRaw: parts[3]}, true
	case len(parts) == 5 && parts[2] == "todos" && parts[4] == "links":
		return apiPath{kind: pathTodoLinks, workspaceRaw: workspaceRaw, todoRaw: parts[3]}, true
	case len(parts) == 5 && parts[2] == "todos" && parts[4] == "activities":
		return apiPath{kind: pathTodoActivities, workspaceRaw: workspaceRaw, todoRaw: parts[3]}, true
	case len(parts) == 6 && parts[2] == "todos" && parts[4] == "tags":
		return apiPath{kind: pathTodoTag, workspaceRaw: workspaceRaw, todoRaw: parts[3], tagRaw: parts[5]}, true
	default:
		return apiPath{}, false
	}
}
func allowedMethods(kind apiPathKind) []string {
	switch kind {
	case pathSession:
		return []string{http.MethodGet}
	case pathWorkspaceTodos:
		return []string{http.MethodGet, http.MethodPost}
	case pathWorkspaceEvents:
		return []string{http.MethodGet}
	case pathWorkspaceTags:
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
	case pathWorkspaceTodoStatuses:
		return []string{http.MethodGet, http.MethodPost}
	case pathTodoStatus:
		return []string{http.MethodDelete, http.MethodPatch}
	default:
		return nil
	}
}

func routeRequiredScope(kind apiPathKind, method string) capability.Scope {
	switch kind {
	case pathSession:
		return capability.ScopeWorkspaceRead
	case pathWorkspaceTodos:
		if method == http.MethodGet {
			return capability.ScopeTodoRead
		}
		return capability.ScopeTodoWrite
	case pathWorkspaceEvents:
		return capability.ScopeTodoRead
	case pathWorkspaceTags:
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
	case pathWorkspaceTodoStatuses:
		if method == http.MethodGet {
			return capability.ScopeTodoRead
		}
		return capability.ScopeTodoWrite
	case pathTodoStatus:
		return capability.ScopeTodoWrite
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

	workspaceID := grant.Principal.WorkspaceID()
	if path.workspaceRaw != "" {
		parsed, err := platform.ParseID(path.workspaceRaw)
		if err != nil {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusBadRequest, code: gateway.CodeInvalidRequest,
				title: "Invalid request", detail: "workspace_id must be a canonical ULID", field: "workspace_id", fieldCode: "invalid_id",
			})
			return
		}
		if !grant.WorkspaceMatches(parsed) {
			writeProblem(w, r, requestID, problemSpec{
				status: http.StatusNotFound, code: gateway.CodeWorkspaceNotFound,
				title: "Workspace not found", detail: "workspace was not found",
			})
			return
		}
		workspaceID = parsed
		route.workspace = parsed
	} else {
		route.workspace = workspaceID
	}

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
			title: "Permission denied", detail: "the token lacks the required workspace scope",
		})
		return
	}

	switch path.kind {
	case pathSession:
		s.handleSession(route)
	case pathWorkspaceTodos:
		if r.Method == http.MethodGet {
			s.handleListTodos(route)
		} else {
			s.handleCreateTodo(route)
		}
	case pathWorkspaceEvents:
		s.handleEvents(route, workspaceID)
	case pathWorkspaceTags:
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
	case pathWorkspaceTodoStatuses:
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
