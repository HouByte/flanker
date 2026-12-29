package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/settings"
)

func TestDesktopSettingsCapabilitiesDriveLocalServiceLifecycle(t *testing.T) {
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
		_ = service.Close(shutdownCtx)
		_ = localCore.Shutdown(shutdownCtx)
	}()
	if err := localCore.Start(ctx, eventstream.DiscardSink{}); err != nil {
		t.Fatalf("core.Start(): %v", err)
	}
	if _, err := service.EnsureKey(); err != nil {
		t.Fatalf("EnsureKey(): %v", err)
	}
	if err := service.AttachRuntime(settings.FeatureLocalService, newLocalServiceRuntime(localCore, "127.0.0.1:0", nil)); err != nil {
		t.Fatalf("AttachRuntime(): %v", err)
	}
	app := newApp(localCore, nil)
	sequence := 0
	invoke := func(capabilityName string, input any) gateway.Envelope {
		t.Helper()
		sequence++
		request, err := json.Marshal(map[string]any{
			"request_id": fmt.Sprintf("req_settings_%d", sequence),
			"capability": capabilityName,
			"input":      input,
		})
		if err != nil {
			t.Fatalf("marshal request: %v", err)
		}
		var envelope gateway.Envelope
		if err := json.Unmarshal([]byte(app.Invoke(string(request))), &envelope); err != nil {
			t.Fatalf("decode envelope: %v", err)
		}
		if envelope.Error != nil {
			t.Fatalf("%s error = %+v", capabilityName, envelope.Error)
		}
		return envelope
	}
	readSettings := func() settings.Snapshot {
		t.Helper()
		var snapshot settings.Snapshot
		envelope := invoke(settings.CapabilitySettingsGet, map[string]any{})
		if err := json.Unmarshal(envelope.Data, &snapshot); err != nil {
			t.Fatalf("decode settings: %v", err)
		}
		return snapshot
	}

	before := readSettings()
	if len(before.Features) != 1 || before.Features[0].Enabled ||
		before.Features[0].APIKey != "" || before.Features[0].Endpoint != "" {
		t.Fatalf("initial settings = %+v", before)
	}
	invoke(settings.CapabilitySettingsSetFeatureEnabled, map[string]any{
		"feature_id": settings.FeatureLocalService,
		"enabled":    true,
	})
	enabled := readSettings()
	if !enabled.Features[0].Enabled || enabled.Features[0].Status != settings.FeatureRunning ||
		enabled.Features[0].Endpoint == "" || enabled.Features[0].APIKey == "" {
		t.Fatalf("enabled settings = %+v", enabled)
	}
	endpoint, err := url.Parse(enabled.Features[0].Endpoint)
	if err != nil {
		t.Fatalf("parse endpoint: %v", err)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+endpoint.Host+"/flanker/api/v1/session", nil)
	if err != nil {
		t.Fatalf("new session request: %v", err)
	}
	request.Header.Set("X-API-Key", enabled.Features[0].APIKey)
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("local service session request: %v", err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("local service session status = %d, want 200", response.StatusCode)
	}
	portalRequest, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+endpoint.Host+"/portal/", nil)
	if err != nil {
		t.Fatalf("new portal request: %v", err)
	}
	portalResponse, err := http.DefaultClient.Do(portalRequest)
	if err != nil {
		t.Fatalf("portal request while local service enabled: %v", err)
	}
	_, _ = io.Copy(io.Discard, portalResponse.Body)
	_ = portalResponse.Body.Close()
	if portalResponse.StatusCode != http.StatusOK {
		t.Fatalf("portal status = %d, want 200", portalResponse.StatusCode)
	}
	oldKey := enabled.Features[0].APIKey
	invoke(settings.CapabilitySettingsRotateFeatureKey, map[string]any{
		"feature_id": settings.FeatureLocalService,
	})
	rotated := readSettings()
	if rotated.Features[0].APIKey == oldKey || !rotated.Features[0].Enabled {
		t.Fatalf("rotated settings = %+v", rotated)
	}
	invoke(settings.CapabilitySettingsSetFeatureEnabled, map[string]any{
		"feature_id": settings.FeatureLocalService,
		"enabled":    false,
	})
	disabled := readSettings()
	if disabled.Features[0].Enabled || disabled.Features[0].Status != settings.FeatureStopped ||
		disabled.Features[0].APIKey != "" || disabled.Features[0].Endpoint != "" {
		t.Fatalf("disabled settings = %+v", disabled)
	}
	stoppedClient := &http.Client{Timeout: 500 * time.Millisecond}
	if stoppedResponse, err := stoppedClient.Get("http://" + endpoint.Host + "/portal/"); err == nil {
		_ = stoppedResponse.Body.Close()
		t.Fatalf("portal remained reachable after local service stopped: status %d", stoppedResponse.StatusCode)
	}
	invoke(settings.CapabilitySettingsSetFeatureEnabled, map[string]any{
		"feature_id": settings.FeatureLocalService,
		"enabled":    true,
	})
	reenabled := readSettings()
	reenabledEndpoint, err := url.Parse(reenabled.Features[0].Endpoint)
	if err != nil {
		t.Fatalf("parse re-enabled endpoint: %v", err)
	}
	restoredResponse, err := http.Get("http://" + reenabledEndpoint.Host + "/portal/")
	if err != nil {
		t.Fatalf("portal request after local service re-enabled: %v", err)
	}
	_, _ = io.Copy(io.Discard, restoredResponse.Body)
	_ = restoredResponse.Body.Close()
	if restoredResponse.StatusCode != http.StatusOK {
		t.Fatalf("restored portal status = %d, want 200", restoredResponse.StatusCode)
	}
}
