package einoruntime

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

// Target is the credential-bearing runtime input for one model binding.
type Target struct {
	WorkspaceID        platform.ID
	BindingID          platform.ID
	ConnectionID       platform.ID
	ProviderKey        string
	VariantKey         string
	Format             string
	BaseURL            string
	Model              string
	Credential         string
	AuthType           model.AuthType
	ExtraHeaders       map[string]string
	BindingRevision    platform.Revision
	ConnectionRevision platform.Revision
}

// ConnectionTarget is the catalog-access view of one provider connection.
type ConnectionTarget struct {
	WorkspaceID  platform.ID
	ConnectionID platform.ID
	ProviderKey  string
	Format       string
	BaseURL      string
	Credential   string
	AuthType     model.AuthType
	ExtraHeaders map[string]string
}

// Resolver loads persisted model state and injects credentials at call time.
type Resolver struct {
	repo    model.Repository
	secrets secret.Store
}

// NewResolver returns a resolver over the model repository and secret store.
func NewResolver(repo model.Repository, secrets secret.Store) *Resolver {
	return &Resolver{repo: repo, secrets: secrets}
}

// ResolveBinding returns a verified runtime target for one binding.
func (r *Resolver) ResolveBinding(ctx context.Context, workspaceID, bindingID platform.ID) (Target, error) {
	return r.resolveBinding(ctx, workspaceID, bindingID, true)
}

// ResolveCandidateBinding returns a target for explicit verification even when unverified.
func (r *Resolver) ResolveCandidateBinding(ctx context.Context, workspaceID, bindingID platform.ID) (Target, error) {
	return r.resolveBinding(ctx, workspaceID, bindingID, false)
}

// ResolveSlot resolves a usage slot, including quick/complex fallback to assistant.
func (r *Resolver) ResolveSlot(ctx context.Context, workspaceID platform.ID, slotKey model.SlotKey) (Target, error) {
	if r == nil || r.repo == nil {
		return Target{}, runtimeError("model_runtime_unconfigured", "model repository is required", false)
	}
	slots, err := r.repo.ListSlots(ctx, workspaceID)
	if err != nil {
		return Target{}, err
	}
	bindings, err := r.repo.ListBindings(ctx, workspaceID)
	if err != nil {
		return Target{}, err
	}
	settings := model.Settings{Slots: slots, Bindings: bindings}
	assignment, ok := settings.EffectiveSlot(slotKey)
	if !ok || assignment.ModelBindingID == nil {
		return Target{}, runtimeError(ErrorCodeSlotUnconfigured, fmt.Sprintf("slot %s is not configured", slotKey), false)
	}
	return r.ResolveBinding(ctx, workspaceID, *assignment.ModelBindingID)
}

// ResolveConnection returns a catalog-access target for one connection.
func (r *Resolver) ResolveConnection(ctx context.Context, workspaceID, connectionID platform.ID, requestedFormat string) (ConnectionTarget, error) {
	if r == nil || r.repo == nil {
		return ConnectionTarget{}, runtimeError("model_runtime_unconfigured", "model repository is required", false)
	}
	connection, err := r.repo.GetConnection(ctx, workspaceID, connectionID)
	if err != nil {
		return ConnectionTarget{}, err
	}
	if !connection.Enabled {
		return ConnectionTarget{}, runtimeError(ErrorCodeConnectionDisabled, "model connection is disabled", false)
	}
	format := normalizeProtocolFormat(requestedFormat)
	if format == "" {
		format = catalogFormatForConnection(connection)
	}
	baseURL, err := model.NormalizeBaseURL(connection.ProviderKey, format, connection.EndpointURL)
	if err != nil {
		return ConnectionTarget{}, err
	}
	authType, credential, err := r.authenticate(ctx, connection, format)
	if err != nil {
		return ConnectionTarget{}, err
	}
	return ConnectionTarget{
		WorkspaceID:  workspaceID,
		ConnectionID: connection.ID,
		ProviderKey:  connection.ProviderKey,
		Format:       format,
		BaseURL:      baseURL,
		Credential:   credential,
		AuthType:     authType,
		ExtraHeaders: cloneHeaders(connection.ExtraHeaders),
	}, nil
}

func (r *Resolver) resolveBinding(ctx context.Context, workspaceID, bindingID platform.ID, requireVerified bool) (Target, error) {
	if r == nil || r.repo == nil {
		return Target{}, runtimeError("model_runtime_unconfigured", "model repository is required", false)
	}
	binding, err := r.repo.GetBinding(ctx, workspaceID, bindingID)
	if err != nil {
		return Target{}, err
	}
	connection, err := r.repo.GetConnection(ctx, workspaceID, binding.ConnectionID)
	if err != nil {
		return Target{}, err
	}
	if !connection.Enabled {
		return Target{}, runtimeError(ErrorCodeConnectionDisabled, "model connection is disabled", false)
	}
	if requireVerified && model.EffectiveVerifyStatus(binding, connection) != model.VerifyStatusVerified {
		return Target{}, runtimeError(ErrorCodeModelNotVerified, "model binding is not verified", false)
	}
	format := model.EffectiveUpstreamFormat(binding)
	if !model.RuntimeFormatSupported(format) {
		return Target{}, unsupportedFormat(format)
	}
	rawBaseURL := connection.EndpointURL
	if binding.ResolvedBaseURL != nil && strings.TrimSpace(*binding.ResolvedBaseURL) != "" &&
		binding.VerifyStatus == model.VerifyStatusVerified && binding.LastVerifiedAt != nil &&
		!connection.UpdatedAt.After(*binding.LastVerifiedAt) {
		rawBaseURL = *binding.ResolvedBaseURL
	}
	baseURL, err := model.NormalizeBaseURL(connection.ProviderKey, format, rawBaseURL)
	if err != nil {
		return Target{}, err
	}
	authType, credential, err := r.authenticate(ctx, connection, format)
	if err != nil {
		return Target{}, err
	}
	return Target{
		WorkspaceID:        workspaceID,
		BindingID:          binding.ID,
		ConnectionID:       connection.ID,
		ProviderKey:        connection.ProviderKey,
		VariantKey:         connection.VariantKey,
		Format:             format,
		BaseURL:            baseURL,
		Model:              binding.RemoteModelID,
		Credential:         credential,
		AuthType:           authType,
		ExtraHeaders:       cloneHeaders(connection.ExtraHeaders),
		BindingRevision:    binding.Revision,
		ConnectionRevision: connection.Revision,
	}, nil
}

func (r *Resolver) authenticate(ctx context.Context, connection model.Connection, format string) (model.AuthType, string, error) {
	authType, err := model.ResolveAuthType(connection.AuthType, format)
	if err != nil {
		return "", "", err
	}
	if authType == model.AuthTypeNone {
		return authType, "", nil
	}
	if connection.CredentialRef == nil || strings.TrimSpace(*connection.CredentialRef) == "" {
		return "", "", runtimeError(ErrorCodeCredentialMissing, "credential is missing", false)
	}
	if r.secrets == nil {
		return "", "", runtimeError("credential_unavailable", "credential storage is unavailable", false)
	}
	value, err := r.secrets.Get(ctx, *connection.CredentialRef)
	if err != nil {
		if errors.Is(err, platform.ErrNotFound) {
			return "", "", runtimeError(ErrorCodeCredentialMissing, "credential is missing; enter the API key again", false)
		}
		return "", "", err
	}
	return authType, value, nil
}

func catalogFormatForConnection(connection model.Connection) string {
	if provider, ok := catalog.FindProvider(connection.ProviderKey); ok {
		if variant, ok := catalog.FindVariant(provider.Key, connection.VariantKey); ok {
			if strings.EqualFold(provider.Key, "ollama") {
				return catalog.FormatOllama
			}
			for _, protocol := range variant.Protocols {
				if format := normalizeProtocolFormat(protocol.ID); format != "" {
					return format
				}
			}
		}
	}
	return catalog.FormatChat
}

func normalizeProtocolFormat(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case catalog.ProtocolOpenAI, catalog.FormatChat:
		return catalog.FormatChat
	case catalog.FormatAnthropic:
		return catalog.FormatAnthropic
	case catalog.FormatGemini:
		return catalog.FormatGemini
	case catalog.FormatOllama:
		return catalog.FormatOllama
	case catalog.FormatResponses:
		return catalog.FormatResponses
	default:
		return ""
	}
}

func cloneHeaders(input map[string]string) map[string]string {
	if len(input) == 0 {
		return map[string]string{}
	}
	output := make(map[string]string, len(input))
	for key, value := range input {
		output[key] = value
	}
	return output
}
