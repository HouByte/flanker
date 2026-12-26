package model

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

// CatalogSyncer reads and caches a provider's remote model catalog.
type CatalogSyncer interface {
	SyncCatalog(ctx context.Context, workspaceID, connectionID platform.ID, upstreamFormat string) (ProviderCatalogCache, error)
}

// BindingVerifier validates one binding through the runtime adapter path.
type BindingVerifier interface {
	VerifyBinding(ctx context.Context, workspaceID, connectionID, bindingID platform.ID) (VerificationOutcome, error)
}

// VerificationOutcome is the persisted result of one explicit verification.
type VerificationOutcome struct {
	Connection Connection
	Binding    Binding
	Run        VerificationRun
}

// ServiceOption configures optional upstream operations on a model service.
type ServiceOption func(*Service)

// WithProviderOperations injects catalog sync and verification operations.
func WithProviderOperations(catalogSyncer CatalogSyncer, verifier BindingVerifier) ServiceOption {
	return func(service *Service) {
		service.catalogSyncer = catalogSyncer
		service.verifier = verifier
	}
}

// Service owns the local model configuration of one workspace.
type Service struct {
	repo          Repository
	secrets       secret.Store
	ids           platform.Generator
	clock         platform.Clock
	catalogSyncer CatalogSyncer
	verifier      BindingVerifier
}

// NewService builds a model service over a repository and a credential store.
func NewService(repo Repository, secrets secret.Store, ids platform.Generator, clock platform.Clock, options ...ServiceOption) *Service {
	if ids == nil {
		ids = platform.NewULIDGenerator()
	}
	if clock == nil {
		clock = platform.SystemClock{}
	}
	service := &Service{repo: repo, secrets: secrets, ids: ids, clock: clock}
	for _, option := range options {
		if option != nil {
			option(service)
		}
	}
	return service
}

// CreateConnectionInput describes a new provider connection.
type CreateConnectionInput struct {
	ProviderKey  string
	VariantKey   string
	Name         string
	EndpointURL  string
	APIKey       string
	AuthType     AuthType
	ExtraHeaders map[string]string
	Enabled      *bool
}

// UpdateConnectionInput describes a change to one provider connection.
type UpdateConnectionInput struct {
	ConnectionID     platform.ID
	ExpectedRevision platform.Revision
	Name             *string
	EndpointURL      *string
	APIKey           *string
	AuthType         *AuthType
	ExtraHeaders     *map[string]string
	Enabled          *bool
}

// RemoveConnectionInput describes a connection removal.
type RemoveConnectionInput struct {
	ConnectionID     platform.ID
	ExpectedRevision platform.Revision
}

// BindingInput describes one model selected under a connection.
type BindingInput struct {
	RemoteModelID     string
	DisplayName       string
	Alias             *string
	NativeFormats     []string
	RecommendedFormat *string
	UpstreamFormat    *string
	ResolvedBaseURL   *string
	Capabilities      []string
}

// UpdateModelsInput describes the complete model set of one connection.
type UpdateModelsInput struct {
	ConnectionID     platform.ID
	ExpectedRevision platform.Revision
	Models           []BindingInput
}

// SetSlotInput describes the model bound to one usage slot.
type SetSlotInput struct {
	SlotKey        SlotKey
	ConnectionID   *platform.ID
	ModelBindingID *platform.ID
}

// Settings returns the complete local model configuration of a workspace.
func (s *Service) Settings(ctx context.Context, workspaceID platform.ID) (Settings, error) {
	if s == nil || s.repo == nil {
		return Settings{}, platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if !workspaceID.Valid() {
		return Settings{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	connections, err := s.repo.ListConnections(ctx, workspaceID)
	if err != nil {
		return Settings{}, err
	}
	bindings, err := s.repo.ListBindings(ctx, workspaceID)
	if err != nil {
		return Settings{}, err
	}
	slots, err := s.repo.ListSlots(ctx, workspaceID)
	if err != nil {
		return Settings{}, err
	}
	runs, err := s.repo.ListVerificationRuns(ctx, workspaceID)
	if err != nil {
		return Settings{}, err
	}
	caches, err := s.repo.ListProviderCatalogCaches(ctx, workspaceID)
	if err != nil {
		return Settings{}, err
	}
	return Settings{
		Connections:      connections,
		Bindings:         bindings,
		Slots:            slots,
		VerificationRuns: runs,
		CatalogCaches:    caches,
	}, nil
}

// CreateConnection stores one provider connection without contacting the provider.
func (s *Service) CreateConnection(ctx context.Context, workspaceID platform.ID, input CreateConnectionInput) (Connection, error) {
	if s == nil || s.repo == nil {
		return Connection{}, platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if !workspaceID.Valid() {
		return Connection{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	provider, ok := catalog.FindProvider(strings.TrimSpace(input.ProviderKey))
	if !ok {
		return Connection{}, platform.NewValidation("provider_key", "unsupported", "provider_key is not supported")
	}
	variantKey := strings.TrimSpace(input.VariantKey)
	if variantKey == "" {
		variantKey = provider.Variants[0].Key
	}
	variant, ok := catalog.FindVariant(provider.Key, variantKey)
	if !ok {
		return Connection{}, platform.NewValidation("variant_key", "unsupported", "variant_key is not supported by this provider")
	}

	endpoint := strings.TrimSpace(input.EndpointURL)
	if endpoint == "" {
		endpoint = strings.TrimSpace(variant.Endpoint)
	}
	if endpoint == "" {
		return Connection{}, platform.NewValidation("endpoint_url", "required", "endpoint_url is required for this provider")
	}

	authType := input.AuthType
	if authType == "" {
		authType = AuthTypeAuto
	}
	if !authType.Valid() {
		return Connection{}, platform.NewValidation("auth_type", "unsupported", "auth_type is not supported")
	}
	headers, err := normalizeExtraHeaders(input.ExtraHeaders)
	if err != nil {
		return Connection{}, err
	}
	apiKey := strings.TrimSpace(input.APIKey)
	if authType == AuthTypeNone && apiKey != "" {
		return Connection{}, platform.NewValidation("api_key", "forbidden", "api_key cannot be stored when auth_type is none")
	}

	existing, err := s.repo.ListConnections(ctx, workspaceID)
	if err != nil {
		return Connection{}, err
	}
	taken := make(map[string]bool, len(existing))
	for _, connection := range existing {
		taken[connection.NameKey] = true
	}

	name := strings.TrimSpace(input.Name)
	nameLocked := name != ""
	if !nameLocked {
		name = DefaultConnectionName(provider, variant, taken)
	} else {
		nameKey := NormalizeNameKey(name)
		if taken[nameKey] {
			return Connection{}, platform.NewConflict("connection_name_conflict", "another connection already uses that name")
		}
	}

	var credentialRef *string
	if apiKey != "" {
		if s.secrets == nil {
			return Connection{}, platform.NewValidation("credential", "unavailable", "credential storage is not configured")
		}
		ref, err := s.secrets.Put(ctx, workspaceID, apiKey)
		if err != nil {
			return Connection{}, err
		}
		credentialRef = &ref
	}

	now := platform.NormalizeTime(s.clock.Now())
	id, err := s.ids.NewID()
	if err != nil {
		return Connection{}, platform.NewValidation("id", "unavailable", "connection ID could not be generated")
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	connection := Connection{
		ID:            id,
		WorkspaceID:   workspaceID,
		ProviderKey:   provider.Key,
		VariantKey:    variant.Key,
		Name:          name,
		NameKey:       NormalizeNameKey(name),
		NameLocked:    nameLocked,
		EndpointURL:   endpoint,
		CredentialRef: credentialRef,
		AuthType:      authType,
		ExtraHeaders:  headers,
		Enabled:       enabled,
		VerifyStatus:  VerifyStatusUnverified,
		Revision:      platform.InitialRevision,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	created, err := s.repo.CreateConnection(ctx, CreateConnectionParams{Connection: connection})
	if err != nil && credentialRef != nil && s.secrets != nil {
		_ = s.secrets.Delete(ctx, *credentialRef)
	}
	return created, err
}

// UpdateConnection changes one provider connection with optimistic locking.
func (s *Service) UpdateConnection(ctx context.Context, workspaceID platform.ID, input UpdateConnectionInput) (Connection, error) {
	if s == nil || s.repo == nil {
		return Connection{}, platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if !workspaceID.Valid() {
		return Connection{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	connection, err := s.repo.GetConnection(ctx, workspaceID, input.ConnectionID)
	if err != nil {
		return Connection{}, err
	}
	if !input.ExpectedRevision.Valid() {
		return Connection{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if connection.Revision != input.ExpectedRevision {
		return Connection{}, platform.NewRevisionConflict(input.ExpectedRevision, connection.Revision)
	}
	originalConnection := connection
	originalBindings, err := s.connectionBindings(ctx, workspaceID, connection.ID)
	if err != nil {
		return Connection{}, err
	}

	now := platform.NormalizeTime(s.clock.Now())
	previousCredentialRef := connection.CredentialRef
	var createdCredentialRef *string
	if input.Name != nil {
		name := strings.TrimSpace(*input.Name)
		if name == "" {
			return Connection{}, platform.NewValidation("name", "required", "connection name is required")
		}
		if NormalizeNameKey(name) != connection.NameKey {
			others, err := s.repo.ListConnections(ctx, workspaceID)
			if err != nil {
				return Connection{}, err
			}
			for _, other := range others {
				if other.ID == connection.ID {
					continue
				}
				if other.NameKey == NormalizeNameKey(name) {
					return Connection{}, platform.NewConflict("connection_name_conflict", "another connection already uses that name")
				}
			}
		}
		connection.Name = name
		connection.NameKey = NormalizeNameKey(name)
		connection.NameLocked = true
	}
	if input.EndpointURL != nil {
		endpoint := strings.TrimSpace(*input.EndpointURL)
		if endpoint == "" {
			return Connection{}, platform.NewValidation("endpoint_url", "required", "endpoint_url is required")
		}
		connection.EndpointURL = endpoint
	}
	if input.AuthType != nil {
		if !input.AuthType.Valid() {
			return Connection{}, platform.NewValidation("auth_type", "unsupported", "auth_type is not supported")
		}
		connection.AuthType = *input.AuthType
	}
	if input.ExtraHeaders != nil {
		headers, err := normalizeExtraHeaders(*input.ExtraHeaders)
		if err != nil {
			return Connection{}, err
		}
		connection.ExtraHeaders = headers
	}
	apiKey := strings.TrimSpace("")
	if input.APIKey != nil {
		apiKey = strings.TrimSpace(*input.APIKey)
		if apiKey == "" {
			return Connection{}, platform.NewValidation("api_key", "required", "api_key is required")
		}
	}
	if connection.AuthType == AuthTypeNone && apiKey != "" {
		return Connection{}, platform.NewValidation("api_key", "forbidden", "api_key cannot be stored when auth_type is none")
	}
	if input.APIKey != nil {
		if s.secrets == nil {
			return Connection{}, platform.NewValidation("credential", "unavailable", "credential storage is not configured")
		}
		ref, err := s.secrets.Put(ctx, workspaceID, apiKey)
		if err != nil {
			return Connection{}, err
		}
		connection.CredentialRef = &ref
		createdCredentialRef = &ref
	} else if connection.AuthType == AuthTypeNone {
		connection.CredentialRef = nil
	}
	if input.Enabled != nil {
		if !*input.Enabled {
			if err := s.assertConnectionUnreferenced(ctx, workspaceID, connection.ID); err != nil {
				return Connection{}, err
			}
		}
		connection.Enabled = *input.Enabled
	}
	runtimeConfigChanged := connection.EndpointURL != originalConnection.EndpointURL ||
		connection.AuthType != originalConnection.AuthType ||
		!equalHeaders(connection.ExtraHeaders, originalConnection.ExtraHeaders) ||
		createdCredentialRef != nil ||
		(connection.AuthType == AuthTypeNone && originalConnection.CredentialRef != nil)
	connection.UpdatedAt = now
	connection.Revision = connection.Revision.Next()

	updated, err := s.repo.UpdateConnection(ctx, UpdateConnectionParams{
		WorkspaceID:              workspaceID,
		ConnectionID:             connection.ID,
		ExpectedRevision:         input.ExpectedRevision,
		Connection:               connection,
		ResetBindingVerification: runtimeConfigChanged,
	})
	if err != nil {
		if createdCredentialRef != nil && s.secrets != nil {
			_ = s.secrets.Delete(ctx, *createdCredentialRef)
		}
		return Connection{}, err
	}

	if runtimeConfigChanged && s.verifier != nil {
		failure := ""
		if len(originalBindings) > 0 {
			for _, binding := range originalBindings {
				outcome, verifyErr := s.verifier.VerifyBinding(ctx, workspaceID, connection.ID, binding.ID)
				if verifyErr != nil {
					failure = fmt.Sprintf("连接配置验证失败：%v", verifyErr)
					break
				}
				if outcome.Run.Status != VerifyStatusVerified {
					failure = verificationFailureMessage(binding.DisplayName, outcome.Run.Status, outcome.Run.ErrorCode)
					break
				}
			}
		} else if s.catalogSyncer != nil {
			if _, syncErr := s.catalogSyncer.SyncCatalog(ctx, workspaceID, connection.ID, ""); syncErr != nil {
				failure = fmt.Sprintf("连接配置验证失败：%v", syncErr)
			}
		}
		if failure != "" {
			rollbackAt := platform.NormalizeTime(s.clock.Now())
			if restoreErr := s.restoreConnection(ctx, workspaceID, originalConnection, rollbackAt); restoreErr != nil {
				return Connection{}, fmt.Errorf("restore model connection after verification failure: %w", restoreErr)
			}
			if len(originalBindings) > 0 {
				if restoreErr := s.restoreBindings(ctx, workspaceID, connection.ID, originalBindings, rollbackAt); restoreErr != nil {
					return Connection{}, fmt.Errorf("restore model bindings after verification failure: %w", restoreErr)
				}
			}
			if createdCredentialRef != nil && s.secrets != nil {
				_ = s.secrets.Delete(ctx, *createdCredentialRef)
			}
			return Connection{}, platform.NewValidation("connection_id", "verification_failed", failure)
		}
		current, loadErr := s.repo.GetConnection(ctx, workspaceID, connection.ID)
		if loadErr != nil {
			return Connection{}, loadErr
		}
		updated = current
	}

	if previousCredentialRef != nil && s.secrets != nil &&
		(updated.CredentialRef == nil || *previousCredentialRef != *updated.CredentialRef) {
		_ = s.secrets.Delete(ctx, *previousCredentialRef)
	}
	return updated, nil
}

// RemoveConnection tombstones one connection and its model bindings.
func (s *Service) RemoveConnection(ctx context.Context, workspaceID platform.ID, input RemoveConnectionInput) error {
	if s == nil || s.repo == nil {
		return platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if !workspaceID.Valid() {
		return platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	connection, err := s.repo.GetConnection(ctx, workspaceID, input.ConnectionID)
	if err != nil {
		return err
	}
	if !input.ExpectedRevision.Valid() {
		return platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if connection.Revision != input.ExpectedRevision {
		return platform.NewRevisionConflict(input.ExpectedRevision, connection.Revision)
	}
	if err := s.assertConnectionUnreferenced(ctx, workspaceID, connection.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteConnection(ctx, DeleteConnectionParams{
		WorkspaceID:      workspaceID,
		ConnectionID:     connection.ID,
		ExpectedRevision: input.ExpectedRevision,
		Now:              platform.NormalizeTime(s.clock.Now()),
	}); err != nil {
		return err
	}
	if connection.CredentialRef != nil && s.secrets != nil {
		_ = s.secrets.Delete(ctx, *connection.CredentialRef)
	}
	return nil
}

// UpdateModels replaces the model bindings of one connection.
//
// When provider verification is configured, newly selected or changed bindings
// are verified before the change is accepted. Any failure restores the previous
// model set and returns a validation error.
func (s *Service) UpdateModels(ctx context.Context, workspaceID platform.ID, input UpdateModelsInput) ([]Binding, error) {
	if s == nil || s.repo == nil {
		return nil, platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	connection, err := s.repo.GetConnection(ctx, workspaceID, input.ConnectionID)
	if err != nil {
		return nil, err
	}
	if !input.ExpectedRevision.Valid() {
		return nil, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	if connection.Revision != input.ExpectedRevision {
		return nil, platform.NewRevisionConflict(input.ExpectedRevision, connection.Revision)
	}
	originalConnection := connection

	all, err := s.repo.ListBindings(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]Binding, len(all))
	previousBindings := make([]Binding, 0)
	for _, binding := range all {
		if binding.ConnectionID == connection.ID {
			existing[binding.RemoteModelID] = binding
			previousBindings = append(previousBindings, binding)
		}
	}

	now := platform.NormalizeTime(s.clock.Now())
	kept := make(map[string]bool, len(input.Models))
	bindings := make([]Binding, 0, len(input.Models))
	for _, item := range input.Models {
		remoteID := strings.TrimSpace(item.RemoteModelID)
		if remoteID == "" {
			return nil, platform.NewValidation("remote_model_id", "required", "remote_model_id is required")
		}
		if kept[remoteID] {
			return nil, platform.NewConflict("model_duplicate", "the same model was selected twice")
		}
		kept[remoteID] = true

		binding, err := s.buildBinding(workspaceID, connection, item, existing[remoteID], now)
		if err != nil {
			return nil, err
		}
		bindings = append(bindings, binding)
	}

	references, err := s.repo.ReferencedBindings(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for remoteID, binding := range existing {
		if kept[remoteID] {
			continue
		}
		if refs := references[binding.ID]; len(refs) > 0 {
			return nil, platform.NewValidation(
				"models",
				"slot_in_use",
				fmt.Sprintf("模型 %s 正被「%s」使用，无法移除", binding.DisplayName, refs[0].Name),
			)
		}
	}

	saved, err := s.repo.ReplaceBindings(ctx, ReplaceBindingsParams{
		WorkspaceID:  workspaceID,
		ConnectionID: connection.ID,
		Bindings:     bindings,
		Now:          now,
	})
	if err != nil {
		return nil, err
	}
	if s.verifier == nil || len(saved) == 0 {
		return saved, nil
	}

	failures := make([]string, 0)
	for _, binding := range saved {
		previous, existed := existing[binding.RemoteModelID]
		if existed && sameBindingTarget(previous, binding) &&
			EffectiveVerifyStatus(previous, connection) == VerifyStatusVerified && previous.SupportsTools {
			continue
		}
		outcome, verifyErr := s.verifier.VerifyBinding(ctx, workspaceID, connection.ID, binding.ID)
		if verifyErr != nil {
			failures = append(failures, fmt.Sprintf("%s（验证失败）", binding.DisplayName))
			continue
		}
		if outcome.Run.Status != VerifyStatusVerified {
			failures = append(failures, verificationFailureMessage(binding.DisplayName, outcome.Run.Status, outcome.Run.ErrorCode))
		}
	}
	if len(failures) > 0 {
		rollbackAt := platform.NormalizeTime(s.clock.Now())
		if restoreErr := s.restoreBindings(ctx, workspaceID, connection.ID, previousBindings, rollbackAt); restoreErr != nil {
			return nil, fmt.Errorf("restore model bindings after verification failure: %w", restoreErr)
		}
		if restoreErr := s.restoreConnection(ctx, workspaceID, originalConnection, rollbackAt); restoreErr != nil {
			return nil, fmt.Errorf("restore model connection after verification failure: %w", restoreErr)
		}
		return nil, platform.NewValidation(
			"models",
			"verification_failed",
			fmt.Sprintf("模型验证未通过，未保存：%s", strings.Join(failures, "；")),
		)
	}

	current, err := s.connectionBindings(ctx, workspaceID, connection.ID)
	if err != nil {
		return nil, err
	}
	return current, nil
}

// SetSlot assigns one verified tool-capable model to a usage slot.
func (s *Service) SetSlot(ctx context.Context, workspaceID platform.ID, input SetSlotInput) (SlotAssignment, error) {
	if s == nil || s.repo == nil {
		return SlotAssignment{}, platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if !workspaceID.Valid() {
		return SlotAssignment{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if !input.SlotKey.Valid() {
		return SlotAssignment{}, platform.NewValidation("slot_key", "unsupported", "slot_key is not supported")
	}

	now := platform.NormalizeTime(s.clock.Now())
	if input.ModelBindingID == nil {
		return s.repo.SetSlot(ctx, SetSlotParams{
			WorkspaceID: workspaceID,
			SlotKey:     input.SlotKey,
			Now:         now,
		})
	}

	bindings, err := s.repo.ListBindings(ctx, workspaceID)
	if err != nil {
		return SlotAssignment{}, err
	}
	var selected Binding
	found := false
	for _, binding := range bindings {
		if binding.ID == *input.ModelBindingID {
			selected = binding
			found = true
			break
		}
	}
	if !found {
		return SlotAssignment{}, platform.ErrNotFound
	}
	if input.ConnectionID != nil && *input.ConnectionID != selected.ConnectionID {
		return SlotAssignment{}, platform.NewValidation(
			"model_binding_id",
			"mismatch",
			"model_binding_id does not belong to the selected connection",
		)
	}
	connection, err := s.repo.GetConnection(ctx, workspaceID, selected.ConnectionID)
	if err != nil {
		return SlotAssignment{}, err
	}
	if !connection.Enabled {
		return SlotAssignment{}, platform.NewValidation(
			"model_binding_id",
			"connection_disabled",
			fmt.Sprintf("连接「%s」已停用，无法用于「%s」", connection.Name, input.SlotKey.Label()),
		)
	}
	if EffectiveVerifyStatus(selected, connection) != VerifyStatusVerified {
		return SlotAssignment{}, platform.NewValidation(
			"model_binding_id",
			"model_not_verified",
			fmt.Sprintf("模型 %s 尚未通过验证，无法用于「%s」", selected.DisplayName, input.SlotKey.Label()),
		)
	}
	if !selected.SupportsTools {
		return SlotAssignment{}, platform.NewValidation(
			"model_binding_id",
			"tool_calling_unsupported",
			fmt.Sprintf("模型 %s 不支持工具调用，无法用于 Agent 槽位", selected.DisplayName),
		)
	}

	return s.repo.SetSlot(ctx, SetSlotParams{
		WorkspaceID:    workspaceID,
		SlotKey:        input.SlotKey,
		ConnectionID:   &selected.ConnectionID,
		ModelBindingID: &selected.ID,
		Now:            now,
	})
}

// SyncCatalog fetches and caches the remote model list for one connection.
func (s *Service) SyncCatalog(ctx context.Context, workspaceID, connectionID platform.ID, upstreamFormat string) (ProviderCatalogCache, error) {
	if s == nil || s.repo == nil {
		return ProviderCatalogCache{}, platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if s.catalogSyncer == nil {
		return ProviderCatalogCache{}, platform.NewValidation("provider", "unavailable", "provider catalog service is not configured")
	}
	if !workspaceID.Valid() || !connectionID.Valid() {
		return ProviderCatalogCache{}, platform.NewValidation("connection_id", "invalid", "workspace and connection IDs must be canonical ULIDs")
	}
	connection, err := s.repo.GetConnection(ctx, workspaceID, connectionID)
	if err != nil {
		return ProviderCatalogCache{}, err
	}
	if !connection.Enabled {
		return ProviderCatalogCache{}, platform.NewValidation("connection_id", "connection_disabled", "connection is disabled")
	}
	upstreamFormat = strings.ToLower(strings.TrimSpace(upstreamFormat))
	switch upstreamFormat {
	case "", catalog.FormatChat, catalog.FormatAnthropic, catalog.FormatGemini, catalog.FormatOllama:
	case catalog.FormatResponses:
		return ProviderCatalogCache{}, platform.NewValidation("upstream_format", "responses_unsupported", "Responses catalogs are not supported")
	default:
		return ProviderCatalogCache{}, platform.NewValidation("upstream_format", "unsupported", "upstream_format is not supported")
	}
	return s.catalogSyncer.SyncCatalog(ctx, workspaceID, connectionID, upstreamFormat)
}

// VerifyBinding validates one model through the same adapter used at runtime.
func (s *Service) VerifyBinding(ctx context.Context, workspaceID, connectionID, bindingID platform.ID) (VerificationOutcome, error) {
	if s == nil || s.repo == nil {
		return VerificationOutcome{}, platform.NewValidation("model_service", "unconfigured", "model repository is required")
	}
	if s.verifier == nil {
		return VerificationOutcome{}, platform.NewValidation("provider", "unavailable", "provider verification service is not configured")
	}
	if !workspaceID.Valid() || !connectionID.Valid() || !bindingID.Valid() {
		return VerificationOutcome{}, platform.NewValidation("model_binding_id", "invalid", "workspace, connection, and binding IDs must be canonical ULIDs")
	}
	binding, err := s.repo.GetBinding(ctx, workspaceID, bindingID)
	if err != nil {
		return VerificationOutcome{}, err
	}
	if binding.ConnectionID != connectionID {
		return VerificationOutcome{}, platform.NewValidation("model_binding_id", "mismatch", "model_binding_id does not belong to the connection")
	}
	return s.verifier.VerifyBinding(ctx, workspaceID, connectionID, bindingID)
}

// EffectiveVerifyStatus reports whether a binding is verified for the current connection revision.
func EffectiveVerifyStatus(binding Binding, _ Connection) VerifyStatus {
	if binding.VerifyStatus == VerifyStatusVerified && binding.LastVerifiedAt == nil {
		return VerifyStatusUnverified
	}
	return binding.VerifyStatus
}

func (s *Service) buildBinding(
	workspaceID platform.ID,
	connection Connection,
	item BindingInput,
	previous Binding,
	now time.Time,
) (Binding, error) {
	remoteID := strings.TrimSpace(item.RemoteModelID)
	displayName := strings.TrimSpace(item.DisplayName)
	capabilities := item.Capabilities
	nativeFormats := item.NativeFormats
	recommended := item.RecommendedFormat

	if known, ok := catalog.FindModel(connection.ProviderKey, remoteID); ok {
		if !known.Available {
			return Binding{}, platform.NewValidation("remote_model_id", "unavailable", fmt.Sprintf("模型 %s 当前不可用", remoteID))
		}
		if displayName == "" {
			displayName = known.Name
		}
		if len(capabilities) == 0 {
			capabilities = known.Capabilities
		}
		if len(nativeFormats) == 0 {
			nativeFormats = known.NativeFormats
		}
		if recommended == nil && known.RecommendedFormat != "" {
			value := known.RecommendedFormat
			recommended = &value
		}
	}
	if displayName == "" {
		displayName = remoteID
	}
	if item.Alias != nil {
		alias := strings.TrimSpace(*item.Alias)
		if alias == "" {
			item.Alias = nil
		} else {
			item.Alias = &alias
		}
	}
	if recommended != nil {
		value := strings.TrimSpace(*recommended)
		if value == "" {
			recommended = nil
		} else {
			recommended = &value
		}
	}
	if item.UpstreamFormat != nil {
		value := strings.TrimSpace(*item.UpstreamFormat)
		if value == "" {
			item.UpstreamFormat = nil
		} else {
			item.UpstreamFormat = &value
		}
	}
	if item.ResolvedBaseURL != nil {
		value := strings.TrimSpace(*item.ResolvedBaseURL)
		if value == "" {
			item.ResolvedBaseURL = nil
		} else {
			item.ResolvedBaseURL = &value
		}
	}

	supportsTools := false
	supportsStream := false
	supportsVision := false
	for _, capability := range capabilities {
		if capability == catalog.CapabilityImage {
			supportsVision = true
			break
		}
	}
	contextWindow := 0
	maxOutputTokens := 0
	if metadata, ok := catalog.LookupModelMetadata(connection.ProviderKey, remoteID); ok {
		if !metadata.Available {
			return Binding{}, platform.NewValidation("remote_model_id", "unavailable", fmt.Sprintf("模型 %s 当前不可用", remoteID))
		}
		if len(metadata.Capabilities) > 0 {
			capabilities = append([]string(nil), metadata.Capabilities...)
		}
		supportsTools = metadata.SupportsTools
		supportsStream = metadata.SupportsStream
		supportsVision = metadata.SupportsVision
		contextWindow = metadata.ContextWindow
		maxOutputTokens = metadata.MaxOutputTokens
	}

	binding := Binding{
		WorkspaceID:       workspaceID,
		ConnectionID:      connection.ID,
		RemoteModelID:     remoteID,
		DisplayName:       displayName,
		Alias:             item.Alias,
		NativeFormats:     append([]string(nil), nativeFormats...),
		RecommendedFormat: recommended,
		UpstreamFormat:    item.UpstreamFormat,
		ResolvedBaseURL:   item.ResolvedBaseURL,
		Capabilities:      append([]string(nil), capabilities...),
		SupportsTools:     supportsTools,
		SupportsStream:    supportsStream,
		SupportsVision:    supportsVision,
		ContextWindow:     contextWindow,
		MaxOutputTokens:   maxOutputTokens,
		VerifyStatus:      VerifyStatusUnverified,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if previous.ID != "" {
		binding.ID = previous.ID
		binding.Revision = previous.Revision.Next()
		binding.CreatedAt = previous.CreatedAt
		if sameBindingTarget(previous, binding) {
			binding.SupportsTools = previous.SupportsTools
			binding.SupportsStream = previous.SupportsStream
			binding.SupportsVision = previous.SupportsVision
			binding.ContextWindow = previous.ContextWindow
			binding.MaxOutputTokens = previous.MaxOutputTokens
			binding.VerifyStatus = previous.VerifyStatus
			binding.LastVerifiedAt = previous.LastVerifiedAt
		}
		return binding, nil
	}
	id, err := s.ids.NewID()
	if err != nil {
		return Binding{}, platform.NewValidation("id", "unavailable", "model binding ID could not be generated")
	}
	binding.ID = id
	binding.Revision = platform.InitialRevision
	return binding, nil
}

func sameBindingTarget(a, b Binding) bool {
	return sameStringPointer(a.UpstreamFormat, b.UpstreamFormat) &&
		sameStringPointer(a.ResolvedBaseURL, b.ResolvedBaseURL) &&
		strings.Join(a.Capabilities, "\x00") == strings.Join(b.Capabilities, "\x00")
}

func sameStringPointer(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func (s *Service) assertConnectionUnreferenced(ctx context.Context, workspaceID, connectionID platform.ID) error {
	references, err := s.repo.ReferencedBindings(ctx, workspaceID)
	if err != nil {
		return err
	}
	bindings, err := s.repo.ListBindings(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, binding := range bindings {
		if binding.ConnectionID != connectionID {
			continue
		}
		if refs := references[binding.ID]; len(refs) > 0 {
			return platform.NewValidation(
				"connection_id",
				"slot_in_use",
				fmt.Sprintf("连接正被「%s」使用，无法移除或停用", refs[0].Name),
			)
		}
	}
	return nil
}

func (s *Service) connectionBindings(ctx context.Context, workspaceID, connectionID platform.ID) ([]Binding, error) {
	bindings, err := s.repo.ListBindings(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	items := make([]Binding, 0)
	for _, binding := range bindings {
		if binding.ConnectionID == connectionID {
			items = append(items, binding)
		}
	}
	return items, nil
}

func (s *Service) restoreBindings(ctx context.Context, workspaceID, connectionID platform.ID, desired []Binding, now time.Time) error {
	current, err := s.connectionBindings(ctx, workspaceID, connectionID)
	if err != nil {
		return err
	}
	currentByRemoteID := make(map[string]Binding, len(current))
	for _, binding := range current {
		currentByRemoteID[binding.RemoteModelID] = binding
	}
	restored := make([]Binding, 0, len(desired))
	for _, binding := range desired {
		if currentBinding, ok := currentByRemoteID[binding.RemoteModelID]; ok {
			binding.ID = currentBinding.ID
			binding.CreatedAt = currentBinding.CreatedAt
			binding.Revision = currentBinding.Revision.Next()
		} else {
			id, err := s.ids.NewID()
			if err != nil {
				return platform.NewValidation("id", "unavailable", "model binding ID could not be generated")
			}
			binding.ID = id
			binding.CreatedAt = now
			binding.Revision = platform.InitialRevision
		}
		binding.UpdatedAt = now
		restored = append(restored, binding)
	}
	_, err = s.repo.ReplaceBindings(ctx, ReplaceBindingsParams{
		WorkspaceID:  workspaceID,
		ConnectionID: connectionID,
		Bindings:     restored,
		Now:          now,
	})
	return err
}

func (s *Service) restoreConnection(ctx context.Context, workspaceID platform.ID, original Connection, now time.Time) error {
	current, err := s.repo.GetConnection(ctx, workspaceID, original.ID)
	if err != nil {
		return err
	}
	restored := original
	restored.Revision = current.Revision.Next()
	restored.UpdatedAt = now
	_, err = s.repo.UpdateConnection(ctx, UpdateConnectionParams{
		WorkspaceID:      workspaceID,
		ConnectionID:     original.ID,
		ExpectedRevision: current.Revision,
		Connection:       restored,
	})
	return err
}

func verificationFailureMessage(displayName string, status VerifyStatus, code *string) string {
	reason := "验证失败"
	if code != nil {
		switch strings.TrimSpace(*code) {
		case "rate_limited":
			reason = "限流或额度不足"
		case "unauthorized", "credential_missing":
			reason = "鉴权失败或缺少 API Key"
		case "unreachable", "timeout":
			reason = "无法连接或请求超时"
		case "model_not_found":
			reason = "模型不存在"
		case "tool_calling_unsupported":
			reason = "不支持工具调用"
		case "responses_unsupported", "format_unsupported":
			reason = "当前版本不支持该模型格式"
		case "":
		default:
			reason = strings.TrimSpace(*code)
		}
	}
	if reason == "验证失败" && status != "" {
		reason = string(status)
	}
	return fmt.Sprintf("%s：%s", displayName, reason)
}

func equalHeaders(left, right map[string]string) bool {
	if len(left) != len(right) {
		return false
	}
	for key, value := range left {
		if right[key] != value {
			return false
		}
	}
	return true
}

func normalizeExtraHeaders(input map[string]string) (map[string]string, error) {
	if len(input) == 0 {
		return map[string]string{}, nil
	}
	if len(input) > 32 {
		return nil, platform.NewValidation("extra_headers", "too_many", "at most 32 extra headers are supported")
	}
	headers := make(map[string]string, len(input))
	for name, value := range input {
		trimmedName := strings.TrimSpace(name)
		if !validHeaderName(trimmedName) {
			return nil, platform.NewValidation("extra_headers", "invalid_name", "extra header name is invalid")
		}
		canonical := http.CanonicalHeaderKey(trimmedName)
		switch strings.ToLower(canonical) {
		case "authorization", "proxy-authorization", "x-api-key", "x-goog-api-key", "host", "content-length", "cookie":
			return nil, platform.NewValidation("extra_headers", "reserved_name", "credential and transport headers are managed by auth_type")
		}
		trimmedValue := strings.TrimSpace(value)
		if trimmedValue == "" || !utf8.ValidString(trimmedValue) || len(trimmedValue) > 4096 ||
			strings.ContainsAny(trimmedValue, "\r\n") {
			return nil, platform.NewValidation("extra_headers", "invalid_value", "extra header value is invalid")
		}
		if _, exists := headers[canonical]; exists {
			return nil, platform.NewValidation("extra_headers", "duplicate", "extra header names must be unique")
		}
		headers[canonical] = trimmedValue
	}
	return headers, nil
}

func validHeaderName(value string) bool {
	if value == "" {
		return false
	}
	for _, r := range value {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			continue
		}
		switch r {
		case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
			continue
		default:
			return false
		}
	}
	return true
}

// DefaultConnectionName returns the automatic name for a new provider connection.
//
// The provider name is used first, then the variant name, then a sequence number.
func DefaultConnectionName(provider catalog.Provider, variant catalog.Variant, taken map[string]bool) string {
	base := provider.Name
	if !taken[NormalizeNameKey(base)] {
		return base
	}
	withVariant := base + " · " + variant.Label
	if !taken[NormalizeNameKey(withVariant)] {
		return withVariant
	}
	for index := 2; index < 1000; index++ {
		candidate := fmt.Sprintf("%s %d", withVariant, index)
		if !taken[NormalizeNameKey(candidate)] {
			return candidate
		}
	}
	return withVariant
}
