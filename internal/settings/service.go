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
	// FeatureMCPServer is the local MCP service toggle.
	FeatureMCPServer = "mcp_server"

	stateVersion   = 1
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
	UpdateKey(ctx context.Context, workspaceID platform.ID, featureID, oldKey, newKey string) error
	Status(workspaceID platform.ID, featureID string) RuntimeInfo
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

// Snapshot is the current settings view for one Workspace.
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
		id:          FeatureMCPServer,
		title:       "MCP 服务",
		description: "主窗口打开时自动启动，关闭时自动停止。",
		managesKey:  true,
	},
}

type persistedState struct {
	Version  int               `json:"version"`
	Features map[string]bool   `json:"features"`
	APIKeys  map[string]string `json:"api_keys,omitempty"`
}

// Service owns local feature settings and workspace API keys.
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
	state, err := loadState(path)
	if err != nil {
		return nil, err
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

// EnsureKey returns the workspace API key, generating and persisting one if needed.
func (s *Service) EnsureKey(principal identity.Principal) (string, error) {
	if s == nil {
		return "", errors.New("settings service is nil")
	}
	workspaceID := principal.WorkspaceID()
	if !workspaceID.Valid() {
		return "", platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ensureKeyLocked(workspaceID)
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
	if _, err := s.ensureKeyLocked(principal.WorkspaceID()); err != nil {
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

// Snapshot returns the current Workspace settings view.
func (s *Service) Snapshot(workspaceID platform.ID) Snapshot {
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
			view.APIKey = s.state.APIKeys[workspaceID.String()]
		}
		if enabled {
			if runtime := s.runtimes[definition.id]; runtime != nil {
				view.Endpoint = runtime.Endpoint(definition.id)
			}
			status, endpoint, message := s.statusLocked(workspaceID, definition.id)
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
	workspaceID := principal.WorkspaceID()
	if _, err := s.ensureKeyLocked(workspaceID); err != nil {
		return err
	}
	if enabled {
		if s.state.Features[featureID] && s.statusLockedValue(workspaceID, featureID) == FeatureRunning {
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
	delete(s.errors, errorKey(workspaceID, featureID))
	return s.persistFeatureLocked(featureID, false)
}

// RotateFeatureKey generates and activates a new API key for one workspace feature.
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
	workspaceID := principal.WorkspaceID()
	oldKey, err := s.ensureKeyLocked(workspaceID)
	if err != nil {
		return err
	}
	newKey, err := generateAPIKey()
	if err != nil {
		return err
	}
	if s.state.Features[featureID] {
		if runtime := s.runtimes[featureID]; runtime != nil {
			if err := runtime.UpdateKey(ctx, workspaceID, featureID, oldKey, newKey); err != nil {
				return err
			}
		}
	}
	previous := s.state.APIKeys[workspaceID.String()]
	s.state.APIKeys[workspaceID.String()] = newKey
	if err := saveState(s.path, s.state); err != nil {
		s.state.APIKeys[workspaceID.String()] = previous
		if s.state.Features[featureID] {
			if runtime := s.runtimes[featureID]; runtime != nil {
				_ = runtime.UpdateKey(ctx, workspaceID, featureID, newKey, oldKey)
			}
		}
		return err
	}
	return nil
}

func (s *Service) startFeatureLocked(ctx context.Context, principal identity.Principal, definition featureDefinition) error {
	workspaceID := principal.WorkspaceID()
	key := s.state.APIKeys[workspaceID.String()]
	runtime := s.runtimes[definition.id]
	if runtime == nil {
		message := "local feature runtime is unavailable"
		s.errors[errorKey(workspaceID, definition.id)] = message
		return errors.New(message)
	}
	info, err := runtime.Start(ctx, principal, definition.id, key)
	message := ""
	if err != nil {
		message = info.Error
		if message == "" {
			message = "local feature could not start"
		}
		s.errors[errorKey(workspaceID, definition.id)] = message
		s.logger.Error("local feature start failed", "feature_id", definition.id, "workspace_id", workspaceID.String(), "error", err)
		return platform.NewValidation("enabled", "start_failed", message)
	}
	delete(s.errors, errorKey(workspaceID, definition.id))
	return nil
}

func (s *Service) statusLocked(workspaceID platform.ID, featureID string) (FeatureStatus, string, string) {
	if message := s.errors[errorKey(workspaceID, featureID)]; message != "" {
		return FeatureError, "", message
	}
	runtime := s.runtimes[featureID]
	if runtime == nil {
		return FeatureError, "", "local feature runtime is unavailable"
	}
	info := runtime.Status(workspaceID, featureID)
	if info.Status == "" {
		info.Status = FeatureStopped
	}
	if info.Status == FeatureError && info.Error == "" {
		info.Error = "local feature stopped unexpectedly"
	}
	return info.Status, info.Endpoint, info.Error
}

func (s *Service) statusLockedValue(workspaceID platform.ID, featureID string) FeatureStatus {
	status, _, _ := s.statusLocked(workspaceID, featureID)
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

func (s *Service) ensureKeyLocked(workspaceID platform.ID) (string, error) {
	key := s.state.APIKeys[workspaceID.String()]
	if validStoredKey(key) {
		return key, nil
	}
	generated, err := generateAPIKey()
	if err != nil {
		return "", err
	}
	s.state.APIKeys[workspaceID.String()] = generated
	if err := saveState(s.path, s.state); err != nil {
		delete(s.state.APIKeys, workspaceID.String())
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

func errorKey(workspaceID platform.ID, featureID string) string {
	return workspaceID.String() + ":" + featureID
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
		APIKeys:  make(map[string]string),
	}
}

func loadState(path string) (persistedState, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return defaultState(), nil
	}
	if err != nil {
		return persistedState{}, fmt.Errorf("read settings: %w", err)
	}
	if goruntime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			return persistedState{}, fmt.Errorf("secure settings file: %w", err)
		}
	}
	var state persistedState
	if err := json.Unmarshal(raw, &state); err != nil {
		return persistedState{}, fmt.Errorf("decode settings: %w", err)
	}
	if state.Version != stateVersion {
		return persistedState{}, fmt.Errorf("unsupported settings version %d", state.Version)
	}
	if state.Features == nil {
		state.Features = make(map[string]bool)
	}
	if state.APIKeys == nil {
		state.APIKeys = make(map[string]string)
	}
	for workspaceID, key := range state.APIKeys {
		if !platform.ID(workspaceID).Valid() || !validStoredKey(key) {
			return persistedState{}, errors.New("settings contain an invalid API key entry")
		}
	}
	return state, nil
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
