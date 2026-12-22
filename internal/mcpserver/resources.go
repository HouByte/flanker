package mcpserver

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

const (
	collectionURITemplate = "flanker://workspaces/{workspace_id}/todos"
	itemURITemplate       = "flanker://workspaces/{workspace_id}/todos/{todo_id}"
	resourceScheme        = "flanker"
	resourceHost          = "workspaces"
)

func collectionURI(workspaceID platform.ID) string {
	return fmt.Sprintf("%s://%s/%s/todos", resourceScheme, resourceHost, workspaceID.String())
}

func todoURI(workspaceID platform.ID, todoID platform.ID) string {
	return fmt.Sprintf("%s://%s/%s/todos/%s", resourceScheme, resourceHost, workspaceID.String(), todoID.String())
}

func parseTodoResourceURI(raw string) (workspaceID platform.ID, todoID platform.ID, collection bool, ok bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", "", false, false
	}
	if !strings.EqualFold(parsed.Scheme, resourceScheme) || !strings.EqualFold(parsed.Host, resourceHost) {
		return "", "", false, false
	}
	parts := strings.Split(strings.TrimPrefix(parsed.Path, "/"), "/")
	if len(parts) < 2 || len(parts) > 3 || parts[1] != "todos" {
		return "", "", false, false
	}
	workspaceID, err = platform.ParseID(parts[0])
	if err != nil {
		return "", "", false, false
	}
	if len(parts) == 2 {
		return workspaceID, "", true, true
	}
	todoID, err = platform.ParseID(parts[2])
	if err != nil {
		return "", "", false, false
	}
	return workspaceID, todoID, false, true
}

func (s *Server) validateSubscriptionURI(grant auth.Grant, rawURI string) error {
	workspaceID, _, _, ok := parseTodoResourceURI(rawURI)
	if !ok || !grant.WorkspaceMatches(workspaceID) {
		return mcp.ResourceNotFoundError(rawURI)
	}
	if !grant.HasScope(capability.ScopeTodoRead) {
		return resourcePermissionError()
	}
	return nil
}

func (s *Server) readResource(
	ctx context.Context,
	grant auth.Grant,
	req *mcp.ReadResourceRequest,
) (*mcp.ReadResourceResult, error) {
	if req == nil || req.Params == nil {
		return nil, errors.New("resource URI is required")
	}
	rawURI := req.Params.URI
	workspaceID, todoID, collection, ok := parseTodoResourceURI(rawURI)
	if !ok || !grant.WorkspaceMatches(workspaceID) {
		return nil, mcp.ResourceNotFoundError(rawURI)
	}
	if !grant.HasScope(capability.ScopeTodoRead) {
		return nil, resourcePermissionError()
	}

	var (
		capabilityName string
		input          []byte
	)
	if collection {
		capabilityName = todo.CapabilityTodoList
		input = []byte(`{"limit":100}`)
	} else {
		capabilityName = todo.CapabilityTodoGet
		input = []byte(fmt.Sprintf(`{"todo_id":%q,"include_links":true}`, todoID.String()))
	}
	response := s.invoke(ctx, grant, capabilityName, workspaceID.String(), input, "")
	if response.Error != nil {
		switch response.Error.Code {
		case gateway.CodeNotFound, gateway.CodeWorkspaceNotFound:
			return nil, mcp.ResourceNotFoundError(rawURI)
		case gateway.CodePermissionDenied, gateway.CodeActorNotAllowed:
			return nil, resourcePermissionError()
		default:
			return nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "resource read failed"}
		}
	}
	return &mcp.ReadResourceResult{
		Contents: []*mcp.ResourceContents{{
			URI:      rawURI,
			MIMEType: "application/json",
			Text:     string(response.Data),
		}},
	}, nil
}

func resourcePermissionError() error {
	return &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: "permission denied"}
}
