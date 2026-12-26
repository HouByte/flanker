package provider_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/model/catalog"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/model/provider"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

func TestMiniMaxCNLive(t *testing.T) {
	apiKey := os.Getenv("FLANKER_MINIMAX_API_KEY")
	if apiKey == "" {
		t.Skip("FLANKER_MINIMAX_API_KEY is not set")
	}
	ctx := context.Background()
	local, err := core.Open(ctx, config.Config{DataDir: t.TempDir()}, core.Options{
		Secrets: secret.NewMemoryStore(),
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = local.Shutdown(ctx) })

	createData := invokeCapability(t, local, "req_live_create", "model.connection.create", map[string]any{
		"provider_key": "minimax",
		"variant_key":  "cn",
		"api_key":      apiKey,
	})
	var connection struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	decodeJSON(t, createData, &connection)

	catalogData := invokeCapability(t, local, "req_live_catalog", "model.connection.sync_catalog", map[string]any{
		"connection_id": connection.ID,
	})
	var catalog struct {
		Models []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	decodeJSON(t, catalogData, &catalog)
	found := false
	for _, model := range catalog.Models {
		if model.ID == "MiniMax-M3" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("MiniMax catalog did not include MiniMax-M3: %+v", catalog.Models)
	}

	modelsEnvelope := invokeCapabilityEnvelope(t, local, "req_live_models", "model.connection.update_models", map[string]any{
		"connection_id":     connection.ID,
		"expected_revision": connection.Revision,
		"models": []map[string]any{{
			"remote_model_id": "MiniMax-M3",
			"upstream_format": "chat",
			"capabilities":    []string{"text"},
		}},
	})
	if modelsEnvelope.Error != nil {
		settingsData := invokeCapability(t, local, "req_live_settings", "model.settings.get", map[string]any{})
		var settings struct {
			Bindings []any `json:"bindings"`
		}
		decodeJSON(t, settingsData, &settings)
		if len(settings.Bindings) != 0 {
			t.Fatalf("failed verification persisted %d bindings", len(settings.Bindings))
		}
		t.Logf("save rejected without persistence: code=%s message=%s", modelsEnvelope.Error.Code, modelsEnvelope.Error.Message)
		return
	}
	var bindings struct {
		Items []struct {
			ID            string `json:"id"`
			VerifyStatus  string `json:"verify_status"`
			SupportsTools bool   `json:"supports_tools"`
		} `json:"items"`
	}
	decodeJSON(t, modelsEnvelope.Data, &bindings)
	if len(bindings.Items) != 1 || bindings.Items[0].VerifyStatus != "verified" || !bindings.Items[0].SupportsTools {
		t.Fatalf("auto-verified bindings = %+v", bindings.Items)
	}
	t.Log("save succeeded after automatic verification")
}

func invokeCapability(t *testing.T, local *core.Core, requestID, capability string, input any) json.RawMessage {
	t.Helper()
	envelope := invokeCapabilityEnvelope(t, local, requestID, capability, input)
	if envelope.Error != nil {
		t.Fatalf("%s error = %+v", capability, envelope.Error)
	}
	return envelope.Data
}

func invokeCapabilityEnvelope(t *testing.T, local *core.Core, requestID, capability string, input any) gateway.Envelope {
	t.Helper()
	rawInput, err := json.Marshal(input)
	if err != nil {
		t.Fatalf("marshal input: %v", err)
	}
	request := gateway.Request{
		RequestID:   requestID,
		WorkspaceID: local.Principal().WorkspaceID().String(),
		Capability:  capability,
		Input:       rawInput,
	}
	rawRequest, err := json.Marshal(request)
	if err != nil {
		t.Fatalf("marshal request: %v", err)
	}
	return local.InvokeJSON(context.Background(), rawRequest, requestID)
}

func decodeJSON(t *testing.T, raw json.RawMessage, target any) {
	t.Helper()
	if err := json.Unmarshal(raw, target); err != nil {
		t.Fatalf("decode JSON: %v (%s)", err, string(raw))
	}
}

func TestMiniMaxCNModelsCapabilityMatrixLive(t *testing.T) {
	apiKey := os.Getenv("FLANKER_MINIMAX_API_KEY")
	if apiKey == "" {
		t.Skip("FLANKER_MINIMAX_API_KEY is not set")
	}
	models := []string{
		"DeepSeek-Flash",
		"MiniMax-M4",
		"MiniMax-M3.1-Flash",
		"MiniMax-M3",
	}
	factory := einoruntime.NewFactory(nil)
	verifier := provider.NewEinoVerifier(factory)
	for index, modelID := range models {
		t.Run(modelID, func(t *testing.T) {
			result, err := verifier.Verify(context.Background(), einoruntime.Target{
				WorkspaceID:        platform.ID("01J0000000000000000000000A"),
				BindingID:          platform.ID(fmt.Sprintf("01J00000000000000000000%03d", index+1)),
				ConnectionID:       platform.ID("01J0000000000000000000000B"),
				ProviderKey:        "minimax",
				VariantKey:         "cn",
				Format:             "chat",
				BaseURL:            "https://api.minimaxi.com/v1",
				Model:              modelID,
				Credential:         apiKey,
				AuthType:           "bearer",
				BindingRevision:    1,
				ConnectionRevision: 1,
			})
			if err != nil {
				t.Fatalf("Verify() error = %v", err)
			}
			code := ""
			if result.ErrorCode != nil {
				code = *result.ErrorCode
			}
			metadata, known := catalog.LookupModelMetadata("minimax", modelID)
			t.Logf("status=%s code=%s stream=%v tools=%v latency_ms=%d", result.Status, code, result.SupportsStream, result.SupportsTools, result.LatencyMs)
			if known && !metadata.Available {
				if result.Status == "verified" {
					t.Fatalf("model %s is marked unavailable but verification passed", modelID)
				}
				return
			}
			if result.Status != "verified" || result.SupportsStream != metadata.SupportsStream || result.SupportsTools != metadata.SupportsTools {
				t.Fatalf("model %s verification = %+v, metadata = %+v", modelID, result, metadata)
			}
		})
	}
}
