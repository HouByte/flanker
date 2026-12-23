package settings

import (
	"context"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// CapabilitySettingsGet returns generic local settings and feature status.
	CapabilitySettingsGet = "settings.get"
	// CapabilitySettingsSetFeatureEnabled toggles one local feature.
	CapabilitySettingsSetFeatureEnabled = "settings.set_feature_enabled"
	// CapabilitySettingsRotateFeatureKey rotates the API key for one workspace feature.
	CapabilitySettingsRotateFeatureKey = "settings.rotate_feature_key"
)

// CapabilityDefinitions exposes local feature settings through the shared gateway.
func CapabilityDefinitions(service *Service) []capability.Definition {
	featureSchema := capability.ObjectSchema(map[string]any{
		"id":             capability.StringSchema(),
		"title":          capability.StringSchema(),
		"description":    capability.StringSchema(),
		"enabled":        capability.BooleanSchema(),
		"status":         capability.StringSchema(),
		"endpoint":       capability.StringSchema(),
		"api_key":        capability.StringSchema(),
		"can_rotate_key": capability.BooleanSchema(),
		"error":          capability.StringSchema(),
	}, "id", "title", "description", "enabled", "status", "can_rotate_key")
	snapshotSchema := capability.ObjectSchema(map[string]any{
		"features": capability.ArraySchema(featureSchema),
	}, "features")
	commandSchema := capability.ObjectSchema(map[string]any{
		"ok":         capability.BooleanSchema(),
		"feature_id": capability.StringSchema(),
	}, "ok", "feature_id")
	allowedActors := []identity.ActorType{identity.ActorUser}

	return []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name:            CapabilitySettingsGet,
				Title:           "Read Local Settings",
				Description:     "Return generic local feature toggles, runtime status, and the current Workspace API key.",
				TargetType:      "settings",
				InputSchema:     capability.ObjectSchema(map[string]any{}),
				OutputSchema:    snapshotSchema,
				RequiredScope:   capability.ScopeWorkspaceRead,
				Idempotency:     capability.IdempotencyNone,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(_ context.Context, call capability.Call) (any, error) {
				return service.Snapshot(call.Principal.WorkspaceID()), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilitySettingsSetFeatureEnabled,
				Title:       "Toggle Local Feature",
				Description: "Start or stop one local feature and persist its desired state for the current Workspace.",
				TargetType:  "settings",
				InputSchema: capability.ObjectSchema(map[string]any{
					"feature_id": capability.StringSchema(),
					"enabled":    capability.BooleanSchema(),
				}, "feature_id", "enabled"),
				OutputSchema:    commandSchema,
				RequiredScope:   capability.ScopeWorkspaceRead,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					FeatureID string `json:"feature_id"`
					Enabled   *bool  `json:"enabled"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if input.FeatureID == "" {
					return nil, platform.NewValidation("feature_id", "required", "feature_id is required")
				}
				if input.Enabled == nil {
					return nil, platform.NewValidation("enabled", "required", "enabled is required")
				}
				if err := service.SetFeatureEnabled(ctx, call.Principal, input.FeatureID, *input.Enabled); err != nil {
					return nil, err
				}
				return CommandResult{OK: true, FeatureID: input.FeatureID}, nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilitySettingsRotateFeatureKey,
				Title:       "Rotate Local API Key",
				Description: "Replace the current Workspace API key used by a local feature.",
				TargetType:  "settings",
				InputSchema: capability.ObjectSchema(map[string]any{
					"feature_id": capability.StringSchema(),
				}, "feature_id"),
				OutputSchema:    commandSchema,
				RequiredScope:   capability.ScopeWorkspaceRead,
				Idempotency:     capability.IdempotencyOptional,
				Mutating:        true,
				WorkspaceScoped: true,
				AllowedActors:   allowedActors,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					FeatureID string `json:"feature_id"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				if input.FeatureID == "" {
					return nil, platform.NewValidation("feature_id", "required", "feature_id is required")
				}
				if err := service.RotateFeatureKey(ctx, call.Principal, input.FeatureID); err != nil {
					return nil, err
				}
				return CommandResult{OK: true, FeatureID: input.FeatureID}, nil
			},
		},
	}
}
