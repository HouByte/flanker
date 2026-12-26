package core_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/model/provider"
	"github.com/HouByte/flanker/internal/secret"
)

type modelConnectionPayload struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ProviderName  string `json:"provider_name"`
	HasCredential bool   `json:"has_credential"`
	Revision      int64  `json:"revision"`
}

type modelSettingsPayload struct {
	Connections []modelConnectionPayload `json:"connections"`
	Bindings    []struct {
		ID            string `json:"id"`
		RemoteModelID string `json:"remote_model_id"`
	} `json:"bindings"`
	Slots []struct {
		SlotKey       string  `json:"slot_key"`
		DisplayName   *string `json:"display_name"`
		FollowsAssist bool    `json:"follows_assistant"`
	} `json:"slots"`
}

func TestCoreServesModelCapabilitiesWithoutNetworkAccess(t *testing.T) {
	ctx := context.Background()
	local, err := core.Open(ctx, coreTestConfig(t), core.Options{
		Secrets: secret.NewMemoryStore(),
		ModelProviderOptions: []provider.Option{
			provider.WithVerifier(fixedModelVerifier{}),
		},
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	t.Cleanup(func() {
		_ = local.Shutdown(ctx)
	})
	workspaceID := local.Principal().WorkspaceID()

	catalogResponse := invokeRaw(t, local, gateway.Request{
		RequestID:   "req_model_catalog",
		WorkspaceID: workspaceID.String(),
		Capability:  "model.catalog.get",
		Input:       json.RawMessage(`{}`),
	})
	var catalog struct {
		Groups    []string `json:"groups"`
		Providers []struct {
			Key    string `json:"key"`
			Models []struct {
				ID string `json:"id"`
			} `json:"models"`
		} `json:"providers"`
	}
	if err := json.Unmarshal(catalogResponse.Data, &catalog); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	if len(catalog.Providers) == 0 || len(catalog.Groups) == 0 {
		t.Fatalf("catalog = %+v, want providers and groups", catalog)
	}

	createResponse := invokeRaw(t, local, gateway.Request{
		RequestID:   "req_model_create",
		WorkspaceID: workspaceID.String(),
		Capability:  "model.connection.create",
		Input:       json.RawMessage(`{"provider_key":"kimi","variant_key":"cn","api_key":"sk-local-test-value"}`),
	})
	var created modelConnectionPayload
	if err := json.Unmarshal(createResponse.Data, &created); err != nil {
		t.Fatalf("decode created connection: %v", err)
	}
	if created.Name != "Kimi" || !created.HasCredential || created.Revision != 1 {
		t.Fatalf("created connection = %+v", created)
	}

	settingsResponse := invokeRaw(t, local, gateway.Request{
		RequestID:   "req_model_settings",
		WorkspaceID: workspaceID.String(),
		Capability:  "model.settings.get",
		Input:       json.RawMessage(`{}`),
	})
	var settings modelSettingsPayload
	if err := json.Unmarshal(settingsResponse.Data, &settings); err != nil {
		t.Fatalf("decode model settings: %v", err)
	}
	if len(settings.Connections) != 1 || settings.Connections[0].ID != created.ID {
		t.Fatalf("settings connections = %+v, want the created connection", settings.Connections)
	}
	if len(settings.Slots) != 3 {
		t.Fatalf("settings slots = %+v, want three usage slots", settings.Slots)
	}

	modelsResponse := invokeRaw(t, local, gateway.Request{
		RequestID:   "req_model_models",
		WorkspaceID: workspaceID.String(),
		Capability:  "model.connection.update_models",
		Input:       json.RawMessage(`{"connection_id":"` + created.ID + `","expected_revision":1,"models":[{"remote_model_id":"kimi-k3.2"}]}`),
	})
	var bindings struct {
		Items []struct {
			ID            string `json:"id"`
			RemoteModelID string `json:"remote_model_id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(modelsResponse.Data, &bindings); err != nil {
		t.Fatalf("decode bindings: %v", err)
	}
	if len(bindings.Items) != 1 || bindings.Items[0].RemoteModelID != "kimi-k3.2" {
		t.Fatalf("bindings = %+v, want the selected model", bindings.Items)
	}

	verifyResponse := invokeRaw(t, local, gateway.Request{
		RequestID:   "req_model_verify",
		WorkspaceID: workspaceID.String(),
		Capability:  "model.binding.verify",
		Input:       json.RawMessage(`{"connection_id":"` + created.ID + `","model_binding_id":"` + bindings.Items[0].ID + `"}`),
	})
	var verified struct {
		Connection struct {
			Revision int64 `json:"revision"`
		} `json:"connection"`
		Run struct {
			Status string `json:"status"`
		} `json:"run"`
	}
	if err := json.Unmarshal(verifyResponse.Data, &verified); err != nil {
		t.Fatalf("decode verification: %v", err)
	}
	if verified.Run.Status != string(model.VerifyStatusVerified) {
		t.Fatalf("verification status = %q, want verified", verified.Run.Status)
	}

	slotResponse := invokeRaw(t, local, gateway.Request{
		RequestID:   "req_model_slot",
		WorkspaceID: workspaceID.String(),
		Capability:  "model.slot.set",
		Input:       json.RawMessage(`{"slot_key":"assistant","connection_id":"` + created.ID + `","model_binding_id":"` + bindings.Items[0].ID + `"}`),
	})
	var slot struct {
		SlotKey     string  `json:"slot_key"`
		DisplayName *string `json:"display_name"`
	}
	if err := json.Unmarshal(slotResponse.Data, &slot); err != nil {
		t.Fatalf("decode slot: %v", err)
	}
	if slot.SlotKey != "assistant" || slot.DisplayName == nil {
		t.Fatalf("slot = %+v, want the assistant model", slot)
	}
	runtimeModel, err := local.ModelRuntime().ChatModelForSlot(ctx, workspaceID, model.SlotAssistant)
	if err != nil {
		t.Fatalf("ChatModelForSlot() error = %v", err)
	}
	if runtimeModel == nil {
		t.Fatal("ChatModelForSlot() returned nil")
	}

	removeInput, err := json.Marshal(map[string]any{
		"connection_id":     created.ID,
		"expected_revision": verified.Connection.Revision,
	})
	if err != nil {
		t.Fatalf("marshal remove input: %v", err)
	}
	removeResponse := local.InvokeJSON(ctx, mustEncode(t, gateway.Request{
		RequestID:   "req_model_remove",
		WorkspaceID: workspaceID.String(),
		Capability:  "model.connection.remove",
		Input:       removeInput,
	}), "req_model_remove")
	if removeResponse.Error == nil {
		t.Fatal("remove(referenced connection) error = nil, want a slot protection error")
	}
	if removeResponse.Error.Code != gateway.CodeValidationFailed {
		t.Fatalf("remove error = %+v, want a validation failure", removeResponse.Error)
	}
}

func mustEncode(t *testing.T, request gateway.Request) []byte {
	t.Helper()
	encoded, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return encoded
}

type fixedModelVerifier struct{}

func (fixedModelVerifier) Verify(_ context.Context, target einoruntime.Target) (model.VerificationResult, error) {
	return model.VerificationResult{
		Status:          model.VerifyStatusVerified,
		LatencyMs:       1,
		SupportsTools:   true,
		SupportsStream:  true,
		ResolvedBaseURL: target.BaseURL,
		Checks: []model.VerificationCheck{
			{Stage: "connectivity", Status: model.VerifyStatusVerified, LatencyMs: 1},
			{Stage: "stream", Status: model.VerifyStatusVerified, LatencyMs: 1},
			{Stage: "tool_call", Status: model.VerifyStatusVerified, LatencyMs: 1},
		},
	}, nil
}
