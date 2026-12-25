package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/todo"
)

type toolSpec struct {
	Name        string
	Capability  string
	Description string
	Title       string
	Schema      json.RawMessage
	Descriptor  capability.Descriptor
	Allowed     map[string]struct{}
}

type toolCatalogEntry struct {
	name       string
	capability string
}

var toolCatalog = []toolCatalogEntry{
	{name: "todo_search", capability: todo.CapabilityTodoList},
	{name: "todo_read", capability: todo.CapabilityTodoGet},
	{name: "todo_create", capability: todo.CapabilityTodoCreate},
	{name: "todo_update", capability: todo.CapabilityTodoUpdate},
	{name: "todo_complete", capability: todo.CapabilityTodoComplete},
	{name: "todo_reopen", capability: todo.CapabilityTodoReopen},
	{name: "todo_list_tags", capability: todo.CapabilityTodoSearchTags},
	{name: "todo_reorder_tags", capability: todo.CapabilityTodoReorderTags},
	{name: "todo_add_activity", capability: todo.CapabilityTodoAddActivity},
	{name: "todo_create_tag", capability: todo.CapabilityTodoCreateTag},
	{name: "todo_rename_tag", capability: todo.CapabilityTodoRenameTag},
	{name: "todo_merge_tags", capability: todo.CapabilityTodoMergeTags},
	{name: "todo_delete_tag", capability: todo.CapabilityTodoDeleteTag},
	{name: "todo_set_tag_color", capability: todo.CapabilityTodoSetTagColor},
	{name: "todo_list_status_labels", capability: todo.CapabilityTodoListStatusLabels},
	{name: "todo_create_status_label", capability: todo.CapabilityTodoCreateStatusLabel},
	{name: "todo_rename_status_label", capability: todo.CapabilityTodoRenameStatusLabel},
	{name: "todo_archive_status_label", capability: todo.CapabilityTodoArchiveStatusLabel},
	{name: "todo_replace_tags", capability: todo.CapabilityTodoReplaceTags},
	{name: "todo_link", capability: todo.CapabilityTodoLink},
	{name: "todo_unlink", capability: todo.CapabilityTodoUnlink},
}

func buildToolSpecs(descriptors []capability.Descriptor) ([]toolSpec, error) {
	byName := make(map[string]capability.Descriptor, len(descriptors))
	for _, descriptor := range descriptors {
		byName[descriptor.Name] = descriptor.Clone()
	}
	specs := make([]toolSpec, 0, len(toolCatalog))
	for _, entry := range toolCatalog {
		descriptor, ok := byName[entry.capability]
		if !ok {
			return nil, fmt.Errorf("MCP tool capability %q is not registered", entry.capability)
		}
		schema, allowed, err := buildToolSchema(descriptor)
		if err != nil {
			return nil, fmt.Errorf("build MCP tool %q schema: %w", entry.name, err)
		}
		specs = append(specs, toolSpec{
			Name:        entry.name,
			Capability:  entry.capability,
			Description: descriptor.Description,
			Title:       descriptor.Title,
			Schema:      schema,
			Descriptor:  descriptor,
			Allowed:     allowed,
		})
	}
	return specs, nil
}

func buildToolSchema(descriptor capability.Descriptor) (json.RawMessage, map[string]struct{}, error) {
	var schema map[string]any
	if err := json.Unmarshal(descriptor.InputSchema, &schema); err != nil {
		return nil, nil, err
	}
	properties, ok := schema["properties"].(map[string]any)
	if !ok {
		return nil, nil, errors.New("capability input schema lacks properties")
	}
	if descriptor.Name == todo.CapabilityTodoCreate {
		// MCP derives creation provenance on the server; callers cannot set it.
		delete(properties, "source_type")
		delete(properties, "source_id")
	}
	allowed := make(map[string]struct{}, len(properties)+1)
	for name := range properties {
		allowed[name] = struct{}{}
	}

	required := requiredStrings(schema["required"])
	if descriptor.Idempotency != capability.IdempotencyNone {
		properties["idempotency_key"] = map[string]any{
			"type":        "string",
			"minLength":   1,
			"maxLength":   128,
			"description": "Opaque idempotency key forwarded to the capability gateway.",
		}
		allowed["idempotency_key"] = struct{}{}
		if descriptor.Idempotency == capability.IdempotencyRequired {
			required = appendUnique(required, "idempotency_key")
		}
	}
	if len(required) > 0 {
		schema["required"] = required
	} else {
		delete(schema, "required")
	}
	encoded, err := json.Marshal(schema)
	if err != nil {
		return nil, nil, err
	}
	return encoded, allowed, nil
}

func requiredStrings(raw any) []string {
	switch values := raw.(type) {
	case []any:
		result := make([]string, 0, len(values))
		for _, value := range values {
			if item, ok := value.(string); ok {
				result = append(result, item)
			}
		}
		return result
	case []string:
		return append([]string(nil), values...)
	default:
		return nil
	}
}

func appendUnique(values []string, target string) []string {
	for _, value := range values {
		if value == target {
			return values
		}
	}
	return append(values, target)
}

func (s toolSpec) tool() *mcp.Tool {
	emitted := append([]string(nil), s.Descriptor.EmittedEvents...)
	if emitted == nil {
		emitted = []string{}
	}
	allowedActors := make([]string, 0, len(s.Descriptor.AllowedActors))
	for _, actor := range s.Descriptor.AllowedActors {
		allowedActors = append(allowedActors, string(actor))
	}
	conditionalScopes := make([]capability.ConditionalScope, 0, len(s.Descriptor.ConditionalScopes))
	for _, condition := range s.Descriptor.ConditionalScopes {
		conditionalScopes = append(conditionalScopes, capability.ConditionalScope{
			Field: condition.Field, In: append([]string(nil), condition.In...), Scope: condition.Scope,
		})
	}
	destructive := s.Descriptor.Name == todo.CapabilityTodoUpdate
	closedWorld := false
	return &mcp.Tool{
		Name:        s.Name,
		Title:       s.Title,
		Description: s.Description,
		InputSchema: append(json.RawMessage(nil), s.Schema...),
		Annotations: &mcp.ToolAnnotations{
			Title:           s.Title,
			ReadOnlyHint:    !s.Descriptor.Mutating,
			DestructiveHint: &destructive,
			IdempotentHint:  !s.Descriptor.Mutating || s.Descriptor.Idempotency != capability.IdempotencyNone,
			OpenWorldHint:   &closedWorld,
		},
		Meta: mcp.Meta{
			"io.flanker/descriptor": map[string]any{
				"capability":         s.Descriptor.Name,
				"required_scope":     string(s.Descriptor.RequiredScope),
				"conditional_scopes": conditionalScopes,
				"idempotency":        string(s.Descriptor.Idempotency),
				"mutating":           s.Descriptor.Mutating,
				"workspace_scoped":   s.Descriptor.WorkspaceScoped,
				"emitted_events":     emitted,
				"allowed_actors":     allowedActors,
				"output_schema":      s.Descriptor.OutputSchema,
			},
		},
	}
}

func (s *Server) handleToolCall(
	ctx context.Context,
	grant auth.Grant,
	spec toolSpec,
	req *mcp.CallToolRequest,
) (*mcp.CallToolResult, error) {
	if req == nil || req.Params == nil {
		return toolErrorResult(gateway.Error{Code: gateway.CodeInvalidRequest, Message: "tool arguments are required"}), nil
	}
	var raw map[string]json.RawMessage
	if err := capability.DecodeObject(req.Params.Arguments, &raw); err != nil {
		field := ""
		var validation *platform.ValidationError
		if errors.As(err, &validation) {
			field = validation.Field
		}
		return toolErrorResult(gateway.Error{
			Code: gateway.CodeInvalidRequest, Message: "tool arguments must be one JSON object", Field: field,
		}), nil
	}
	keys := make([]string, 0, len(raw))
	for key := range raw {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if _, ok := spec.Allowed[key]; !ok {
			return toolErrorResult(gateway.Error{
				Code: gateway.CodeInvalidRequest, Message: "tool arguments contain an unknown field", Field: key,
			}), nil
		}
	}

	workspaceID := grant.Principal.WorkspaceID()
	clientID := mcpActorID(grant, req.ClientInfo())
	idempotencyKey := ""
	if rawKey, exists := raw["idempotency_key"]; exists {
		if err := json.Unmarshal(rawKey, &idempotencyKey); err != nil {
			return toolErrorResult(gateway.Error{
				Code: gateway.CodeInvalidIdempotencyKey, Message: "idempotency_key must be a string", Field: "idempotency_key",
			}), nil
		}
	}

	input := make(map[string]any, len(raw))
	for key, value := range raw {
		if key == "idempotency_key" {
			continue
		}
		input[key] = append(json.RawMessage(nil), value...)
	}
	if spec.Capability == todo.CapabilityTodoCreate {
		applyMCPCreateDefaults(input, clientID)
	}
	encoded, err := json.Marshal(input)
	if err != nil {
		return toolErrorResult(gateway.Error{
			Code: gateway.CodeInternal, Message: "an internal error occurred",
		}), nil
	}

	response := s.invoke(ctx, grant, clientID, spec.Capability, workspaceID.String(), encoded, idempotencyKey)
	if response.Error != nil {
		return toolErrorResult(*response.Error), nil
	}
	return toolSuccessResult(response.Data), nil
}

func applyMCPCreateDefaults(input map[string]any, clientID string) {
	input["source_type"] = string(todo.SourceMCP)
	input["source_id"] = clientID
}

type toolErrorPayload struct {
	Code            string               `json:"code"`
	Message         string               `json:"message"`
	Field           string               `json:"field,omitempty"`
	CurrentRevision *platform.Revision   `json:"current_revision,omitempty"`
	Errors          []gateway.FieldError `json:"errors,omitempty"`
	Retryable       bool                 `json:"retryable,omitempty"`
}

func toolSuccessResult(data json.RawMessage) *mcp.CallToolResult {
	if len(data) == 0 {
		data = json.RawMessage(`null`)
	}
	return &mcp.CallToolResult{
		Content:           []mcp.Content{&mcp.TextContent{Text: string(data)}},
		StructuredContent: append(json.RawMessage(nil), data...),
	}
}

func toolErrorResult(apiErr gateway.Error) *mcp.CallToolResult {
	if apiErr.Code == gateway.CodeInternal {
		apiErr = gateway.Error{Code: gateway.CodeInternal, Message: "an internal error occurred", Retryable: true}
	}
	payload := toolErrorPayload{
		Code: apiErr.Code, Message: apiErr.Message, Field: apiErr.Field,
		CurrentRevision: apiErr.CurrentRevision, Errors: append([]gateway.FieldError(nil), apiErr.Errors...),
		Retryable: apiErr.Retryable,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		encoded = []byte(`{"code":"internal_error","message":"an internal error occurred"}`)
	}
	return &mcp.CallToolResult{
		IsError:           true,
		Content:           []mcp.Content{&mcp.TextContent{Text: string(encoded)}},
		StructuredContent: append(json.RawMessage(nil), encoded...),
	}
}
