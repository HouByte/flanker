package provider_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/model/provider"
	"github.com/HouByte/flanker/internal/secret"
)

func TestProviderServiceSyncsAndPersistsCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/models" {
			http.NotFound(writer, request)
			return
		}
		if request.Header.Get("Authorization") != "Bearer test-key" {
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write([]byte(`{"data":[{"id":"MiniMax-M3","owned_by":"minimax"}]}`))
	}))
	defer server.Close()

	ctx := context.Background()
	local, err := core.Open(ctx, config.Config{DataDir: t.TempDir()}, core.Options{
		Secrets: secret.NewMemoryStore(),
		ModelProviderOptions: []provider.Option{
			provider.WithHTTPClient(server.Client()),
		},
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = local.Shutdown(ctx) })

	createData := invokeCapability(t, local, "req_sync_create", "model.connection.create", map[string]any{
		"provider_key": "minimax",
		"variant_key":  "cn",
		"endpoint_url": server.URL + "/v1",
		"api_key":      "test-key",
	})
	var created struct {
		ID string `json:"id"`
	}
	decodeJSON(t, createData, &created)

	syncData := invokeCapability(t, local, "req_sync_catalog", "model.connection.sync_catalog", map[string]any{
		"connection_id": created.ID,
	})
	var cache struct {
		ConnectionID string `json:"connection_id"`
		Models       []struct {
			ID string `json:"id"`
		} `json:"models"`
	}
	decodeJSON(t, syncData, &cache)
	if cache.ConnectionID != created.ID || len(cache.Models) != 1 || cache.Models[0].ID != "MiniMax-M3" {
		t.Fatalf("synced cache = %+v", cache)
	}

	settingsData := invokeCapability(t, local, "req_sync_settings", "model.settings.get", map[string]any{})
	var settings struct {
		CatalogCaches []struct {
			ConnectionID string `json:"connection_id"`
		} `json:"catalog_caches"`
	}
	decodeJSON(t, settingsData, &settings)
	if len(settings.CatalogCaches) != 1 || settings.CatalogCaches[0].ConnectionID != created.ID {
		t.Fatalf("persisted catalog caches = %+v", settings.CatalogCaches)
	}
}

type fixedVerifier struct {
	result model.VerificationResult
}

func (v fixedVerifier) Verify(_ context.Context, target einoruntime.Target) (model.VerificationResult, error) {
	if v.result.ResolvedBaseURL == "" {
		v.result.ResolvedBaseURL = target.BaseURL
	}
	return v.result, nil
}

func TestProviderServicePersistsFailedVerification(t *testing.T) {
	rateLimited := einoruntime.ErrorCodeRateLimited
	verifier := fixedVerifier{result: model.VerificationResult{
		Status:    model.VerifyStatusFailed,
		ErrorCode: &rateLimited,
		LatencyMs: 17,
		Checks: []model.VerificationCheck{{
			Stage:     "connectivity",
			Status:    model.VerifyStatusFailed,
			ErrorCode: &rateLimited,
			LatencyMs: 17,
		}},
	}}
	ctx := context.Background()
	local, err := core.Open(ctx, config.Config{DataDir: t.TempDir()}, core.Options{
		Secrets: secret.NewMemoryStore(),
		ModelProviderOptions: []provider.Option{
			provider.WithVerifier(verifier),
		},
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = local.Shutdown(ctx) })

	createData := invokeCapability(t, local, "req_verify_create", "model.connection.create", map[string]any{
		"provider_key": "minimax",
		"variant_key":  "cn",
		"api_key":      "test-key",
	})
	var connection struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	decodeJSON(t, createData, &connection)
	updateEnvelope := invokeCapabilityEnvelope(t, local, "req_verify_models", "model.connection.update_models", map[string]any{
		"connection_id":     connection.ID,
		"expected_revision": connection.Revision,
		"models": []map[string]any{{
			"remote_model_id": "MiniMax-M3",
			"upstream_format": "chat",
		}},
	})
	if updateEnvelope.Error == nil || updateEnvelope.Error.Code != gateway.CodeValidationFailed {
		t.Fatalf("update_models error = %+v, want verification validation failure", updateEnvelope.Error)
	}

	settingsData := invokeCapability(t, local, "req_verify_settings", "model.settings.get", map[string]any{})
	var settings struct {
		Connections []struct {
			VerifyStatus string `json:"verify_status"`
		} `json:"connections"`
		Bindings         []any `json:"bindings"`
		VerificationRuns []struct {
			Status    string `json:"status"`
			ErrorCode string `json:"error_code"`
		} `json:"verification_runs"`
	}
	decodeJSON(t, settingsData, &settings)
	if len(settings.Connections) != 1 || len(settings.Bindings) != 0 {
		t.Fatalf("failed save persisted records: connections=%d bindings=%d", len(settings.Connections), len(settings.Bindings))
	}
	if len(settings.VerificationRuns) != 0 {
		t.Fatalf("failed save must roll back verification history: %+v", settings.VerificationRuns)
	}
	if updateEnvelope.Error.Message == "" {
		t.Fatal("failed save must expose the failing model and reason in the error response")
	}
}

func TestProviderServiceMarksResponsesUnsupportedWithoutCallingVerifier(t *testing.T) {
	called := false
	verifier := funcVerifier(func(context.Context, einoruntime.Target) (model.VerificationResult, error) {
		called = true
		return model.VerificationResult{}, nil
	})
	ctx := context.Background()
	local, err := core.Open(ctx, config.Config{DataDir: t.TempDir()}, core.Options{
		Secrets: secret.NewMemoryStore(),
		ModelProviderOptions: []provider.Option{
			provider.WithVerifier(verifier),
		},
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = local.Shutdown(ctx) })
	createData := invokeCapability(t, local, "req_resp_create", "model.connection.create", map[string]any{
		"provider_key": "openai",
		"variant_key":  "standard",
		"api_key":      "test-key",
	})
	var connection struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	decodeJSON(t, createData, &connection)
	updateEnvelope := invokeCapabilityEnvelope(t, local, "req_resp_models", "model.connection.update_models", map[string]any{
		"connection_id":     connection.ID,
		"expected_revision": connection.Revision,
		"models": []map[string]any{{
			"remote_model_id": "gpt-5.6-luna",
			"upstream_format": "responses",
		}},
	})
	if updateEnvelope.Error == nil || updateEnvelope.Error.Code != gateway.CodeValidationFailed {
		t.Fatalf("responses update error = %+v, want validation failure", updateEnvelope.Error)
	}
	settingsData := invokeCapability(t, local, "req_resp_settings", "model.settings.get", map[string]any{})
	var settings struct {
		Bindings         []any `json:"bindings"`
		VerificationRuns []struct {
			Status    string `json:"status"`
			ErrorCode string `json:"error_code"`
		} `json:"verification_runs"`
	}
	decodeJSON(t, settingsData, &settings)
	if len(settings.Bindings) != 0 {
		t.Fatalf("unsupported Responses binding was persisted: %+v", settings.Bindings)
	}
	if len(settings.VerificationRuns) != 0 {
		t.Fatalf("unsupported Responses save must roll back verification history: %+v", settings.VerificationRuns)
	}
	if called {
		t.Fatal("verifier was called for unsupported Responses format")
	}
}

type mutableVerifier struct {
	result model.VerificationResult
}

func (v *mutableVerifier) Verify(_ context.Context, target einoruntime.Target) (model.VerificationResult, error) {
	result := v.result
	if result.ResolvedBaseURL == "" {
		result.ResolvedBaseURL = target.BaseURL
	}
	return result, nil
}

func TestConnectionUpdateAutoVerifiesAndRollsBackSettings(t *testing.T) {
	verifier := &mutableVerifier{result: model.VerificationResult{
		Status:         model.VerifyStatusVerified,
		LatencyMs:      5,
		SupportsTools:  true,
		SupportsStream: true,
	}}
	ctx := context.Background()
	local, err := core.Open(ctx, config.Config{DataDir: t.TempDir()}, core.Options{
		Secrets: secret.NewMemoryStore(),
		ModelProviderOptions: []provider.Option{
			provider.WithVerifier(verifier),
		},
	})
	if err != nil {
		t.Fatalf("core.Open() error = %v", err)
	}
	t.Cleanup(func() { _ = local.Shutdown(ctx) })

	createData := invokeCapability(t, local, "req_update_create", "model.connection.create", map[string]any{
		"provider_key": "minimax",
		"variant_key":  "cn",
		"api_key":      "test-key",
	})
	var created struct {
		ID       string `json:"id"`
		Revision int64  `json:"revision"`
	}
	decodeJSON(t, createData, &created)
	invokeCapability(t, local, "req_update_models", "model.connection.update_models", map[string]any{
		"connection_id":     created.ID,
		"expected_revision": created.Revision,
		"models": []map[string]any{{
			"remote_model_id": "MiniMax-M3",
			"upstream_format": "chat",
		}},
	})

	settingsData := invokeCapability(t, local, "req_update_settings1", "model.settings.get", map[string]any{})
	var before struct {
		Connections []struct {
			EndpointURL string `json:"endpoint_url"`
			Revision    int64  `json:"revision"`
		} `json:"connections"`
	}
	decodeJSON(t, settingsData, &before)
	if len(before.Connections) != 1 {
		t.Fatalf("connections = %+v", before.Connections)
	}

	rateLimited := einoruntime.ErrorCodeRateLimited
	verifier.result = model.VerificationResult{
		Status:    model.VerifyStatusFailed,
		ErrorCode: &rateLimited,
		LatencyMs: 5,
		Checks: []model.VerificationCheck{{
			Stage:     "connectivity",
			Status:    model.VerifyStatusFailed,
			ErrorCode: &rateLimited,
			LatencyMs: 5,
		}},
	}
	updateEnvelope := invokeCapabilityEnvelope(t, local, "req_update_connection", "model.connection.update", map[string]any{
		"connection_id":     created.ID,
		"expected_revision": before.Connections[0].Revision,
		"endpoint_url":      "https://api.minimaxi.com/v2",
	})
	if updateEnvelope.Error == nil || updateEnvelope.Error.Code != gateway.CodeValidationFailed {
		t.Fatalf("connection update error = %+v, want automatic verification failure", updateEnvelope.Error)
	}

	settingsData = invokeCapability(t, local, "req_update_settings2", "model.settings.get", map[string]any{})
	var after struct {
		Connections []struct {
			EndpointURL string `json:"endpoint_url"`
			Revision    int64  `json:"revision"`
		} `json:"connections"`
		Bindings []struct {
			VerifyStatus  string `json:"verify_status"`
			SupportsTools bool   `json:"supports_tools"`
		} `json:"bindings"`
	}
	decodeJSON(t, settingsData, &after)
	if len(after.Connections) != 1 || after.Connections[0].EndpointURL != before.Connections[0].EndpointURL ||
		after.Connections[0].Revision != before.Connections[0].Revision {
		t.Fatalf("failed connection update was not rolled back: before=%+v after=%+v", before.Connections, after.Connections)
	}
	if len(after.Bindings) != 1 || after.Bindings[0].VerifyStatus != string(model.VerifyStatusVerified) || !after.Bindings[0].SupportsTools {
		t.Fatalf("bindings after rollback = %+v", after.Bindings)
	}
}

type funcVerifier func(context.Context, einoruntime.Target) (model.VerificationResult, error)

func (f funcVerifier) Verify(ctx context.Context, target einoruntime.Target) (model.VerificationResult, error) {
	return f(ctx, target)
}
