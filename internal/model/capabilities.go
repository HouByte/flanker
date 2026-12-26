package model

import (
	"context"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
)

// Stable model management capability names.
const (
	// CapabilityModelCatalogGet returns the built-in provider and model catalog.
	CapabilityModelCatalogGet = "model.catalog.get"
	// CapabilityModelSettingsGet returns connections, bindings, and usage slots.
	CapabilityModelSettingsGet = "model.settings.get"
	// CapabilityModelConnectionCreate stores one provider connection.
	CapabilityModelConnectionCreate = "model.connection.create"
	// CapabilityModelConnectionUpdate changes one provider connection.
	CapabilityModelConnectionUpdate = "model.connection.update"
	// CapabilityModelConnectionRemove removes one provider connection.
	CapabilityModelConnectionRemove = "model.connection.remove"
	// CapabilityModelConnectionUpdateModels replaces the models of one connection.
	CapabilityModelConnectionUpdateModels = "model.connection.update_models"
	// CapabilityModelConnectionSyncCatalog fetches and caches one connection's remote model directory.
	CapabilityModelConnectionSyncCatalog = "model.connection.sync_catalog"
	// CapabilityModelBindingVerify validates one binding through the runtime adapter.
	CapabilityModelBindingVerify = "model.binding.verify"
	// CapabilityModelSlotSet assigns one model to a usage slot.
	CapabilityModelSlotSet = "model.slot.set"
)

// ConnectionDTO is the transport model of one provider connection.
type ConnectionDTO struct {
	ID               string            `json:"id"`
	WorkspaceID      string            `json:"workspace_id"`
	ProviderKey      string            `json:"provider_key"`
	VariantKey       string            `json:"variant_key"`
	ProviderName     string            `json:"provider_name"`
	VariantName      string            `json:"variant_name"`
	Name             string            `json:"name"`
	EndpointURL      string            `json:"endpoint_url"`
	HasCredential    bool              `json:"has_credential"`
	AuthType         string            `json:"auth_type"`
	ExtraHeaders     map[string]string `json:"extra_headers"`
	Enabled          bool              `json:"enabled"`
	VerifyStatus     string            `json:"verify_status"`
	LastVerifiedAtMs *int64            `json:"last_verified_at_ms"`
	LastErrorCode    *string           `json:"last_error_code"`
	ModelCount       int               `json:"model_count"`
	Revision         platform.Revision `json:"revision"`
	CreatedAtMs      int64             `json:"created_at_ms"`
	UpdatedAtMs      int64             `json:"updated_at_ms"`
}

// BindingDTO is the transport model of one model binding.
type BindingDTO struct {
	ID                string            `json:"id"`
	WorkspaceID       string            `json:"workspace_id"`
	ConnectionID      string            `json:"connection_id"`
	RemoteModelID     string            `json:"remote_model_id"`
	DisplayName       string            `json:"display_name"`
	Alias             *string           `json:"alias"`
	NativeFormats     []string          `json:"native_formats"`
	RecommendedFormat *string           `json:"recommended_format"`
	UpstreamFormat    *string           `json:"upstream_format"`
	ResolvedBaseURL   *string           `json:"resolved_base_url"`
	Capabilities      []string          `json:"capabilities"`
	SupportsTools     bool              `json:"supports_tools"`
	SupportsStream    bool              `json:"supports_stream"`
	SupportsVision    bool              `json:"supports_vision"`
	ContextWindow     int               `json:"context_window"`
	MaxOutputTokens   int               `json:"max_output_tokens"`
	VerifyStatus      string            `json:"verify_status"`
	LastVerifiedAtMs  *int64            `json:"last_verified_at_ms"`
	Revision          platform.Revision `json:"revision"`
	CreatedAtMs       int64             `json:"created_at_ms"`
	UpdatedAtMs       int64             `json:"updated_at_ms"`
}

// SlotDTO is the transport model of one usage slot.
type SlotDTO struct {
	SlotKey          string            `json:"slot_key"`
	Label            string            `json:"label"`
	ConnectionID     *string           `json:"connection_id"`
	ModelBindingID   *string           `json:"model_binding_id"`
	DisplayName      *string           `json:"display_name"`
	SupportsTools    *bool             `json:"supports_tools"`
	VerifyStatus     *string           `json:"verify_status"`
	FollowsAssistant bool              `json:"follows_assistant"`
	Revision         platform.Revision `json:"revision"`
	UpdatedAtMs      int64             `json:"updated_at_ms"`
}

// SettingsDTO is the transport model of the local model configuration.
type SettingsDTO struct {
	Connections      []ConnectionDTO           `json:"connections"`
	Bindings         []BindingDTO              `json:"bindings"`
	Slots            []SlotDTO                 `json:"slots"`
	VerificationRuns []VerificationRunDTO      `json:"verification_runs"`
	CatalogCaches    []ProviderCatalogCacheDTO `json:"catalog_caches"`
}

// VerificationRunDTO is the transport model of one explicit verification run.
type VerificationRunDTO struct {
	ID             string              `json:"id"`
	WorkspaceID    string              `json:"workspace_id"`
	ConnectionID   string              `json:"connection_id"`
	BindingID      *string             `json:"binding_id"`
	UpstreamFormat string              `json:"upstream_format"`
	Status         string              `json:"status"`
	ErrorCode      *string             `json:"error_code"`
	LatencyMs      int64               `json:"latency_ms"`
	Checks         []VerificationCheck `json:"checks"`
	CheckedAtMs    int64               `json:"checked_at_ms"`
	Revision       platform.Revision   `json:"revision"`
}

// ProviderCatalogCacheDTO is the transport model of a cached remote model list.
type ProviderCatalogCacheDTO struct {
	WorkspaceID  string            `json:"workspace_id"`
	ConnectionID string            `json:"connection_id"`
	Models       []RemoteModel     `json:"models"`
	SyncedAtMs   int64             `json:"synced_at_ms"`
	Revision     platform.Revision `json:"revision"`
}

// VerifyModelBindingResult combines the updated records with the new verification run.
type VerifyModelBindingResult struct {
	Connection ConnectionDTO      `json:"connection"`
	Binding    BindingDTO         `json:"binding"`
	Run        VerificationRunDTO `json:"run"`
}

// ProtocolDTO is the transport model of one upstream protocol.
type ProtocolDTO struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Endpoint string `json:"endpoint"`
}

// VariantDTO is the transport model of one provider variant.
type VariantDTO struct {
	Key       string        `json:"key"`
	Label     string        `json:"label"`
	Domain    string        `json:"domain"`
	Endpoint  string        `json:"endpoint"`
	Protocols []ProtocolDTO `json:"protocols"`
}

// CatalogModelDTO is the transport model of one built-in model.
type CatalogModelDTO struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Family            string   `json:"family"`
	Capabilities      []string `json:"capabilities"`
	NativeFormats     []string `json:"native_formats"`
	RecommendedFormat string   `json:"recommended_format"`
	Available         bool     `json:"available"`
	SupportsTools     bool     `json:"supports_tools"`
	SupportsStream    bool     `json:"supports_stream"`
	SupportsVision    bool     `json:"supports_vision"`
	ContextWindow     int      `json:"context_window"`
	MaxOutputTokens   int      `json:"max_output_tokens"`
}

// ProviderDTO is the transport model of one built-in provider.
type ProviderDTO struct {
	Key         string            `json:"key"`
	Name        string            `json:"name"`
	Domain      string            `json:"domain"`
	Group       string            `json:"group"`
	Mark        string            `json:"mark"`
	Description string            `json:"description"`
	KeyRequired bool              `json:"key_required"`
	Custom      bool              `json:"custom"`
	Variants    []VariantDTO      `json:"variants"`
	Models      []CatalogModelDTO `json:"models"`
}

// CatalogDTO is the transport model of the built-in provider catalog.
type CatalogDTO struct {
	Groups    []string      `json:"groups"`
	Providers []ProviderDTO `json:"providers"`
}

// RemoveConnectionResult confirms a removed connection.
type RemoveConnectionResult struct {
	ID      string `json:"id"`
	Removed bool   `json:"removed"`
}

type createConnectionInput struct {
	ProviderKey  string            `json:"provider_key"`
	VariantKey   string            `json:"variant_key"`
	Name         string            `json:"name"`
	EndpointURL  string            `json:"endpoint_url"`
	APIKey       string            `json:"api_key"`
	AuthType     string            `json:"auth_type"`
	ExtraHeaders map[string]string `json:"extra_headers"`
	Enabled      *bool             `json:"enabled"`
}

type updateConnectionInput struct {
	ConnectionID     string             `json:"connection_id"`
	ExpectedRevision platform.Revision  `json:"expected_revision"`
	Name             *string            `json:"name"`
	EndpointURL      *string            `json:"endpoint_url"`
	APIKey           *string            `json:"api_key"`
	AuthType         *string            `json:"auth_type"`
	ExtraHeaders     *map[string]string `json:"extra_headers"`
	Enabled          *bool              `json:"enabled"`
}

type removeConnectionInput struct {
	ConnectionID     string            `json:"connection_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
}

type bindingInput struct {
	RemoteModelID     string   `json:"remote_model_id"`
	DisplayName       string   `json:"display_name"`
	Alias             *string  `json:"alias"`
	NativeFormats     []string `json:"native_formats"`
	RecommendedFormat *string  `json:"recommended_format"`
	UpstreamFormat    *string  `json:"upstream_format"`
	ResolvedBaseURL   *string  `json:"resolved_base_url"`
	Capabilities      []string `json:"capabilities"`
}

type updateModelsInput struct {
	ConnectionID     string            `json:"connection_id"`
	ExpectedRevision platform.Revision `json:"expected_revision"`
	Models           []bindingInput    `json:"models"`
}

type syncCatalogInput struct {
	ConnectionID   string  `json:"connection_id"`
	UpstreamFormat *string `json:"upstream_format"`
}

type verifyBindingInput struct {
	ConnectionID   string `json:"connection_id"`
	ModelBindingID string `json:"model_binding_id"`
}

type setSlotInput struct {
	SlotKey        string  `json:"slot_key"`
	ConnectionID   *string `json:"connection_id"`
	ModelBindingID *string `json:"model_binding_id"`
}

// CapabilityDefinitions exposes local model management through the shared gateway.
func CapabilityDefinitions(service *Service) []capability.Definition {
	allowedActors := []identity.ActorType{identity.ActorUser}

	headerMapSchema := map[string]any{"type": "object", "additionalProperties": capability.StringSchema()}
	connectionSchema := capability.ObjectSchema(map[string]any{
		"id":                  capability.StringSchema(),
		"workspace_id":        capability.StringSchema(),
		"provider_key":        capability.StringSchema(),
		"variant_key":         capability.StringSchema(),
		"provider_name":       capability.StringSchema(),
		"variant_name":        capability.StringSchema(),
		"name":                capability.StringSchema(),
		"endpoint_url":        capability.StringSchema(),
		"has_credential":      capability.BooleanSchema(),
		"auth_type":           capability.StringSchema(),
		"extra_headers":       headerMapSchema,
		"enabled":             capability.BooleanSchema(),
		"verify_status":       capability.StringSchema(),
		"last_verified_at_ms": capability.NullableIntegerSchema(),
		"last_error_code":     capability.NullableStringSchema(),
		"model_count":         capability.IntegerSchema(),
		"revision":            capability.IntegerSchema(),
		"created_at_ms":       capability.IntegerSchema(),
		"updated_at_ms":       capability.IntegerSchema(),
	}, "id", "workspace_id", "provider_key", "variant_key", "provider_name", "variant_name", "name",
		"endpoint_url", "has_credential", "auth_type", "extra_headers", "enabled", "verify_status",
		"last_verified_at_ms", "last_error_code", "model_count", "revision", "created_at_ms", "updated_at_ms")
	bindingSchema := capability.ObjectSchema(map[string]any{
		"id":                  capability.StringSchema(),
		"workspace_id":        capability.StringSchema(),
		"connection_id":       capability.StringSchema(),
		"remote_model_id":     capability.StringSchema(),
		"display_name":        capability.StringSchema(),
		"alias":               capability.NullableStringSchema(),
		"native_formats":      capability.ArraySchema(capability.StringSchema()),
		"recommended_format":  capability.NullableStringSchema(),
		"upstream_format":     capability.NullableStringSchema(),
		"resolved_base_url":   capability.NullableStringSchema(),
		"capabilities":        capability.ArraySchema(capability.StringSchema()),
		"supports_tools":      capability.BooleanSchema(),
		"supports_stream":     capability.BooleanSchema(),
		"supports_vision":     capability.BooleanSchema(),
		"context_window":      capability.IntegerSchema(),
		"max_output_tokens":   capability.IntegerSchema(),
		"verify_status":       capability.StringSchema(),
		"last_verified_at_ms": capability.NullableIntegerSchema(),
		"revision":            capability.IntegerSchema(),
		"created_at_ms":       capability.IntegerSchema(),
		"updated_at_ms":       capability.IntegerSchema(),
	}, "id", "workspace_id", "connection_id", "remote_model_id", "display_name", "alias",
		"native_formats", "recommended_format", "upstream_format", "resolved_base_url",
		"capabilities", "supports_tools", "supports_stream", "supports_vision", "context_window",
		"max_output_tokens", "verify_status", "last_verified_at_ms", "revision", "created_at_ms", "updated_at_ms")
	slotSchema := capability.ObjectSchema(map[string]any{
		"slot_key":          capability.StringSchema(),
		"label":             capability.StringSchema(),
		"connection_id":     capability.NullableStringSchema(),
		"model_binding_id":  capability.NullableStringSchema(),
		"display_name":      capability.NullableStringSchema(),
		"supports_tools":    map[string]any{"type": []string{"boolean", "null"}},
		"verify_status":     capability.NullableStringSchema(),
		"follows_assistant": capability.BooleanSchema(),
		"revision":          capability.IntegerSchema(),
		"updated_at_ms":     capability.IntegerSchema(),
	}, "slot_key", "label", "connection_id", "model_binding_id", "display_name", "supports_tools",
		"verify_status", "follows_assistant", "revision", "updated_at_ms")
	verificationCheckSchema := capability.ObjectSchema(map[string]any{
		"stage":      capability.StringSchema(),
		"status":     capability.StringSchema(),
		"error_code": capability.NullableStringSchema(),
		"latency_ms": capability.IntegerSchema(),
	}, "stage", "status", "error_code", "latency_ms")
	verificationRunSchema := capability.ObjectSchema(map[string]any{
		"id":              capability.StringSchema(),
		"workspace_id":    capability.StringSchema(),
		"connection_id":   capability.StringSchema(),
		"binding_id":      capability.NullableStringSchema(),
		"upstream_format": capability.StringSchema(),
		"status":          capability.StringSchema(),
		"error_code":      capability.NullableStringSchema(),
		"latency_ms":      capability.IntegerSchema(),
		"checks":          capability.ArraySchema(verificationCheckSchema),
		"checked_at_ms":   capability.IntegerSchema(),
		"revision":        capability.IntegerSchema(),
	}, "id", "workspace_id", "connection_id", "binding_id", "upstream_format", "status",
		"error_code", "latency_ms", "checks", "checked_at_ms", "revision")
	remoteModelSchema := capability.ObjectSchema(map[string]any{
		"id":                capability.StringSchema(),
		"name":              capability.StringSchema(),
		"owned_by":          capability.StringSchema(),
		"family":            capability.StringSchema(),
		"capabilities":      capability.ArraySchema(capability.StringSchema()),
		"available":         capability.BooleanSchema(),
		"supports_tools":    capability.BooleanSchema(),
		"supports_stream":   capability.BooleanSchema(),
		"supports_vision":   capability.BooleanSchema(),
		"context_window":    capability.IntegerSchema(),
		"max_output_tokens": capability.IntegerSchema(),
	}, "id", "name", "capabilities", "available", "supports_tools", "supports_stream",
		"supports_vision", "context_window", "max_output_tokens")
	catalogCacheSchema := capability.ObjectSchema(map[string]any{
		"workspace_id":  capability.StringSchema(),
		"connection_id": capability.StringSchema(),
		"models":        capability.ArraySchema(remoteModelSchema),
		"synced_at_ms":  capability.IntegerSchema(),
		"revision":      capability.IntegerSchema(),
	}, "workspace_id", "connection_id", "models", "synced_at_ms", "revision")
	settingsSchema := capability.ObjectSchema(map[string]any{
		"connections":       capability.ArraySchema(connectionSchema),
		"bindings":          capability.ArraySchema(bindingSchema),
		"slots":             capability.ArraySchema(slotSchema),
		"verification_runs": capability.ArraySchema(verificationRunSchema),
		"catalog_caches":    capability.ArraySchema(catalogCacheSchema),
	}, "connections", "bindings", "slots", "verification_runs", "catalog_caches")
	verifyResultSchema := capability.ObjectSchema(map[string]any{
		"connection": connectionSchema,
		"binding":    bindingSchema,
		"run":        verificationRunSchema,
	}, "connection", "binding", "run")
	protocolSchema := capability.ObjectSchema(map[string]any{
		"id":       capability.StringSchema(),
		"label":    capability.StringSchema(),
		"endpoint": capability.StringSchema(),
	}, "id", "label", "endpoint")
	variantSchema := capability.ObjectSchema(map[string]any{
		"key":       capability.StringSchema(),
		"label":     capability.StringSchema(),
		"domain":    capability.StringSchema(),
		"endpoint":  capability.StringSchema(),
		"protocols": capability.ArraySchema(protocolSchema),
	}, "key", "label", "domain", "endpoint", "protocols")
	catalogModelSchema := capability.ObjectSchema(map[string]any{
		"id":                 capability.StringSchema(),
		"name":               capability.StringSchema(),
		"family":             capability.StringSchema(),
		"capabilities":       capability.ArraySchema(capability.StringSchema()),
		"native_formats":     capability.ArraySchema(capability.StringSchema()),
		"recommended_format": capability.StringSchema(),
		"available":          capability.BooleanSchema(),
		"supports_tools":     capability.BooleanSchema(),
		"supports_stream":    capability.BooleanSchema(),
		"supports_vision":    capability.BooleanSchema(),
		"context_window":     capability.IntegerSchema(),
		"max_output_tokens":  capability.IntegerSchema(),
	}, "id", "name", "family", "capabilities", "native_formats", "recommended_format",
		"available", "supports_tools", "supports_stream", "supports_vision", "context_window", "max_output_tokens")
	providerSchema := capability.ObjectSchema(map[string]any{
		"key":          capability.StringSchema(),
		"name":         capability.StringSchema(),
		"domain":       capability.StringSchema(),
		"group":        capability.StringSchema(),
		"mark":         capability.StringSchema(),
		"description":  capability.StringSchema(),
		"key_required": capability.BooleanSchema(),
		"custom":       capability.BooleanSchema(),
		"variants":     capability.ArraySchema(variantSchema),
		"models":       capability.ArraySchema(catalogModelSchema),
	}, "key", "name", "domain", "group", "mark", "description", "key_required", "custom",
		"variants", "models")
	catalogSchema := capability.ObjectSchema(map[string]any{
		"groups":    capability.ArraySchema(capability.StringSchema()),
		"providers": capability.ArraySchema(providerSchema),
	}, "groups", "providers")
	removeResultSchema := capability.ObjectSchema(map[string]any{
		"id":      capability.StringSchema(),
		"removed": capability.BooleanSchema(),
	}, "id", "removed")
	bindingsSchema := capability.ObjectSchema(map[string]any{
		"items": capability.ArraySchema(bindingSchema),
	}, "items")

	return []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name:            CapabilityModelCatalogGet,
				Title:           "Read Model Catalog",
				Description:     "Return the built-in provider, variant, and model metadata used to configure connections.",
				TargetType:      "model",
				InputSchema:     capability.ObjectSchema(map[string]any{}),
				OutputSchema:    catalogSchema,
				RequiredScope:   capability.ScopeModelRead,
				Idempotency:     capability.IdempotencyNone,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(_ context.Context, call capability.Call) (any, error) {
				return catalogDTO(), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:            CapabilityModelSettingsGet,
				Title:           "Read Model Settings",
				Description:     "Return local model connections, model bindings, and usage slot assignments.",
				TargetType:      "model",
				InputSchema:     capability.ObjectSchema(map[string]any{}),
				OutputSchema:    settingsSchema,
				RequiredScope:   capability.ScopeModelRead,
				Idempotency:     capability.IdempotencyNone,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				settings, err := service.Settings(ctx, call.Principal.WorkspaceID())
				if err != nil {
					return nil, err
				}
				return settingsDTO(settings), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityModelConnectionCreate,
				Title:       "Create Model Connection",
				Description: "Store a provider connection locally. No provider request is sent.",
				TargetType:  "model_connection",
				InputSchema: capability.ObjectSchema(map[string]any{
					"provider_key":  capability.StringSchema(),
					"variant_key":   capability.StringSchema(),
					"name":          capability.StringSchema(),
					"endpoint_url":  capability.StringSchema(),
					"api_key":       capability.StringSchema(),
					"auth_type":     capability.EnumSchema("auto", "bearer", "x-api-key", "api-key", "none"),
					"extra_headers": headerMapSchema,
					"enabled":       capability.BooleanSchema(),
				}, "provider_key"),
				OutputSchema:    connectionSchema,
				RequiredScope:   capability.ScopeModelWrite,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input createConnectionInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				connection, err := service.CreateConnection(ctx, call.Principal.WorkspaceID(), CreateConnectionInput{
					ProviderKey:  input.ProviderKey,
					VariantKey:   input.VariantKey,
					Name:         input.Name,
					EndpointURL:  input.EndpointURL,
					APIKey:       input.APIKey,
					AuthType:     AuthType(input.AuthType),
					ExtraHeaders: input.ExtraHeaders,
					Enabled:      input.Enabled,
				})
				if err != nil {
					return nil, err
				}
				return connectionDTO(connection, 0), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityModelConnectionUpdate,
				Title:       "Update Model Connection",
				Description: "Update a stored provider connection. No provider request is sent.",
				TargetType:  "model_connection",
				InputSchema: capability.ObjectSchema(map[string]any{
					"connection_id":     capability.StringSchema(),
					"expected_revision": capability.IntegerSchema(),
					"name":              capability.NullableStringSchema(),
					"endpoint_url":      capability.NullableStringSchema(),
					"api_key":           capability.NullableStringSchema(),
					"auth_type":         capability.NullableStringSchema(),
					"extra_headers":     capability.AnySchema(),
					"enabled":           capability.BooleanSchema(),
				}, "connection_id", "expected_revision"),
				OutputSchema:    connectionSchema,
				RequiredScope:   capability.ScopeModelWrite,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input updateConnectionInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				connectionID, err := platform.ParseID(input.ConnectionID)
				if err != nil {
					return nil, platform.NewValidation("connection_id", "invalid", "connection_id must be a canonical ULID")
				}
				var authType *AuthType
				if input.AuthType != nil {
					parsed := AuthType(*input.AuthType)
					authType = &parsed
				}
				connection, err := service.UpdateConnection(ctx, call.Principal.WorkspaceID(), UpdateConnectionInput{
					ConnectionID:     connectionID,
					ExpectedRevision: input.ExpectedRevision,
					Name:             input.Name,
					EndpointURL:      input.EndpointURL,
					APIKey:           input.APIKey,
					AuthType:         authType,
					ExtraHeaders:     input.ExtraHeaders,
					Enabled:          input.Enabled,
				})
				if err != nil {
					return nil, err
				}
				settings, err := service.Settings(ctx, call.Principal.WorkspaceID())
				if err != nil {
					return nil, err
				}
				return connectionDTO(connection, len(settings.BindingsForConnection(connection.ID))), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityModelConnectionRemove,
				Title:       "Remove Model Connection",
				Description: "Remove a provider connection and its model bindings from the local workspace.",
				TargetType:  "model_connection",
				InputSchema: capability.ObjectSchema(map[string]any{
					"connection_id":     capability.StringSchema(),
					"expected_revision": capability.IntegerSchema(),
				}, "connection_id", "expected_revision"),
				OutputSchema:    removeResultSchema,
				RequiredScope:   capability.ScopeModelWrite,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input removeConnectionInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				connectionID, err := platform.ParseID(input.ConnectionID)
				if err != nil {
					return nil, platform.NewValidation("connection_id", "invalid", "connection_id must be a canonical ULID")
				}
				if err := service.RemoveConnection(ctx, call.Principal.WorkspaceID(), RemoveConnectionInput{
					ConnectionID:     connectionID,
					ExpectedRevision: input.ExpectedRevision,
				}); err != nil {
					return nil, err
				}
				return RemoveConnectionResult{ID: connectionID.String(), Removed: true}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityModelConnectionUpdateModels,
				Title:       "Update Connection Models",
				Description: "Replace the model bindings of one connection without contacting the provider.",
				TargetType:  "model_connection",
				InputSchema: capability.ObjectSchema(map[string]any{
					"connection_id":     capability.StringSchema(),
					"expected_revision": capability.IntegerSchema(),
					"models": capability.ArraySchema(capability.ObjectSchema(map[string]any{
						"remote_model_id":    capability.StringSchema(),
						"display_name":       capability.StringSchema(),
						"alias":              capability.NullableStringSchema(),
						"native_formats":     capability.ArraySchema(capability.StringSchema()),
						"recommended_format": capability.NullableStringSchema(),
						"upstream_format":    capability.NullableStringSchema(),
						"resolved_base_url":  capability.NullableStringSchema(),
						"capabilities":       capability.ArraySchema(capability.StringSchema()),
					}, "remote_model_id")),
				}, "connection_id", "expected_revision", "models"),
				OutputSchema:    bindingsSchema,
				RequiredScope:   capability.ScopeModelWrite,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input updateModelsInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				connectionID, err := platform.ParseID(input.ConnectionID)
				if err != nil {
					return nil, platform.NewValidation("connection_id", "invalid", "connection_id must be a canonical ULID")
				}
				models := make([]BindingInput, 0, len(input.Models))
				for _, item := range input.Models {
					models = append(models, BindingInput{
						RemoteModelID:     item.RemoteModelID,
						DisplayName:       item.DisplayName,
						Alias:             item.Alias,
						NativeFormats:     item.NativeFormats,
						RecommendedFormat: item.RecommendedFormat,
						UpstreamFormat:    item.UpstreamFormat,
						ResolvedBaseURL:   item.ResolvedBaseURL,
						Capabilities:      item.Capabilities,
					})
				}
				bindings, err := service.UpdateModels(ctx, call.Principal.WorkspaceID(), UpdateModelsInput{
					ConnectionID:     connectionID,
					ExpectedRevision: input.ExpectedRevision,
					Models:           models,
				})
				if err != nil {
					return nil, err
				}
				items := make([]BindingDTO, 0, len(bindings))
				for _, binding := range bindings {
					items = append(items, bindingDTO(binding))
				}
				return bindingListDTO{Items: items}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityModelSlotSet,
				Title:       "Set Model Slot",
				Description: "Assign one model to a usage slot. Quick and complex slots follow the assistant slot when unset.",
				TargetType:  "model_slot",
				InputSchema: capability.ObjectSchema(map[string]any{
					"slot_key":         capability.StringSchema(),
					"connection_id":    capability.NullableStringSchema(),
					"model_binding_id": capability.NullableStringSchema(),
				}, "slot_key"),
				OutputSchema:    slotSchema,
				RequiredScope:   capability.ScopeModelWrite,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input setSlotInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				slotKey := SlotKey(input.SlotKey)
				if !slotKey.Valid() {
					return nil, platform.NewValidation("slot_key", "unsupported", "slot_key is not supported")
				}
				var connectionID *platform.ID
				if input.ConnectionID != nil {
					parsed, err := platform.ParseID(*input.ConnectionID)
					if err != nil {
						return nil, platform.NewValidation("connection_id", "invalid", "connection_id must be a canonical ULID")
					}
					connectionID = &parsed
				}
				var bindingID *platform.ID
				if input.ModelBindingID != nil {
					parsed, err := platform.ParseID(*input.ModelBindingID)
					if err != nil {
						return nil, platform.NewValidation("model_binding_id", "invalid", "model_binding_id must be a canonical ULID")
					}
					bindingID = &parsed
				}
				if _, err := service.SetSlot(ctx, call.Principal.WorkspaceID(), SetSlotInput{
					SlotKey:        slotKey,
					ConnectionID:   connectionID,
					ModelBindingID: bindingID,
				}); err != nil {
					return nil, err
				}
				settings, err := service.Settings(ctx, call.Principal.WorkspaceID())
				if err != nil {
					return nil, err
				}
				return slotDTO(slotKey, settings), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityModelConnectionSyncCatalog,
				Title:       "Sync Provider Catalog",
				Description: "Fetch the remote model directory and cache it locally for one provider connection.",
				TargetType:  "model_connection",
				InputSchema: capability.ObjectSchema(map[string]any{
					"connection_id":   capability.StringSchema(),
					"upstream_format": capability.NullableStringSchema(),
				}, "connection_id"),
				OutputSchema:    catalogCacheSchema,
				RequiredScope:   capability.ScopeModelWrite,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input syncCatalogInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				connectionID, err := platform.ParseID(input.ConnectionID)
				if err != nil {
					return nil, platform.NewValidation("connection_id", "invalid", "connection_id must be a canonical ULID")
				}
				upstreamFormat := ""
				if input.UpstreamFormat != nil {
					upstreamFormat = *input.UpstreamFormat
				}
				cache, err := service.SyncCatalog(ctx, call.Principal.WorkspaceID(), connectionID, upstreamFormat)
				if err != nil {
					return nil, err
				}
				return catalogCacheDTO(cache, ""), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityModelBindingVerify,
				Title:       "Verify Model Binding",
				Description: "Verify connectivity, streaming, and tool calling through the runtime adapter path.",
				TargetType:  "model_binding",
				InputSchema: capability.ObjectSchema(map[string]any{
					"connection_id":    capability.StringSchema(),
					"model_binding_id": capability.StringSchema(),
				}, "connection_id", "model_binding_id"),
				OutputSchema:    verifyResultSchema,
				RequiredScope:   capability.ScopeModelWrite,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input verifyBindingInput
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				connectionID, err := platform.ParseID(input.ConnectionID)
				if err != nil {
					return nil, platform.NewValidation("connection_id", "invalid", "connection_id must be a canonical ULID")
				}
				bindingID, err := platform.ParseID(input.ModelBindingID)
				if err != nil {
					return nil, platform.NewValidation("model_binding_id", "invalid", "model_binding_id must be a canonical ULID")
				}
				outcome, err := service.VerifyBinding(ctx, call.Principal.WorkspaceID(), connectionID, bindingID)
				if err != nil {
					return nil, err
				}
				settings, err := service.Settings(ctx, call.Principal.WorkspaceID())
				if err != nil {
					return nil, err
				}
				return VerifyModelBindingResult{
					Connection: connectionDTO(outcome.Connection, len(settings.BindingsForConnection(outcome.Connection.ID))),
					Binding:    bindingDTOForConnection(outcome.Binding, outcome.Connection),
					Run:        verificationRunDTO(outcome.Run),
				}, nil
			},
		},
	}
}

type bindingListDTO struct {
	Items []BindingDTO `json:"items"`
}

func catalogDTO() CatalogDTO {
	providers := catalog.Providers()
	items := make([]ProviderDTO, 0, len(providers))
	for _, provider := range providers {
		variants := make([]VariantDTO, 0, len(provider.Variants))
		for _, variant := range provider.Variants {
			protocols := make([]ProtocolDTO, 0, len(variant.Protocols))
			for _, item := range variant.Protocols {
				protocols = append(protocols, ProtocolDTO{ID: item.ID, Label: item.Label, Endpoint: item.Endpoint})
			}
			variants = append(variants, VariantDTO{
				Key:       variant.Key,
				Label:     variant.Label,
				Domain:    variant.Domain,
				Endpoint:  variant.Endpoint,
				Protocols: protocols,
			})
		}
		models := make([]CatalogModelDTO, 0, len(provider.Models))
		for _, model := range provider.Models {
			models = append(models, CatalogModelDTO{
				ID:                model.ID,
				Name:              model.Name,
				Family:            model.Family,
				Capabilities:      model.Capabilities,
				NativeFormats:     model.NativeFormats,
				RecommendedFormat: model.RecommendedFormat,
				Available:         model.Available,
				SupportsTools:     model.SupportsTools,
				SupportsStream:    model.SupportsStream,
				SupportsVision:    model.SupportsVision,
				ContextWindow:     model.ContextWindow,
				MaxOutputTokens:   model.MaxOutputTokens,
			})
		}
		items = append(items, ProviderDTO{
			Key:         provider.Key,
			Name:        provider.Name,
			Domain:      provider.Domain,
			Group:       provider.Group,
			Mark:        provider.Mark,
			Description: provider.Description,
			KeyRequired: provider.KeyRequired,
			Custom:      provider.Custom,
			Variants:    variants,
			Models:      models,
		})
	}
	return CatalogDTO{Groups: catalog.Groups(), Providers: items}
}

func settingsDTO(settings Settings) SettingsDTO {
	connectionByID := make(map[platform.ID]Connection, len(settings.Connections))
	connections := make([]ConnectionDTO, 0, len(settings.Connections))
	for _, connection := range settings.Connections {
		connectionByID[connection.ID] = connection
		bindingList := settings.BindingsForConnection(connection.ID)
		dto := connectionDTO(connection, len(bindingList))
		dto.VerifyStatus, dto.LastVerifiedAtMs = aggregateConnectionVerification(connection, bindingList)
		connections = append(connections, dto)
	}
	bindings := make([]BindingDTO, 0, len(settings.Bindings))
	for _, binding := range settings.Bindings {
		connection, _ := connectionByID[binding.ConnectionID]
		bindings = append(bindings, bindingDTOForConnection(binding, connection))
	}
	slots := make([]SlotDTO, 0, len(SlotKeys()))
	for _, key := range SlotKeys() {
		slots = append(slots, slotDTO(key, settings))
	}
	runs := make([]VerificationRunDTO, 0, len(settings.VerificationRuns))
	for _, run := range settings.VerificationRuns {
		runs = append(runs, verificationRunDTO(run))
	}
	caches := make([]ProviderCatalogCacheDTO, 0, len(settings.CatalogCaches))
	for _, cache := range settings.CatalogCaches {
		providerKey := ""
		if connection, ok := connectionByID[cache.ConnectionID]; ok {
			providerKey = connection.ProviderKey
		}
		caches = append(caches, catalogCacheDTO(cache, providerKey))
	}
	return SettingsDTO{
		Connections:      connections,
		Bindings:         bindings,
		Slots:            slots,
		VerificationRuns: runs,
		CatalogCaches:    caches,
	}
}

func connectionDTO(connection Connection, modelCount int) ConnectionDTO {
	providerName := connection.ProviderKey
	variantName := connection.VariantKey
	if provider, ok := catalog.FindProvider(connection.ProviderKey); ok {
		providerName = provider.Name
		if variant, ok := catalog.FindVariant(connection.ProviderKey, connection.VariantKey); ok {
			variantName = variant.Label
		}
	}
	headers := connection.ExtraHeaders
	if headers == nil {
		headers = map[string]string{}
	}
	return ConnectionDTO{
		ID:               connection.ID.String(),
		WorkspaceID:      connection.WorkspaceID.String(),
		ProviderKey:      connection.ProviderKey,
		VariantKey:       connection.VariantKey,
		ProviderName:     providerName,
		VariantName:      variantName,
		Name:             connection.Name,
		EndpointURL:      connection.EndpointURL,
		HasCredential:    connection.CredentialRef != nil,
		AuthType:         string(connection.AuthType),
		ExtraHeaders:     headers,
		Enabled:          connection.Enabled,
		VerifyStatus:     string(connection.VerifyStatus),
		LastVerifiedAtMs: nullableMillis(connection.LastVerifiedAt),
		LastErrorCode:    connection.LastErrorCode,
		ModelCount:       modelCount,
		Revision:         connection.Revision,
		CreatedAtMs:      platform.UnixMillis(connection.CreatedAt),
		UpdatedAtMs:      platform.UnixMillis(connection.UpdatedAt),
	}
}

func bindingDTO(binding Binding) BindingDTO {
	return bindingDTOForConnection(binding, Connection{})
}

func bindingDTOForConnection(binding Binding, connection Connection) BindingDTO {
	formats := binding.NativeFormats
	if formats == nil {
		formats = []string{}
	}
	capabilities := binding.Capabilities
	if capabilities == nil {
		capabilities = []string{}
	}
	contextWindow := binding.ContextWindow
	maxOutputTokens := binding.MaxOutputTokens
	supportsVision := binding.SupportsVision
	if connection.ID != "" {
		if metadata, ok := catalog.LookupModelMetadata(connection.ProviderKey, binding.RemoteModelID); ok {
			if len(metadata.Capabilities) > 0 {
				capabilities = append([]string(nil), metadata.Capabilities...)
			}
			if contextWindow == 0 {
				contextWindow = metadata.ContextWindow
			}
			if maxOutputTokens == 0 {
				maxOutputTokens = metadata.MaxOutputTokens
			}
			supportsVision = metadata.SupportsVision
		}
	}
	status := binding.VerifyStatus
	if connection.ID != "" {
		status = EffectiveVerifyStatus(binding, connection)
	}
	return BindingDTO{
		ID:                binding.ID.String(),
		WorkspaceID:       binding.WorkspaceID.String(),
		ConnectionID:      binding.ConnectionID.String(),
		RemoteModelID:     binding.RemoteModelID,
		DisplayName:       binding.DisplayName,
		Alias:             binding.Alias,
		NativeFormats:     formats,
		RecommendedFormat: binding.RecommendedFormat,
		UpstreamFormat:    binding.UpstreamFormat,
		ResolvedBaseURL:   binding.ResolvedBaseURL,
		Capabilities:      capabilities,
		SupportsTools:     binding.SupportsTools,
		SupportsStream:    binding.SupportsStream,
		SupportsVision:    supportsVision,
		ContextWindow:     contextWindow,
		MaxOutputTokens:   maxOutputTokens,
		VerifyStatus:      string(status),
		LastVerifiedAtMs:  nullableMillis(binding.LastVerifiedAt),
		Revision:          binding.Revision,
		CreatedAtMs:       platform.UnixMillis(binding.CreatedAt),
		UpdatedAtMs:       platform.UnixMillis(binding.UpdatedAt),
	}
}

func aggregateConnectionVerification(connection Connection, bindings []Binding) (string, *int64) {
	if len(bindings) == 0 {
		return string(VerifyStatusUnverified), nil
	}
	allVerified := true
	anyVerified := false
	anyVerifying := false
	fallback := VerifyStatusUnverified
	var latest *time.Time
	for _, binding := range bindings {
		status := EffectiveVerifyStatus(binding, connection)
		switch status {
		case VerifyStatusVerified:
			anyVerified = true
		case VerifyStatusVerifying:
			anyVerifying = true
			allVerified = false
		case VerifyStatusUnverified:
			allVerified = false
		default:
			allVerified = false
			if fallback == VerifyStatusUnverified {
				fallback = status
			}
		}
		if binding.LastVerifiedAt != nil && (latest == nil || binding.LastVerifiedAt.After(*latest)) {
			value := *binding.LastVerifiedAt
			latest = &value
		}
	}
	status := VerifyStatusUnverified
	switch {
	case allVerified:
		status = VerifyStatusVerified
	case anyVerifying:
		status = VerifyStatusVerifying
	case anyVerified:
		status = VerifyStatusUnverified
	case fallback != VerifyStatusUnverified:
		status = fallback
	}
	return string(status), nullableMillis(latest)
}

func verificationRunDTO(run VerificationRun) VerificationRunDTO {
	checks := run.Checks
	if checks == nil {
		checks = []VerificationCheck{}
	}
	var bindingID *string
	if run.BindingID != nil {
		value := run.BindingID.String()
		bindingID = &value
	}
	return VerificationRunDTO{
		ID:             run.ID.String(),
		WorkspaceID:    run.WorkspaceID.String(),
		ConnectionID:   run.ConnectionID.String(),
		BindingID:      bindingID,
		UpstreamFormat: run.UpstreamFormat,
		Status:         string(run.Status),
		ErrorCode:      run.ErrorCode,
		LatencyMs:      run.LatencyMs,
		Checks:         checks,
		CheckedAtMs:    platform.UnixMillis(run.CheckedAt),
		Revision:       run.Revision,
	}
}

func catalogCacheDTO(cache ProviderCatalogCache, providerKey string) ProviderCatalogCacheDTO {
	models := make([]RemoteModel, 0, len(cache.Models))
	for _, model := range cache.Models {
		if providerKey != "" {
			if metadata, ok := catalog.LookupModelMetadata(providerKey, model.ID); ok {
				if !metadata.Available {
					continue
				}
				model.Capabilities = append([]string(nil), metadata.Capabilities...)
				model.Available = true
				model.SupportsTools = metadata.SupportsTools
				model.SupportsStream = metadata.SupportsStream
				model.SupportsVision = metadata.SupportsVision
				model.ContextWindow = metadata.ContextWindow
				model.MaxOutputTokens = metadata.MaxOutputTokens
			} else {
				model.Available = true
			}
		}
		models = append(models, model)
	}
	return ProviderCatalogCacheDTO{
		WorkspaceID:  cache.WorkspaceID.String(),
		ConnectionID: cache.ConnectionID.String(),
		Models:       models,
		SyncedAtMs:   platform.UnixMillis(cache.SyncedAt),
		Revision:     cache.Revision,
	}
}

func slotDTO(key SlotKey, settings Settings) SlotDTO {
	own, hasOwn := settings.ResolvedSlot(key)
	assigned := hasOwn && own.ModelBindingID != nil
	dto := SlotDTO{
		SlotKey:          string(key),
		Label:            key.Label(),
		FollowsAssistant: key.FollowsAssistant() && !assigned,
	}
	assignment, ok := settings.EffectiveSlot(key)
	if !ok || assignment.ModelBindingID == nil {
		return dto
	}
	binding, ok := settings.FindBinding(*assignment.ModelBindingID)
	if !ok {
		return dto
	}
	connectionID := ""
	if assignment.ConnectionID != nil {
		connectionID = assignment.ConnectionID.String()
	}
	connection, _ := settings.FindConnection(binding.ConnectionID)
	supportsTools := binding.SupportsTools
	verifyStatus := string(EffectiveVerifyStatus(binding, connection))
	bindingID := binding.ID.String()
	displayName := binding.DisplayName
	dto.ConnectionID = &connectionID
	dto.ModelBindingID = &bindingID
	dto.DisplayName = &displayName
	dto.SupportsTools = &supportsTools
	dto.VerifyStatus = &verifyStatus
	dto.Revision = assignment.Revision
	dto.UpdatedAtMs = platform.UnixMillis(assignment.UpdatedAt)
	return dto
}

func nullableMillis(value *time.Time) *int64 {
	if value == nil {
		return nil
	}
	millis := platform.UnixMillis(*value)
	return &millis
}
