package einoruntime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

type resolverRepo struct {
	model.Repository
	connections []model.Connection
	bindings    []model.Binding
	slots       []model.SlotAssignment
}

func (r *resolverRepo) ListConnections(context.Context) ([]model.Connection, error) {
	return r.connections, nil
}

func (r *resolverRepo) GetConnection(_ context.Context, connectionID platform.ID) (model.Connection, error) {
	for _, connection := range r.connections {
		if connection.ID == connectionID {
			return connection, nil
		}
	}
	return model.Connection{}, platform.ErrNotFound
}

func (r *resolverRepo) ListBindings(context.Context) ([]model.Binding, error) {
	return r.bindings, nil
}

func (r *resolverRepo) GetBinding(_ context.Context, bindingID platform.ID) (model.Binding, error) {
	for _, binding := range r.bindings {
		if binding.ID == bindingID {
			return binding, nil
		}
	}
	return model.Binding{}, platform.ErrNotFound
}

func (r *resolverRepo) ListSlots(context.Context) ([]model.SlotAssignment, error) {
	return r.slots, nil
}

func TestResolverFailureSemantics(t *testing.T) {
	connectionID := platform.ID("01J0000000000000000000000B")
	bindingID := platform.ID("01J0000000000000000000000C")
	verifiedAt := time.UnixMilli(1000).UTC()
	baseConnection := model.Connection{
		ID:           connectionID,
		ProviderKey:  "minimax",
		VariantKey:   "cn",
		EndpointURL:  "https://api.minimaxi.com/v1/chat/completions",
		AuthType:     model.AuthTypeAuto,
		Enabled:      true,
		VerifyStatus: model.VerifyStatusVerified,
		UpdatedAt:    verifiedAt,
	}
	baseBinding := model.Binding{
		ID:                bindingID,
		ConnectionID:      connectionID,
		RemoteModelID:     "MiniMax-M3",
		UpstreamFormat:    stringPointer(catalog.FormatChat),
		RecommendedFormat: stringPointer(catalog.FormatChat),
		NativeFormats:     []string{catalog.FormatChat},
		VerifyStatus:      model.VerifyStatusVerified,
		LastVerifiedAt:    &verifiedAt,
	}
	assistant := model.SlotAssignment{
		SlotKey:        model.SlotAssistant,
		ConnectionID:   &connectionID,
		ModelBindingID: &bindingID,
	}

	tests := []struct {
		name          string
		connection    model.Connection
		binding       model.Binding
		slots         []model.SlotAssignment
		secrets       secret.Store
		wantErrorCode string
	}{
		{
			name:          "slot unconfigured",
			connection:    baseConnection,
			binding:       baseBinding,
			wantErrorCode: ErrorCodeSlotUnconfigured,
		},
		{
			name:          "connection disabled",
			connection:    withEnabled(baseConnection, false),
			binding:       baseBinding,
			slots:         []model.SlotAssignment{assistant},
			wantErrorCode: ErrorCodeConnectionDisabled,
		},
		{
			name:          "binding unverified",
			connection:    baseConnection,
			binding:       withVerifyStatus(baseBinding, model.VerifyStatusUnverified),
			slots:         []model.SlotAssignment{assistant},
			wantErrorCode: ErrorCodeModelNotVerified,
		},
		{
			name:          "credential missing",
			connection:    baseConnection,
			binding:       baseBinding,
			slots:         []model.SlotAssignment{assistant},
			wantErrorCode: ErrorCodeCredentialMissing,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			repo := &resolverRepo{
				connections: []model.Connection{test.connection},
				bindings:    []model.Binding{test.binding},
				slots:       test.slots,
			}
			resolver := NewResolver(repo, test.secrets)
			_, err := resolver.ResolveSlot(context.Background(), model.SlotAssistant)
			if err == nil {
				t.Fatal("ResolveSlot() error = nil, want failure")
			}
			var runtimeErr *Error
			if !errors.As(err, &runtimeErr) || runtimeErr.Code != test.wantErrorCode {
				t.Fatalf("ResolveSlot() error = %v, want code %s", err, test.wantErrorCode)
			}
		})
	}
}

func TestResolverBuildsVerifiedTargetWithSecret(t *testing.T) {
	connectionID := platform.ID("01J0000000000000000000000B")
	bindingID := platform.ID("01J0000000000000000000000C")
	verifiedAt := time.UnixMilli(1000).UTC()
	secrets := secret.NewMemoryStore()
	ref, err := secrets.Put(context.Background(), "runtime-key")
	if err != nil {
		t.Fatalf("Put() error = %v", err)
	}
	repo := &resolverRepo{
		connections: []model.Connection{{
			ID:            connectionID,
			ProviderKey:   "minimax",
			VariantKey:    "cn",
			EndpointURL:   "https://api.minimaxi.com/v1/chat/completions",
			CredentialRef: &ref,
			AuthType:      model.AuthTypeAuto,
			Enabled:       true,
			VerifyStatus:  model.VerifyStatusVerified,
			UpdatedAt:     verifiedAt,
		}},
		bindings: []model.Binding{{
			ID:                bindingID,
			ConnectionID:      connectionID,
			RemoteModelID:     "MiniMax-M3",
			UpstreamFormat:    stringPointer(catalog.FormatChat),
			RecommendedFormat: stringPointer(catalog.FormatChat),
			NativeFormats:     []string{catalog.FormatChat},
			VerifyStatus:      model.VerifyStatusVerified,
			LastVerifiedAt:    &verifiedAt,
		}},
		slots: []model.SlotAssignment{{
			SlotKey:        model.SlotAssistant,
			ConnectionID:   &connectionID,
			ModelBindingID: &bindingID,
		}},
	}
	target, err := NewResolver(repo, secrets).ResolveSlot(context.Background(), model.SlotQuick)
	if err != nil {
		t.Fatalf("ResolveSlot(quick fallback) error = %v", err)
	}
	if target.BaseURL != "https://api.minimaxi.com/v1" || target.Model != "MiniMax-M3" ||
		target.Credential != "runtime-key" || target.AuthType != model.AuthTypeBearer {
		t.Fatalf("target = %+v", target)
	}
}

func stringPointer(value string) *string {
	return &value
}

func withEnabled(connection model.Connection, enabled bool) model.Connection {
	connection.Enabled = enabled
	return connection
}

func withVerifyStatus(binding model.Binding, status model.VerifyStatus) model.Binding {
	binding.VerifyStatus = status
	return binding
}
