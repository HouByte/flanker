package settings

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

type fakeRuntime struct {
	mu       sync.Mutex
	startErr error
	starts   int
	stops    int
	updates  [][2]string
}

func (f *fakeRuntime) Start(_ context.Context, _ identity.Principal, _ string, _ string) (RuntimeInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts++
	if f.startErr != nil {
		return RuntimeInfo{Status: FeatureError, Error: "服务端口不可用"}, f.startErr
	}
	return RuntimeInfo{Status: FeatureRunning, Endpoint: "http://127.0.0.1:8720/flanker/mcp"}, nil
}

func (f *fakeRuntime) Stop(_ context.Context, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.stops++
	return nil
}

func (f *fakeRuntime) UpdateKey(_ context.Context, _ string, oldKey, newKey string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.updates = append(f.updates, [2]string{oldKey, newKey})
	return nil
}

func (f *fakeRuntime) Endpoint(_ string) string {
	return "http://127.0.0.1:8720/flanker/mcp"
}

func (f *fakeRuntime) Status(_ string) RuntimeInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.startErr != nil {
		return RuntimeInfo{Status: FeatureError, Error: "服务端口不可用"}
	}
	if f.starts > f.stops {
		return RuntimeInfo{Status: FeatureRunning, Endpoint: "http://127.0.0.1:8720/flanker/mcp"}
	}
	return RuntimeInfo{Status: FeatureStopped}
}

func testPrincipal(t *testing.T) identity.Principal {
	t.Helper()
	userID, err := platform.NewULIDGeneratorWith(func() time.Time { return time.Unix(1700000001, 0).UTC() }, nil).NewID()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1700000000, 0).UTC()
	return identity.Principal{
		User: identity.User{
			ID: userID, DisplayName: "Local User", Locale: "zh-CN", Status: identity.UserActive,
			Revision: platform.InitialRevision, CreatedAt: now, UpdatedAt: now,
		},
		Actor: identity.Actor{Type: identity.ActorUser, ID: userID.String()},
	}
}

func TestServicePersistsFeatureToggleAndRotatesKey(t *testing.T) {
	dir := t.TempDir()
	principal := testPrincipal(t)
	ctx := context.Background()

	service, err := NewService(dir, nil)
	if err != nil {
		t.Fatalf("NewService(): %v", err)
	}
	key, err := service.EnsureKey()
	if err != nil {
		t.Fatalf("EnsureKey(): %v", err)
	}
	if !strings.HasPrefix(key, "flk_") || !validStoredKey(key) {
		t.Fatalf("generated API key = %q", key)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Join(dir, settingsFile))
		if err != nil {
			t.Fatalf("stat settings file: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("settings mode = %o, want 600", info.Mode().Perm())
		}
	}

	firstRuntime := &fakeRuntime{}
	if err := service.AttachRuntime(FeatureLocalService, firstRuntime); err != nil {
		t.Fatalf("AttachRuntime(): %v", err)
	}
	if err := service.Initialize(ctx, principal); err != nil {
		t.Fatalf("Initialize(): %v", err)
	}
	snapshot := service.Snapshot()
	if len(snapshot.Features) != 1 || snapshot.Features[0].ID != FeatureLocalService {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if snapshot.Features[0].Enabled || snapshot.Features[0].Status != FeatureStopped ||
		snapshot.Features[0].Endpoint != "" || snapshot.Features[0].APIKey != "" || snapshot.Features[0].CanRotateKey {
		t.Fatalf("disabled feature = %+v", snapshot.Features[0])
	}

	if err := service.SetFeatureEnabled(ctx, principal, FeatureLocalService, true); err != nil {
		t.Fatalf("SetFeatureEnabled(true): %v", err)
	}
	snapshot = service.Snapshot()
	if !snapshot.Features[0].Enabled || snapshot.Features[0].Status != FeatureRunning ||
		snapshot.Features[0].Endpoint == "" || snapshot.Features[0].APIKey != key || !snapshot.Features[0].CanRotateKey {
		t.Fatalf("enabled feature = %+v", snapshot.Features[0])
	}

	reloaded, err := NewService(dir, nil)
	if err != nil {
		t.Fatalf("reload NewService(): %v", err)
	}
	secondRuntime := &fakeRuntime{}
	if err := reloaded.AttachRuntime(FeatureLocalService, secondRuntime); err != nil {
		t.Fatalf("reloaded AttachRuntime(): %v", err)
	}
	if err := reloaded.Initialize(ctx, principal); err != nil {
		t.Fatalf("reloaded Initialize(): %v", err)
	}
	if secondRuntime.starts != 1 {
		t.Fatalf("persisted enabled feature starts = %d, want 1", secondRuntime.starts)
	}
	if err := reloaded.RotateFeatureKey(ctx, principal, FeatureLocalService); err != nil {
		t.Fatalf("RotateFeatureKey(): %v", err)
	}
	rotated := reloaded.Snapshot().Features[0].APIKey
	if rotated == key || !validStoredKey(rotated) {
		t.Fatalf("rotated key = %q", rotated)
	}
	if len(secondRuntime.updates) != 1 || secondRuntime.updates[0][0] != key || secondRuntime.updates[0][1] != rotated {
		t.Fatalf("runtime key updates = %+v", secondRuntime.updates)
	}
	if err := reloaded.SetFeatureEnabled(ctx, principal, FeatureLocalService, false); err != nil {
		t.Fatalf("SetFeatureEnabled(false): %v", err)
	}
	disabled, err := NewService(dir, nil)
	if err != nil {
		t.Fatalf("reload disabled service: %v", err)
	}
	thirdRuntime := &fakeRuntime{}
	if err := disabled.AttachRuntime(FeatureLocalService, thirdRuntime); err != nil {
		t.Fatalf("disabled AttachRuntime(): %v", err)
	}
	if err := disabled.Initialize(ctx, principal); err != nil {
		t.Fatalf("disabled Initialize(): %v", err)
	}
	if thirdRuntime.starts != 0 {
		t.Fatalf("disabled feature starts = %d, want 0", thirdRuntime.starts)
	}
}

func TestServiceMigratesLegacyMCPFeatureToggle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, settingsFile)
	if err := saveState(path, persistedState{
		Version:  stateVersion,
		Features: map[string]bool{legacyFeatureMCPServer: true},
	}); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	service, err := NewService(dir, nil)
	if err != nil {
		t.Fatalf("NewService(): %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migrated settings: %v", err)
	}
	if strings.Contains(string(raw), legacyFeatureMCPServer) {
		t.Fatalf("legacy feature id remained persisted: %s", raw)
	}
	if !strings.Contains(string(raw), FeatureLocalService) {
		t.Fatalf("migrated feature id missing: %s", raw)
	}
	principal := testPrincipal(t)
	runtime := &fakeRuntime{}
	if err := service.AttachRuntime(FeatureLocalService, runtime); err != nil {
		t.Fatalf("AttachRuntime(): %v", err)
	}
	if err := service.Initialize(context.Background(), principal); err != nil {
		t.Fatalf("Initialize(): %v", err)
	}
	if runtime.starts != 1 {
		t.Fatalf("migrated feature starts = %d, want 1", runtime.starts)
	}
	snapshot := service.Snapshot()
	if len(snapshot.Features) != 1 || snapshot.Features[0].ID != FeatureLocalService || !snapshot.Features[0].Enabled {
		t.Fatalf("migrated snapshot = %+v", snapshot)
	}
}

func TestServiceUpgradesLegacyVersionedSettings(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, settingsFile)
	legacy := `{"version":1,"features":{"mcp_server":true},"api_keys":{"workspace-1":"flk_legacy_key"}}`
	if err := os.WriteFile(path, []byte(legacy), 0o600); err != nil {
		t.Fatalf("seed legacy settings: %v", err)
	}
	service, err := NewService(dir, nil)
	if err != nil {
		t.Fatalf("NewService(): %v", err)
	}
	snapshot := service.Snapshot()
	if len(snapshot.Features) != 1 || snapshot.Features[0].ID != FeatureLocalService || !snapshot.Features[0].Enabled {
		t.Fatalf("upgraded snapshot = %+v", snapshot)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read upgraded settings: %v", err)
	}
	if strings.Contains(string(raw), `"version": 1`) {
		t.Fatalf("legacy version remained persisted: %s", raw)
	}
	if strings.Contains(string(raw), legacyFeatureMCPServer) || strings.Contains(string(raw), "api_keys") {
		t.Fatalf("legacy settings remained persisted: %s", raw)
	}
}

func TestServiceKeepsFeatureDisabledWhenRuntimeCannotStart(t *testing.T) {
	service, err := NewService(t.TempDir(), nil)
	if err != nil {
		t.Fatalf("NewService(): %v", err)
	}
	principal := testPrincipal(t)
	if err := service.AttachRuntime(FeatureLocalService, &fakeRuntime{startErr: errors.New("address already in use")}); err != nil {
		t.Fatalf("AttachRuntime(): %v", err)
	}
	err = service.SetFeatureEnabled(context.Background(), principal, FeatureLocalService, true)
	if err == nil {
		t.Fatal("SetFeatureEnabled(true) succeeded when runtime failed")
	}
	snapshot := service.Snapshot()
	if snapshot.Features[0].Enabled {
		t.Fatalf("failed feature was persisted as enabled: %+v", snapshot.Features[0])
	}
}
