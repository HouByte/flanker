package model

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

// Service owns the local model configuration of one workspace.
type Service struct {
	repo    Repository
	secrets secret.Store
	ids     platform.Generator
	clock   platform.Clock
}

// NewService builds a model service over a repository and a credential store.
func NewService(repo Repository, secrets secret.Store, ids platform.Generator, clock platform.Clock) *Service {
	if ids == nil {
		ids = platform.NewULIDGenerator()
	}
	if clock == nil {
		clock = platform.SystemClock{}
	}
	return &Service{repo: repo, secrets: secrets, ids: ids, clock: clock}
}

// CreateConnectionInput describes a new provider connection.
type CreateConnectionInput struct {
	ProviderKey string
	VariantKey  string
	Name        string
	EndpointURL string
	APIKey      string
	Enabled     *bool
}

// UpdateConnectionInput describes a change to one provider connection.
type UpdateConnectionInput struct {
	ConnectionID     platform.ID
	ExpectedRevision platform.Revision
	Name             *string
	EndpointURL      *string
	APIKey           *string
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
	return Settings{Connections: connections, Bindings: bindings, Slots: slots}, nil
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
	if trimmed := strings.TrimSpace(input.APIKey); trimmed != "" {
		if s.secrets == nil {
			return Connection{}, platform.NewValidation("credential", "unavailable", "credential storage is not configured")
		}
		ref, err := s.secrets.Put(ctx, workspaceID, trimmed)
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
		Enabled:       enabled,
		VerifyStatus:  VerifyStatusUnverified,
		Revision:      platform.InitialRevision,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	return s.repo.CreateConnection(ctx, CreateConnectionParams{Connection: connection})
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

	now := platform.NormalizeTime(s.clock.Now())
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
	if input.APIKey != nil {
		trimmed := strings.TrimSpace(*input.APIKey)
		if trimmed == "" {
			return Connection{}, platform.NewValidation("api_key", "required", "api_key is required")
		}
		if s.secrets == nil {
			return Connection{}, platform.NewValidation("credential", "unavailable", "credential storage is not configured")
		}
		ref, err := s.secrets.Put(ctx, workspaceID, trimmed)
		if err != nil {
			return Connection{}, err
		}
		previous := connection.CredentialRef
		connection.CredentialRef = &ref
		if previous != nil {
			_ = s.secrets.Delete(ctx, *previous)
		}
	}
	if input.Enabled != nil {
		if !*input.Enabled {
			if err := s.assertConnectionUnreferenced(ctx, workspaceID, connection.ID); err != nil {
				return Connection{}, err
			}
		}
		connection.Enabled = *input.Enabled
	}
	connection.UpdatedAt = now
	connection.Revision = connection.Revision.Next()

	return s.repo.UpdateConnection(ctx, UpdateConnectionParams{
		WorkspaceID:      workspaceID,
		ConnectionID:     connection.ID,
		ExpectedRevision: input.ExpectedRevision,
		Connection:       connection,
	})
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
	if connection.CredentialRef != nil && s.secrets != nil {
		_ = s.secrets.Delete(ctx, *connection.CredentialRef)
	}
	return s.repo.DeleteConnection(ctx, DeleteConnectionParams{
		WorkspaceID:      workspaceID,
		ConnectionID:     connection.ID,
		ExpectedRevision: input.ExpectedRevision,
		Now:              platform.NormalizeTime(s.clock.Now()),
	})
}

// UpdateModels replaces the model bindings of one connection.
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

	all, err := s.repo.ListBindings(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]Binding, len(all))
	for _, binding := range all {
		if binding.ConnectionID == connection.ID {
			existing[binding.RemoteModelID] = binding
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

	slots, err := s.repo.ListSlots(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	for remoteID, binding := range existing {
		if kept[remoteID] {
			continue
		}
		if slot, ok := slotForBinding(slots, binding.ID); ok {
			return nil, platform.NewValidation(
				"models",
				"slot_in_use",
				fmt.Sprintf("模型 %s 正被「%s」使用，无法移除", binding.DisplayName, slot.SlotKey.Label()),
			)
		}
	}

	return s.repo.ReplaceBindings(ctx, ReplaceBindingsParams{
		WorkspaceID:  workspaceID,
		ConnectionID: connection.ID,
		Bindings:     bindings,
		Now:          now,
	})
}

// SetSlot assigns one model to a usage slot.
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

	return s.repo.SetSlot(ctx, SetSlotParams{
		WorkspaceID:    workspaceID,
		SlotKey:        input.SlotKey,
		ConnectionID:   &selected.ConnectionID,
		ModelBindingID: &selected.ID,
		Now:            now,
	})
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

	binding := Binding{
		WorkspaceID:       workspaceID,
		ConnectionID:      connection.ID,
		RemoteModelID:     remoteID,
		DisplayName:       displayName,
		Alias:             item.Alias,
		NativeFormats:     nativeFormats,
		RecommendedFormat: recommended,
		UpstreamFormat:    item.UpstreamFormat,
		ResolvedBaseURL:   item.ResolvedBaseURL,
		Capabilities:      capabilities,
		VerifyStatus:      VerifyStatusUnverified,
		CreatedAt:         now,
		UpdatedAt:         now,
	}
	if previous.ID != "" {
		binding.ID = previous.ID
		binding.Revision = previous.Revision.Next()
		binding.CreatedAt = previous.CreatedAt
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

func (s *Service) assertConnectionUnreferenced(ctx context.Context, workspaceID, connectionID platform.ID) error {
	slots, err := s.repo.ListSlots(ctx, workspaceID)
	if err != nil {
		return err
	}
	for _, slot := range slots {
		if slot.ConnectionID != nil && *slot.ConnectionID == connectionID {
			return platform.NewValidation(
				"connection_id",
				"slot_in_use",
				fmt.Sprintf("连接正被「%s」使用，无法移除或停用", slot.SlotKey.Label()),
			)
		}
	}
	return nil
}

func slotForBinding(slots []SlotAssignment, bindingID platform.ID) (SlotAssignment, bool) {
	for _, slot := range slots {
		if slot.ModelBindingID != nil && *slot.ModelBindingID == bindingID {
			return slot, true
		}
	}
	return SlotAssignment{}, false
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
