package settings

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"sync"

	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	// FeatureLocalService is the shared local HTTP service toggle.
	FeatureLocalService = "local_service"

	legacyFeatureMCPServer = "mcp_server"

	stateVersion   = 2
	settingsFile   = "settings.json"
	apiKeyPrefix   = "flk_"
	apiKeyBytes    = 32
	maxAPIKeyBytes = 512
)

// Feature status visible to the settings UI.
type FeatureStatus string

const (
	// FeatureStopped means the feature is disabled or not running.
	FeatureStopped FeatureStatus = "stopped"
	// FeatureRunning means the local runtime is active.
	FeatureRunning FeatureStatus = "running"
	// FeatureError means the runtime could not start or stopped unexpectedly.
	FeatureError FeatureStatus = "error"
)

// RuntimeInfo is the transport-safe state returned by a local feature runtime.
type RuntimeInfo struct {
	Status   FeatureStatus
	Endpoint string
	Error    string
}

// Runtime starts and stops local features on behalf of the settings service.
type Runtime interface {
	Start(ctx context.Context, principal identity.Principal, featureID, apiKey string) (RuntimeInfo, error)
	Stop(ctx context.Context, featureID string) error
	UpdateKey(ctx context.Context, featureID, oldKey, newKey string) error
	Status(featureID string) RuntimeInfo
	Endpoint(featureID string) string
}

// FeatureView is one generic settings row returned to the Wails client.
type FeatureView struct {
	ID           string        `json:"id"`
	Title        string        `json:"title"`
	Description  string        `json:"description"`
	Enabled      bool          `json:"enabled"`
	Status       FeatureStatus `json:"status"`
	Endpoint     string        `json:"endpoint,omitempty"`
	APIKey       string        `json:"api_key,omitempty"`
	CanRotateKey bool          `json:"can_rotate_key"`
	Error        string        `json:"error,omitempty"`
}

// Snapshot is the current settings view.
type Snapshot struct {
	Features []FeatureView `json:"features"`
}

// CommandResult confirms a non-secret settings mutation.
type CommandResult struct {
	OK        bool   `json:"ok"`
	FeatureID string `json:"feature_id"`
}

type featureDefinition struct {
	id          string
	title       string
	description string
	managesKey  bool
}

var featureCatalog = []featureDefinition{
	{
		id:          FeatureLocalService,
		title:       "本地服务",
		description: "主窗口打开时自动启动，关闭时自动停止。",
		managesKey:  true,
	},
}

type persistedState struct {
	Version  int             `json:"version"`
	Features map[string]bool `json:"features"`
	APIKey   string          `json:"api_key,omitempty"`
}

// Service owns local feature settings and the local API key.
type Service struct {
	mu       sync.Mutex
	path     string
	logger   *slog.Logger
	state    persistedState
	runtimes map[string]Runtime
	errors   map[string]string
}

// NewService loads persisted local feature settings from dataDir.
func NewService(dataDir string, logger *slog.Logger) (*Service, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, errors.New("settings data directory is required")
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	path := filepath.Join(dataDir, settingsFile)
	state, upgraded, err := loadState(path)
	if err != nil {
		return nil, err
	}
	if upgraded {
		// Persist the upgraded state so legacy keys never survive a restart.
		if err := saveState(path, state); err != nil {
			logger.Warn("persist upgraded settings failed", "error", err)
		}
	}
	return &Service{
		path:     path,
		logger:   logger,
		state:    state,
		runtimes: make(map[string]Runtime),
		errors:   make(map[string]string),
	}, nil
}

// AttachRuntime installs one local runtime for a registered feature.
func (s *Service) AttachRuntime(featureID string, runtime Runtime) error {
	if s == nil {
		return errors.New("settings service is nil")
	}
	if _, ok := findFeature(featureID); !ok {
		return platform.NewValidation("feature_id", "unknown", "feature is not registered")
	}
	if runtime == nil {
		return errors.New("feature runtime is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.runtimes[featureID] = runtime
	return nil
}

// EnsureKey returns the local API key, generating and persisting one if needed.
func (s *Service) EnsureKey() (string, error) {
	if s == nil {
		return "", errors.New("settings service is nil")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureKeyLocked()
}

// Initialize starts all persisted enabled features for the local principal.
func (s *Service) Initialize(ctx context.Context, principal identity.Principal) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.ensureKeyLocked(); err != nil {
		return err
	}
	var failures []error
	for _, definition := range featureCatalog {
		if !s.state.Features[definition.id] {
			continue
		}
		if err := s.startFeatureLocked(ctx, principal, definition); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", definition.id, err))
		}
	}
	return errors.Join(failures...)
}

// Close stops all running local feature runtimes without changing persisted toggles.
func (s *Service) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var failures []error
	for _, definition := range featureCatalog {
		runtime := s.runtimes[definition.id]
		if runtime == nil {
			continue
		}
		if err := runtime.Stop(ctx, definition.id); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", definition.id, err))
		}
	}
	return errors.Join(failures...)
}

// Snapshot returns the current settings view.
func (s *Service) Snapshot() Snapshot {
	if s == nil {
		return Snapshot{Features: []FeatureView{}}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	features := make([]FeatureView, 0, len(featureCatalog))
	for _, definition := range featureCatalog {
		enabled := s.state.Features[definition.id]
		view := FeatureView{
			ID:           definition.id,
			Title:        definition.title,
			Description:  definition.description,
			Enabled:      enabled,
			Status:       FeatureStopped,
			CanRotateKey: definition.managesKey && enabled,
		}
		if definition.managesKey && enabled {
			view.APIKey = s.state.APIKey
		}
		if enabled {
			if runtime := s.runtimes[definition.id]; runtime != nil {
				view.Endpoint = runtime.Endpoint(definition.id)
			}
			status, endpoint, message := s.statusLocked(definition.id)
			view.Status = status
			if endpoint != "" {
				view.Endpoint = endpoint
			}
			view.Error = message
		}
		features = append(features, view)
	}
	return Snapshot{Features: features}
}

// SetFeatureEnabled starts or stops one registered feature and persists the desired state.
func (s *Service) SetFeatureEnabled(
	ctx context.Context,
	principal identity.Principal,
	featureID string,
	enabled bool,
) error {
	if s == nil {
		return errors.New("settings service is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	definition, ok := findFeature(featureID)
	if !ok {
		return platform.NewValidation("feature_id", "unknown", "feature is not registered")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.ensureKeyLocked(); err != nil {
		return err
	}
	if enabled {
		if s.state.Features[featureID] && s.statusLockedValue(featureID) == FeatureRunning {
			return nil
		}
		if err := s.startFeatureLocked(ctx, principal, definition); err != nil {
			return err
		}
		if err := s.persistFeatureLocked(featureID, true); err != nil {
			if runtime := s.runtimes[definition.id]; runtime != nil {
				_ = runtime.Stop(ctx, definition.id)
			}
			return err
		}
		return nil
	}
	if runtime := s.runtimes[definition.id]; runtime != nil {
		if err := runtime.Stop(ctx, definition.id); err != nil {
			return err
		}
	}
	delete(s.errors, featureID)
	return s.persistFeatureLocked(featureID, false)
}

// RotateFeatureKey generates and activates a new API key for one local feature.
func (s *Service) RotateFeatureKey(
	ctx context.Context,
	principal identity.Principal,
	featureID string,
) error {
	if s == nil {
		return errors.New("settings service is nil")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	definition, ok := findFeature(featureID)
	if !ok {
		return platform.NewValidation("feature_id", "unknown", "feature is not registered")
	}
	if !definition.managesKey {
		return platform.NewValidation("feature_id", "unsupported", "feature does not manage an API key")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	oldKey, err := s.ensureKeyLocked()
	if err != nil {
		return err
	}
	newKey, err := generateAPIKey()
	if err != nil {
		return err
	}
	if s.state.Features[featureID] {
		if runtime := s.runtimes[featureID]; runtime != nil {
			if err := runtime.UpdateKey(ctx, featureID, oldKey, newKey); err != nil {
				return err
			}
		}
	}
	previous := s.state.APIKey
	s.state.APIKey = newKey
	if err := saveState(s.path, s.state); err != nil {
		s.state.APIKey = previous
		if s.state.Features[featureID] {
			if runtime := s.runtimes[featureID]; runtime != nil {
				_ = runtime.UpdateKey(ctx, featureID, newKey, oldKey)
			}
		}
		return err
	}
	return nil
}

func (s *Service) startFeatureLocked(ctx context.Context, principal identity.Principal, definition featureDefinition) error {
	key := s.state.APIKey
	runtime := s.runtimes[definition.id]
	if runtime == nil {
		message := "local feature runtime is unavailable"
		s.errors[definition.id] = message
		return errors.New(message)
	}
	info, err := runtime.Start(ctx, principal, definition.id, key)
	message := ""
	if err != nil {
		message = info.Error
		if message == "" {
			message = "local feature could not start"
		}
		s.errors[definition.id] = message
		s.logger.Error("local feature start failed", "feature_id", definition.id, "error", err)
		return platform.NewValidation("enabled", "start_failed", message)
	}
	delete(s.errors, definition.id)
	return nil
}

func (s *Service) statusLocked(featureID string) (FeatureStatus, string, string) {
	if message := s.errors[featureID]; message != "" {
		return FeatureError, "", message
	}
	runtime := s.runtimes[featureID]
	if runtime == nil {
		return FeatureError, "", "local feature runtime is unavailable"
	}
	info := runtime.Status(featureID)
	if info.Status == "" {
		info.Status = FeatureStopped
	}
	if info.Status == FeatureError && info.Error == "" {
		info.Error = "local feature stopped unexpectedly"
	}
	return info.Status, info.Endpoint, info.Error
}

func (s *Service) statusLockedValue(featureID string) FeatureStatus {
	status, _, _ := s.statusLocked(featureID)
	return status
}

func (s *Service) persistFeatureLocked(featureID string, enabled bool) error {
	previous, existed := s.state.Features[featureID]
	s.state.Features[featureID] = enabled
	if err := saveState(s.path, s.state); err != nil {
		if existed {
			s.state.Features[featureID] = previous
		} else {
			delete(s.state.Features, featureID)
		}
		return err
	}
	return nil
}

func (s *Service) ensureKeyLocked() (string, error) {
	if validStoredKey(s.state.APIKey) {
		return s.state.APIKey, nil
	}
	generated, err := generateAPIKey()
	if err != nil {
		return "", err
	}
	s.state.APIKey = generated
	if err := saveState(s.path, s.state); err != nil {
		s.state.APIKey = ""
		return "", err
	}
	return generated, nil
}

func findFeature(featureID string) (featureDefinition, bool) {
	for _, definition := range featureCatalog {
		if definition.id == featureID {
			return definition, true
		}
	}
	return featureDefinition{}, false
}

func generateAPIKey() (string, error) {
	raw := make([]byte, apiKeyBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generate API key: %w", err)
	}
	return apiKeyPrefix + base64.RawURLEncoding.EncodeToString(raw), nil
}

func validStoredKey(key string) bool {
	if key == "" || len(key) > maxAPIKeyBytes {
		return false
	}
	for _, r := range key {
		if r > 0x7e || r < 0x21 {
			return false
		}
	}
	return true
}

func defaultState() persistedState {
	return persistedState{
		Version:  stateVersion,
		Features: make(map[string]bool),
	}
}

// loadState reads persisted settings and reports whether the on-disk state needs an upgrade.
func loadState(path string) (persistedState, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaultState(), false, nil
	}
	if err != nil {
		return persistedState{}, false, fmt.Errorf("read settings: %w", err)
	}
	if goruntime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			return persistedState{}, false, fmt.Errorf("secure settings file: %w", err)
		}
	}
	var decoded struct {
		Version  int               `json:"version"`
		Features map[string]bool   `json:"features"`
		APIKey   string            `json:"api_key"`
		APIKeys  map[string]string `json:"api_keys"`
	}
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return persistedState{}, false, fmt.Errorf("decode settings: %w", err)
	}
	if decoded.Version != 1 && decoded.Version != stateVersion {
		return persistedState{}, false, fmt.Errorf("unsupported settings version %d", decoded.Version)
	}
	if decoded.Features == nil {
		decoded.Features = make(map[string]bool)
	}
	upgraded := decoded.Version != stateVersion
	if enabled, ok := decoded.Features[legacyFeatureMCPServer]; ok {
		if _, exists := decoded.Features[FeatureLocalService]; !exists {
			decoded.Features[FeatureLocalService] = enabled
		}
		delete(decoded.Features, legacyFeatureMCPServer)
		upgraded = true
	}
	if decoded.APIKey != "" && !validStoredKey(decoded.APIKey) {
		return persistedState{}, false, errors.New("settings contain an invalid API key")
	}
	if decoded.APIKey == "" && len(decoded.APIKeys) > 0 {
		for _, key := range decoded.APIKeys {
			if validStoredKey(key) {
				decoded.APIKey = key
				break
			}
		}
	}
	return persistedState{Version: stateVersion, Features: decoded.Features, APIKey: decoded.APIKey}, upgraded, nil
}

func saveState(path string, state persistedState) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("prepare settings directory: %w", err)
	}
	encoded, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	encoded = append(encoded, '\n')
	tmp, err := os.CreateTemp(dir, ".settings-*.tmp")
	if err != nil {
		return fmt.Errorf("create temporary settings: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}
	if err := tmp.Chmod(0o600); err != nil {
		cleanup()
		return fmt.Errorf("secure temporary settings: %w", err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		cleanup()
		return fmt.Errorf("write temporary settings: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		cleanup()
		return fmt.Errorf("sync temporary settings: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temporary settings: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("replace settings: %w", err)
	}
	return nil
}
