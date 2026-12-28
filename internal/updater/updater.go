// Package updater implements Flanker's built-in update client.
//
// The client discovers the published release feed, downloads the artifact for
// the running platform, verifies it and hands the installation to the platform
// installer. The application ships no additional executable, so operating
// system trust policies never inspect an unsigned helper process.
package updater

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	// EventName is the Wails event carrying one updater event.
	EventName = "flanker:update"
	// DefaultChannel is the release channel exposed by the current published feed.
	DefaultChannel = "stable"
	// pendingFileName records the update handed to the platform installer.
	pendingFileName = "pending-update.json"
)

var (
	// ErrBusy means another update is already running.
	ErrBusy = errors.New("an update is already in progress")
	// ErrNoPreparedUpdate means no downloaded update is ready to install.
	ErrNoPreparedUpdate = errors.New("no downloaded update is ready")
	// ErrUnavailable means built-in updates cannot run in this environment.
	ErrUnavailable = errors.New("built-in updates are not supported in this environment")
)

// Event contains the update fields shown by the desktop interface.
type Event struct {
	Event          string `json:"event"`
	Version        string `json:"version,omitempty"`
	CurrentVersion string `json:"current_version,omitempty"`
	Channel        string `json:"channel,omitempty"`
	Phase          string `json:"phase,omitempty"`
	Downloaded     *int64 `json:"downloaded,omitempty"`
	Total          *int64 `json:"total,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	Code           string `json:"code,omitempty"`
	Message        string `json:"message,omitempty"`
}

// Failure is one update failure reported to the interface.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Result contains the update outcome observed after the application restarted.
type Result struct {
	SchemaVersion   int      `json:"schema_version"`
	Version         string   `json:"version"`
	Status          string   `json:"status"`
	PreviousVersion string   `json:"previous_version"`
	Error           *Failure `json:"error,omitempty"`
}

// Snapshot is the update state exposed to the desktop interface.
type Snapshot struct {
	State          string   `json:"state"`
	Version        string   `json:"version,omitempty"`
	CurrentVersion string   `json:"current_version,omitempty"`
	Channel        string   `json:"channel,omitempty"`
	Phase          string   `json:"phase,omitempty"`
	Downloaded     *int64   `json:"downloaded,omitempty"`
	Total          *int64   `json:"total,omitempty"`
	Error          *Failure `json:"error,omitempty"`
	Result         *Result  `json:"result,omitempty"`
}

// Options configures the update client.
type Options struct {
	ManifestPath   string
	StableDir      string
	RelaunchPath   string
	CurrentVersion string
	Channel        string
	FeedURL        string
	Emit           func(Event)
	HTTPClient     *http.Client
	// TrustedSigningKeys overrides the release signing keys the feed must be
	// signed by. The built-in keys are used when the list is empty.
	TrustedSigningKeys []TrustedSigningKey
}

// preparedRelease is a downloaded and verified artifact ready for installation.
type preparedRelease struct {
	path    string
	version string
	sha256  string
}

// pendingUpdate records the update that was handed to the platform installer.
type pendingUpdate struct {
	SchemaVersion   int    `json:"schema_version"`
	Version         string `json:"version"`
	PreviousVersion string `json:"previous_version"`
	StartedAtMS     int64  `json:"started_at_ms"`
}

// Manager owns the update state of one application process.
type Manager struct {
	mu             sync.Mutex
	manifest       string
	feedURL        string
	stableDir      string
	relaunchPath   string
	currentVersion string
	channel        string
	emit           func(Event)
	client         *http.Client
	signingKeys    []TrustedSigningKey
	busy           bool
	prepared       *preparedRelease
	snapshot       Snapshot
}

// New creates an update client for the running application.
func New(opts Options) (*Manager, error) {
	for name, value := range map[string]string{
		"product manifest": opts.ManifestPath,
		"stable directory": opts.StableDir,
		"relaunch path":    opts.RelaunchPath,
		"current version":  opts.CurrentVersion,
	} {
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%s is required", name)
		}
	}
	stableDir, err := filepath.Abs(opts.StableDir)
	if err != nil {
		return nil, fmt.Errorf("resolve update directory: %w", err)
	}
	if err := os.MkdirAll(stableDir, 0o700); err != nil {
		return nil, fmt.Errorf("create update directory: %w", err)
	}
	channel := strings.TrimSpace(opts.Channel)
	if channel == "" {
		channel = DefaultChannel
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}
	signingKeys := opts.TrustedSigningKeys
	if len(signingKeys) == 0 {
		signingKeys = DefaultTrustedSigningKeys()
	}
	return &Manager{
		manifest:       opts.ManifestPath,
		feedURL:        strings.TrimSpace(opts.FeedURL),
		stableDir:      stableDir,
		relaunchPath:   opts.RelaunchPath,
		currentVersion: opts.CurrentVersion,
		channel:        channel,
		emit:           opts.Emit,
		client:         client,
		signingKeys:    signingKeys,
		snapshot:       Snapshot{State: "idle", Channel: channel, CurrentVersion: opts.CurrentVersion},
	}, nil
}

// Snapshot returns a copy of the current update presentation state.
func (m *Manager) Snapshot() Snapshot {
	if m == nil {
		return Snapshot{State: "unavailable", Error: &Failure{Code: "updater_unavailable", Message: ErrUnavailable.Error()}}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneSnapshot(m.snapshot)
}

// Prepare discovers the newest release, downloads it and verifies its digest.
func (m *Manager) Prepare(ctx context.Context) error {
	if m == nil {
		return ErrUnavailable
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := m.begin("checking"); err != nil {
		return err
	}
	defer m.finish()

	address := m.feedURL
	if address == "" {
		parsed, err := loadManifest(m.manifest)
		if err != nil {
			m.fail("manifest_unavailable", err)
			return err
		}
		address, err = feedURL(parsed, m.channel)
		if err != nil {
			m.fail("manifest_invalid", err)
			return err
		}
	}
	published, err := fetchFeed(ctx, m.client, address, m.signingKeys)
	if err != nil {
		m.fail("feed_unavailable", err)
		return err
	}
	release, target, newer, err := selectTarget(published, runtime.GOOS, runtime.GOARCH, m.currentVersion)
	if err != nil {
		m.fail("feed_invalid", err)
		return err
	}
	if !newer {
		m.notAvailable(release.Version)
		return nil
	}
	m.emitEvent(Event{Event: "update.available", Version: release.Version, Channel: m.channel})
	m.setState("available", release.Version)

	var downloaded int64
	path, err := downloadArtifact(ctx, m.client, target, m.stableDir,
		func(current, total int64) {
			downloaded = current
			m.emitProgress("downloading", current, total)
		},
		func(digest string) error {
			m.emitProgress("verifying", downloaded, target.Size)
			if !strings.EqualFold(digest, target.SHA256) {
				return fmt.Errorf("artifact digest mismatch: expected %s, got %s", target.SHA256, digest)
			}
			return nil
		},
	)
	if err != nil {
		m.fail("download_failed", err)
		return err
	}
	m.prepared = &preparedRelease{path: path, version: release.Version, sha256: target.SHA256}
	m.emitEvent(Event{Event: "update.ready", Version: release.Version, SHA256: target.SHA256})
	m.setState("ready", release.Version)
	return nil
}

// StartUpdate hands the prepared release to the platform installer. The caller
// exits the application afterwards so the installer can replace its files.
func (m *Manager) StartUpdate(pid int) error {
	if m == nil {
		return ErrUnavailable
	}
	if pid <= 0 {
		return errors.New("application pid must be positive")
	}
	m.mu.Lock()
	if m.busy {
		m.mu.Unlock()
		return ErrBusy
	}
	if m.prepared == nil {
		m.mu.Unlock()
		return ErrNoPreparedUpdate
	}
	m.busy = true
	prepared := *m.prepared
	m.snapshot.State = "applying"
	m.snapshot.Phase = ""
	m.snapshot.Error = nil
	m.mu.Unlock()
	defer m.finish()

	if err := m.writePending(prepared); err != nil {
		m.fail("pending_write_failed", err)
		return err
	}
	m.emitEvent(Event{Event: "update.progress", Phase: "installing"})
	if err := applyPrepared(prepared, applyOptions{
		StableDir:    m.stableDir,
		RelaunchPath: m.relaunchPath,
		PID:          pid,
	}); err != nil {
		m.fail("install_failed", err)
		return err
	}
	return nil
}

// ConsumeResult reports the outcome of the update that was installed last.
func (m *Manager) ConsumeResult() (*Result, error) {
	if m == nil {
		return nil, nil
	}
	path := filepath.Join(m.stableDir, pendingFileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read pending update: %w", err)
	}
	removeErr := os.Remove(path)
	var pending pendingUpdate
	if err := json.Unmarshal(data, &pending); err != nil {
		return nil, errors.Join(fmt.Errorf("decode pending update: %w", err), removeErr)
	}
	result := &Result{
		SchemaVersion:   1,
		Version:         pending.Version,
		PreviousVersion: pending.PreviousVersion,
	}
	if pending.Version == m.currentVersion {
		result.Status = "updated"
		m.mu.Lock()
		m.snapshot.State = "complete"
		m.snapshot.Version = pending.Version
		m.snapshot.Result = cloneResult(result)
		m.mu.Unlock()
	} else {
		result.Status = "failed"
		result.Error = &Failure{
			Code:    "update_not_applied",
			Message: fmt.Sprintf("版本 %s 未安装，当前版本为 %s", pending.Version, m.currentVersion),
		}
		m.mu.Lock()
		m.snapshot.State = "error"
		m.snapshot.Error = &Failure{Code: result.Error.Code, Message: result.Error.Message}
		m.snapshot.Result = cloneResult(result)
		m.mu.Unlock()
	}
	if removeErr != nil {
		return result, fmt.Errorf("remove pending update: %w", removeErr)
	}
	return result, nil
}

// writePending records the update that is about to be installed.
func (m *Manager) writePending(prepared preparedRelease) error {
	pending := pendingUpdate{
		SchemaVersion:   1,
		Version:         prepared.version,
		PreviousVersion: m.currentVersion,
		StartedAtMS:     time.Now().UTC().UnixMilli(),
	}
	data, err := json.Marshal(pending)
	if err != nil {
		return fmt.Errorf("encode pending update: %w", err)
	}
	path := filepath.Join(m.stableDir, pendingFileName)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write pending update: %w", err)
	}
	return nil
}

// notAvailable records that the running version is already current.
func (m *Manager) notAvailable(version string) {
	m.mu.Lock()
	m.prepared = nil
	m.snapshot.State = "current"
	m.snapshot.Version = version
	m.snapshot.CurrentVersion = m.currentVersion
	m.snapshot.Phase = ""
	m.snapshot.Downloaded = nil
	m.snapshot.Total = nil
	m.snapshot.Error = nil
	m.mu.Unlock()
	m.emitEvent(Event{
		Event:          "update.not_available",
		Version:        version,
		CurrentVersion: m.currentVersion,
		Channel:        m.channel,
	})
}

// begin reserves the update client for one operation.
func (m *Manager) begin(state string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.busy {
		return ErrBusy
	}
	m.busy = true
	m.prepared = nil
	m.snapshot.State = state
	m.snapshot.Version = ""
	m.snapshot.CurrentVersion = m.currentVersion
	m.snapshot.Phase = ""
	m.snapshot.Downloaded = nil
	m.snapshot.Total = nil
	m.snapshot.Error = nil
	return nil
}

// fail records an update failure.
func (m *Manager) fail(code string, err error) {
	m.mu.Lock()
	m.snapshot.State = "error"
	m.snapshot.Phase = ""
	m.snapshot.Downloaded = nil
	m.snapshot.Total = nil
	m.snapshot.Error = &Failure{Code: code, Message: err.Error()}
	m.mu.Unlock()
	m.emitEvent(Event{Event: "update.error", Code: code, Message: err.Error()})
}

// finish releases the update client.
func (m *Manager) finish() {
	m.mu.Lock()
	m.busy = false
	m.mu.Unlock()
}

// setState records a new presentation state.
func (m *Manager) setState(state, version string) {
	m.mu.Lock()
	m.snapshot.State = state
	m.snapshot.Version = version
	m.snapshot.Phase = ""
	m.mu.Unlock()
}

// emitProgress reports download and verification progress.
func (m *Manager) emitProgress(phase string, downloaded, total int64) {
	m.mu.Lock()
	m.snapshot.State = phase
	m.snapshot.Phase = phase
	value := downloaded
	m.snapshot.Downloaded = &value
	if total > 0 {
		size := total
		m.snapshot.Total = &size
	}
	m.mu.Unlock()
	m.emitEvent(Event{Event: "update.progress", Phase: phase, Downloaded: &downloaded, Total: &total})
}

// emitEvent forwards one event to the desktop interface.
func (m *Manager) emitEvent(event Event) {
	if m.emit != nil {
		m.emit(event)
	}
}

func cloneSnapshot(source Snapshot) Snapshot {
	result := source
	result.Downloaded = cloneInt64(source.Downloaded)
	result.Total = cloneInt64(source.Total)
	if source.Error != nil {
		value := *source.Error
		result.Error = &value
	}
	result.Result = cloneResult(source.Result)
	return result
}

func cloneResult(source *Result) *Result {
	if source == nil {
		return nil
	}
	result := *source
	if source.Error != nil {
		value := *source.Error
		result.Error = &value
	}
	return &result
}

func cloneInt64(source *int64) *int64 {
	if source == nil {
		return nil
	}
	value := *source
	return &value
}
