package gateway

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	capabilitySessionGet         = "session.get"
	capabilitySystemCapabilities = "system.capabilities"
)

type workspaceInfo struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	Slug            string `json:"slug"`
	Status          string `json:"status"`
	DefaultTimezone string `json:"default_timezone"`
}

type userInfo struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"display_name"`
	Locale      string  `json:"locale"`
	Timezone    *string `json:"timezone"`
}

// SessionData describes the active local principal and its effective workspace scopes.
type SessionData struct {
	Workspace workspaceInfo `json:"workspace"`
	User      userInfo      `json:"user"`
	Role      string        `json:"role"`
	Scopes    []string      `json:"scopes"`
}

// DescriptorData is the transport-safe capability descriptor returned by discovery.
type DescriptorData struct {
	Name                string                            `json:"name"`
	Title               string                            `json:"title"`
	Description         string                            `json:"description"`
	InputSchema         json.RawMessage                   `json:"input_schema"`
	OutputSchema        json.RawMessage                   `json:"output_schema"`
	RequiredScope       capability.Scope                  `json:"required_scope"`
	ConditionalScopes   []capability.ConditionalScope     `json:"conditional_scopes,omitempty"`
	ApprovalRequired    bool                              `json:"approval_required"`
	Idempotency         capability.IdempotencyRequirement `json:"idempotency"`
	IdempotencyRequired bool                              `json:"idempotency_required"`
	EmittedEvents       []string                          `json:"emitted_events"`
	Mutating            bool                              `json:"mutating"`
	WorkspaceScoped     bool                              `json:"workspace_scoped"`
	AllowedActors       []identity.ActorType              `json:"allowed_actors,omitempty"`
}

// CapabilitiesData is the capability discovery response.
type CapabilitiesData struct {
	Capabilities []DescriptorData `json:"capabilities"`
}

func builtinDefinitions(capabilities func() []capability.Descriptor, events UIEventStore, clock platform.Clock) []capability.Definition {
	emptyInput := capability.ObjectSchema(map[string]any{})
	sessionOutput := capability.ObjectSchema(map[string]any{
		"workspace": capability.ObjectSchema(map[string]any{
			"id":               capability.StringSchema(),
			"name":             capability.StringSchema(),
			"slug":             capability.StringSchema(),
			"status":           capability.StringSchema(),
			"default_timezone": capability.StringSchema(),
		}, "id", "name", "slug", "status", "default_timezone"),
		"user": capability.ObjectSchema(map[string]any{
			"id":           capability.StringSchema(),
			"display_name": capability.StringSchema(),
			"locale":       capability.StringSchema(),
			"timezone":     capability.NullableStringSchema(),
		}, "id", "display_name", "locale", "timezone"),
		"role":   capability.StringSchema(),
		"scopes": capability.ArraySchema(capability.StringSchema()),
	}, "workspace", "user", "role", "scopes")
	capabilitiesOutput := capability.ObjectSchema(map[string]any{
		"capabilities": capability.ArraySchema(capability.ObjectSchema(map[string]any{
			"name":                 capability.StringSchema(),
			"title":                capability.StringSchema(),
			"description":          capability.StringSchema(),
			"input_schema":         capability.AnySchema(),
			"output_schema":        capability.AnySchema(),
			"required_scope":       capability.StringSchema(),
			"conditional_scopes":   capability.ArraySchema(capability.AnySchema()),
			"approval_required":    capability.BooleanSchema(),
			"idempotency":          capability.StringSchema(),
			"idempotency_required": capability.BooleanSchema(),
			"emitted_events":       capability.ArraySchema(capability.StringSchema()),
			"mutating":             capability.BooleanSchema(),
			"workspace_scoped":     capability.BooleanSchema(),
			"allowed_actors":       capability.ArraySchema(capability.StringSchema()),
		})),
	}, "capabilities")

	definitions := []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name:            capabilitySessionGet,
				Title:           "Get session",
				Description:     "Return the active workspace principal and effective scopes.",
				InputSchema:     emptyInput,
				OutputSchema:    sessionOutput,
				Idempotency:     capability.IdempotencyNone,
				EmittedEvents:   []string{},
				WorkspaceScoped: false,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				if err := capability.DecodeObject(call.Input, &struct{}{}); err != nil {
					return nil, err
				}
				scopes := make([]string, 0, len(call.Scopes))
				for _, scope := range call.Scopes {
					scopes = append(scopes, string(scope))
				}
				sort.Strings(scopes)
				return SessionData{
					Workspace: workspaceInfo{
						ID:              call.Principal.Workspace.ID.String(),
						Name:            call.Principal.Workspace.Name,
						Slug:            call.Principal.Workspace.Slug,
						Status:          string(call.Principal.Workspace.Status),
						DefaultTimezone: call.Principal.Workspace.DefaultTimezone,
					},
					User: userInfo{
						ID:          call.Principal.User.ID.String(),
						DisplayName: call.Principal.User.DisplayName,
						Locale:      call.Principal.User.Locale,
						Timezone:    call.Principal.User.Timezone,
					},
					Role:   string(call.Principal.Membership.Role),
					Scopes: scopes,
				}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:            capabilitySystemCapabilities,
				Title:           "Discover capabilities",
				Description:     "List all immutable capability descriptors supported by the core.",
				InputSchema:     emptyInput,
				OutputSchema:    capabilitiesOutput,
				Idempotency:     capability.IdempotencyNone,
				EmittedEvents:   []string{},
				WorkspaceScoped: false,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				if err := capability.DecodeObject(call.Input, &struct{}{}); err != nil {
					return nil, err
				}
				descriptors := capabilities()
				items := make([]DescriptorData, 0, len(descriptors))
				for _, descriptor := range descriptors {
					events := append([]string(nil), descriptor.EmittedEvents...)
					if events == nil {
						events = []string{}
					}
					conditional := make([]capability.ConditionalScope, 0, len(descriptor.ConditionalScopes))
					for _, condition := range descriptor.ConditionalScopes {
						conditional = append(conditional, capability.ConditionalScope{
							Field: condition.Field,
							In:    append([]string(nil), condition.In...),
							Scope: condition.Scope,
						})
					}
					items = append(items, DescriptorData{
						Name:                descriptor.Name,
						Title:               descriptor.Title,
						Description:         descriptor.Description,
						InputSchema:         descriptor.InputSchema,
						OutputSchema:        descriptor.OutputSchema,
						RequiredScope:       descriptor.RequiredScope,
						ConditionalScopes:   conditional,
						ApprovalRequired:    descriptor.ApprovalRequired,
						Idempotency:         descriptor.Idempotency,
						IdempotencyRequired: descriptor.Idempotency == capability.IdempotencyRequired,
						EmittedEvents:       events,
						Mutating:            descriptor.Mutating,
						WorkspaceScoped:     descriptor.WorkspaceScoped,
						AllowedActors:       append([]identity.ActorType(nil), descriptor.AllowedActors...),
					})
				}
				return CapabilitiesData{Capabilities: items}, nil
			},
		},
	}
	definitions = append(definitions, eventSyncDefinitions(events, clock)...)
	return definitions
}
