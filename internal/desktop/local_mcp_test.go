package desktop

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/settings"
)

func TestLocalMCPRuntimeFollowsFeatureToggleAndReplacesKey(t *testing.T) {
	ctx := context.Background()
	cfg := config.Config{DataDir: filepath.Join(t.TempDir(), "data")}
	service, err := settings.NewService(cfg.DataDir, nil)
	if err != nil {
		t.Fatalf("settings.NewService(): %v", err)
	}
	localCore, err := openDesktopCore(cfg, nil, settings.CapabilityDefinitions(service)...)
	if err != nil {
		t.Fatalf("openDesktopCore(): %v", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = localCore.Shutdown(shutdownCtx)
	}()
	if err := localCore.Start(ctx, eventstream.DiscardSink{}); err != nil {
		t.Fatalf("core.Start(): %v", err)
	}
	principal := localCore.Principal()
	if err := service.AttachRuntime(settings.FeatureMCPServer, newLocalMCPRuntime(localCore, "127.0.0.1:0", nil)); err != nil {
		t.Fatalf("AttachRuntime(): %v", err)
	}
	if _, err := service.EnsureKey(principal); err != nil {
		t.Fatalf("EnsureKey(): %v", err)
	}

	if err := service.SetFeatureEnabled(ctx, principal, settings.FeatureMCPServer, true); err != nil {
		t.Fatalf("SetFeatureEnabled(true): %v", err)
	}
	feature := service.Snapshot(principal.WorkspaceID()).Features[0]
	if !feature.Enabled || feature.Status != settings.FeatureRunning || feature.Endpoint == "" || feature.APIKey == "" {
		t.Fatalf("enabled MCP feature = %+v", feature)
	}
	endpoint, err := url.Parse(feature.Endpoint)
	if err != nil {
		t.Fatalf("parse endpoint: %v", err)
	}
	sessionURL := "http://" + endpoint.Host + "/flanker/api/v1/session"

	assertStatus := func(key string, want int) {
		t.Helper()
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, sessionURL, nil)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if key != "" {
			request.Header.Set("X-API-Key", key)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("session request: %v", err)
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		if response.StatusCode != want {
			t.Fatalf("session status = %d, want %d", response.StatusCode, want)
		}
	}
	assertStatus(feature.APIKey, http.StatusOK)
	assertStatus("", http.StatusUnauthorized)

	// An Authorization Bearer header is not an accepted credential.
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, sessionURL, nil)
	if err != nil {
		t.Fatalf("new Authorization request: %v", err)
	}
	request.Header.Set("Authorization", "Bearer "+feature.APIKey)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("Authorization request: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusUnauthorized {
		t.Fatalf("Authorization-only status = %d, want 401", response.StatusCode)
	}

	oldKey := feature.APIKey
	if err := service.RotateFeatureKey(ctx, principal, settings.FeatureMCPServer); err != nil {
		t.Fatalf("RotateFeatureKey(): %v", err)
	}
	feature = service.Snapshot(principal.WorkspaceID()).Features[0]
	if feature.APIKey == oldKey {
		t.Fatal("API key did not rotate")
	}
	assertStatus(oldKey, http.StatusUnauthorized)
	assertStatus(feature.APIKey, http.StatusOK)

	if err := service.SetFeatureEnabled(ctx, principal, settings.FeatureMCPServer, false); err != nil {
		t.Fatalf("SetFeatureEnabled(false): %v", err)
	}
	request, err = http.NewRequestWithContext(ctx, http.MethodGet, sessionURL, nil)
	if err != nil {
		t.Fatalf("new stopped request: %v", err)
	}
	request.Header.Set("X-API-Key", feature.APIKey)
	response, err = http.DefaultClient.Do(request)
	if err == nil {
		_ = response.Body.Close()
		t.Fatalf("stopped local service still responded with status %d", response.StatusCode)
	}
}
