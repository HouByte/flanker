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
	collectionURITemplate = "flanker://todos"
	itemURITemplate       = "flanker://todos/{todo_id}"
	resourceScheme        = "flanker"
	resourceHost          = "todos"
)

func collectionURI() string {
	return fmt.Sprintf("%s://%s", resourceScheme, resourceHost)
}

func todoURI(todoID platform.ID) string {
	return fmt.Sprintf("%s://%s/%s", resourceScheme, resourceHost, todoID.String())
}

func parseTodoResourceURI(raw string) (todoID platform.ID, collection bool, ok bool) {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", false, false
	}
	if !strings.EqualFold(parsed.Scheme, resourceScheme) || !strings.EqualFold(parsed.Host, resourceHost) {
		return "", false, false
	}
	path := strings.TrimPrefix(parsed.Path, "/")
	if path == "" {
		return "", true, true
	}
	if strings.Contains(path, "/") {
		return "", false, false
	}
	todoID, err = platform.ParseID(path)
	if err != nil {
		return "", false, false
	}
	return todoID, false, true
}

func (s *Server) validateSubscriptionURI(grant auth.Grant, rawURI string) error {
	if _, _, ok := parseTodoResourceURI(rawURI); !ok {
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
	todoID, collection, ok := parseTodoResourceURI(rawURI)
	if !ok {
		return nil, mcp.ResourceNotFoundError(rawURI)
	}
	workspaceID := grant.Principal.WorkspaceID()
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
	response := s.invoke(ctx, grant, mcpActorID(grant, req.ClientInfo()), capabilityName, workspaceID.String(), input, "")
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
