// Package updater adapts Flanker's desktop shell to the installer helper protocol.
package updater

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

const (
	// EventName is the Wails event carrying one installer helper event.
	EventName = "flanker:update"
	// DefaultChannel is the release channel exposed by the current published feed.
	DefaultChannel = "stable"
	// WaitTimeout is passed to the helper's application-exit wait.
	WaitTimeout = "30s"
)

var (
	// ErrBusy means another update helper launch is already active.
	ErrBusy = errors.New("an update helper is already active")
	// ErrNoPreparedUpdate means no downloaded update is ready to install.
	ErrNoPreparedUpdate = errors.New("no prepared update is ready")
	// ErrUnavailable means the packaged update helper or manifest is unavailable.
	ErrUnavailable = errors.New("the update helper is unavailable")
)

// Event contains only the helper event fields used by Flanker.
type Event struct {
	Event          string `json:"event"`
	Version        string `json:"version,omitempty"`
	CurrentVersion string `json:"current_version,omitempty"`
	Channel        string `json:"channel,omitempty"`
	Phase          string `json:"phase,omitempty"`
	Downloaded     *int64 `json:"downloaded,omitempty"`
	Total          *int64 `json:"total,omitempty"`
	Release        string `json:"release,omitempty"`
	SHA256         string `json:"sha256,omitempty"`
	Code           string `json:"code,omitempty"`
	Message        string `json:"message,omitempty"`
}

// Failure is one update or relaunch failure reported by the helper.
type Failure struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Result contains the update-result fields shown after relaunch.
type Result struct {
	SchemaVersion   int      `json:"schema_version"`
	Version         string   `json:"version"`
	Status          string   `json:"status"`
	PreviousVersion string   `json:"previous_version"`
	Error           *Failure `json:"error,omitempty"`
	RelaunchError   *Failure `json:"relaunch_error,omitempty"`
}

// Snapshot is the update state exposed to the desktop UI.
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

// Options configures the adapter with packaged resources and stable runtime paths.
type Options struct {
	PackagedHelper   string
	PackagedManifest string
	StableDir        string
	RelaunchPath     string
	CurrentVersion   string
	Channel          string
	Emit             func(Event)
	command          func(string, ...string) *exec.Cmd
}

type preparedRelease struct {
	path    string
	version string
}

// Manager owns one Flanker process's helper lifecycle state.
type Manager struct {
	mu             sync.Mutex
	helper         string
	manifest       string
	resultFile     string
	relaunchPath   string
	currentVersion string
	channel        string
	emit           func(Event)
	command        func(string, ...string) *exec.Cmd
	busy           bool
	prepared       *preparedRelease
	snapshot       Snapshot
}

// New copies the packaged resources outside the installation and creates an adapter.
func New(opts Options) (*Manager, error) {
	for name, value := range map[string]string{
		"packaged helper":   opts.PackagedHelper,
		"packaged manifest": opts.PackagedManifest,
		"stable directory":  opts.StableDir,
		"relaunch path":     opts.RelaunchPath,
		"current version":   opts.CurrentVersion,
	} {
		if strings.TrimSpace(value) == "" {
			return nil, fmt.Errorf("%s is required", name)
		}
	}
	stableDir, err := filepath.Abs(opts.StableDir)
	if err != nil {
		return nil, fmt.Errorf("resolve updater stable directory: %w", err)
	}
	if err := os.MkdirAll(stableDir, 0o700); err != nil {
		return nil, fmt.Errorf("create updater stable directory: %w", err)
	}
	helper, err := stageFile(opts.PackagedHelper, stableDir, "installer", filepath.Ext(opts.PackagedHelper), 0o700)
	if err != nil {
		return nil, fmt.Errorf("stage updater helper: %w", err)
	}
	manifest, err := stageFile(opts.PackagedManifest, stableDir, "product", ".yaml", 0o600)
	if err != nil {
		return nil, fmt.Errorf("stage updater manifest: %w", err)
	}
	channel := strings.TrimSpace(opts.Channel)
	if channel == "" {
		channel = DefaultChannel
	}
	command := opts.command
	if command == nil {
		command = exec.Command
	}
	return &Manager{
		helper:         helper,
		manifest:       manifest,
		resultFile:     filepath.Join(stableDir, "update-result.json"),
		relaunchPath:   opts.RelaunchPath,
		currentVersion: opts.CurrentVersion,
		channel:        channel,
		emit:           opts.Emit,
		command:        command,
		snapshot:       Snapshot{State: "idle", Channel: channel},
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

// Prepare starts the installer's pre-download and verification helper.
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

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := m.command(m.helper,
		"update",
		"--manifest", m.manifest,
		"--latest", "--channel", m.channel,
		"--prepare",
		"--current-version", m.currentVersion,
		"--events", "ndjson",
	)
	hideConsoleWindow(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.fail("helper_start_failed", err)
		return err
	}
	if err := cmd.Start(); err != nil {
		m.fail("helper_start_failed", err)
		return fmt.Errorf("start updater helper: %w", err)
	}
	killDone := make(chan struct{})
	defer close(killDone)
	go func() {
		select {
		case <-runCtx.Done():
			_ = cmd.Process.Kill()
		case <-killDone:
		}
	}()
	var helperFailure error
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		event, decodeErr := DecodeEvent(scanner.Bytes())
		if decodeErr != nil {
			cancel()
			helperFailure = decodeErr
			break
		}
		m.handle(event)
		if event.Event == "update.error" {
			helperFailure = &HelperError{Code: event.Code, Message: event.Message}
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, runCtx.Err()) && helperFailure == nil {
		helperFailure = fmt.Errorf("read updater events: %w", err)
	}
	waitErr := cmd.Wait()
	if helperFailure != nil {
		return helperFailure
	}
	if waitErr != nil {
		m.fail("helper_failed", waitErr)
		return fmt.Errorf("updater helper failed: %w", waitErr)
	}
	state := m.Snapshot().State
	if state != "ready" && state != "current" {
		failure := fmt.Errorf("updater helper ended in state %q", state)
		m.fail("helper_failed", failure)
		return failure
	}
	return nil
}

// HelperError is an update.error emitted by the installer helper.
type HelperError struct {
	Code    string
	Message string
}

func (e *HelperError) Error() string {
	if e.Code == "" {
		return e.Message
	}
	return e.Code + ": " + e.Message
}

// StartUpdate launches the detached apply helper and waits until it accepts the job.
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
	prepared := *m.prepared
	m.busy = true
	m.snapshot.State = "applying"
	m.snapshot.Phase = ""
	m.snapshot.Error = nil
	m.mu.Unlock()

	cmd := m.command(m.helper,
		"update",
		"--manifest", m.manifest,
		"--release", prepared.path,
		"--wait-pid", fmt.Sprintf("%d", pid),
		"--wait-timeout", WaitTimeout,
		"--relaunch", m.relaunchPath,
		"--result-file", m.resultFile,
		"--events", "ndjson",
	)
	detachProcess(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.failAndRelease("helper_start_failed", err)
		return err
	}
	if err := cmd.Start(); err != nil {
		m.failAndRelease("helper_start_failed", err)
		return fmt.Errorf("start updater helper: %w", err)
	}
	ready := make(chan error, 1)
	var readyOnce sync.Once
	reportReady := func(err error) {
		readyOnce.Do(func() { ready <- err })
	}
	go m.consumeApply(cmd, stdout, prepared.version, reportReady)
	return <-ready
}

func (m *Manager) consumeApply(
	cmd *exec.Cmd,
	stdout io.Reader,
	version string,
	reportReady func(error),
) {
	defer m.finish()
	ready := false
	scanner := bufio.NewScanner(stdout)
	for scanner.Scan() {
		event, err := DecodeEvent(scanner.Bytes())
		if err != nil {
			if !ready {
				m.fail("invalid_helper_event", err)
				reportReady(err)
				_ = cmd.Process.Kill()
				ready = true
			}
			continue
		}
		m.handle(event)
		if event.Event == "update.progress" && event.Phase == "waiting" && !ready {
			ready = true
			reportReady(nil)
		}
		if event.Event == "update.error" && !ready {
			ready = true
			reportReady(&HelperError{Code: event.Code, Message: event.Message})
		}
	}
	waitErr := cmd.Wait()
	if !ready {
		if waitErr == nil {
			waitErr = fmt.Errorf("updater helper exited before accepting version %s", version)
		}
		m.fail("helper_failed", waitErr)
		reportReady(waitErr)
	}
}

// DecodeEvent decodes one installer NDJSON event using only fields Flanker displays.
func DecodeEvent(line []byte) (Event, error) {
	var event Event
	if err := json.Unmarshal(line, &event); err != nil {
		return Event{}, fmt.Errorf("decode updater event: %w", err)
	}
	valid := false
	switch event.Event {
	case "update.available", "update.not_available", "update.ready", "update.complete", "update.error":
		valid = true
	case "update.progress":
		valid = event.Phase == "waiting" || event.Phase == "downloading" || event.Phase == "verifying" || event.Phase == "installing"
	}
	if !valid {
		return Event{}, fmt.Errorf("unsupported or incomplete updater event %q", event.Event)
	}
	return event, nil
}

func (m *Manager) handle(event Event) {
	m.mu.Lock()
	switch event.Event {
	case "update.available":
		m.snapshot.State = "available"
		m.snapshot.Version = event.Version
		m.snapshot.Channel = event.Channel
		m.snapshot.Error = nil
		m.snapshot.Phase = ""
	case "update.not_available":
		m.prepared = nil
		m.snapshot.State = "current"
		m.snapshot.Version = event.Version
		m.snapshot.CurrentVersion = event.CurrentVersion
		m.snapshot.Channel = event.Channel
		m.snapshot.Phase = ""
		m.snapshot.Downloaded = nil
		m.snapshot.Total = nil
		m.snapshot.Error = nil
	case "update.progress":
		m.snapshot.State = event.Phase
		m.snapshot.Phase = event.Phase
		if event.Phase == "waiting" {
			m.snapshot.Downloaded = nil
			m.snapshot.Total = nil
		} else {
			if event.Downloaded != nil {
				value := *event.Downloaded
				m.snapshot.Downloaded = &value
			}
			if event.Total != nil {
				value := *event.Total
				m.snapshot.Total = &value
			}
		}
	case "update.ready":
		m.prepared = &preparedRelease{path: event.Release, version: event.Version}
		m.snapshot.State = "ready"
		m.snapshot.Version = event.Version
		m.snapshot.Phase = ""
		m.snapshot.Error = nil
	case "update.complete":
		m.snapshot.State = "complete"
		m.snapshot.Version = event.Version
		m.snapshot.Phase = ""
		m.snapshot.Error = nil
	case "update.error":
		m.prepared = nil
		m.snapshot.State = "error"
		m.snapshot.Phase = ""
		m.snapshot.Downloaded = nil
		m.snapshot.Total = nil
		m.snapshot.Error = &Failure{Code: event.Code, Message: event.Message}
	}
	m.mu.Unlock()
	if m.emit != nil {
		m.emit(event)
	}
}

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
	m.snapshot.CurrentVersion = ""
	m.snapshot.Phase = ""
	m.snapshot.Downloaded = nil
	m.snapshot.Total = nil
	m.snapshot.Error = nil
	return nil
}

func (m *Manager) fail(code string, err error) {
	m.mu.Lock()
	m.snapshot.State = "error"
	m.snapshot.Phase = ""
	m.snapshot.Error = &Failure{Code: code, Message: err.Error()}
	m.mu.Unlock()
}

func (m *Manager) failAndRelease(code string, err error) {
	m.fail(code, err)
	m.finish()
}

func (m *Manager) finish() {
	m.mu.Lock()
	m.busy = false
	m.mu.Unlock()
}

// ConsumeResult reads the helper result once and removes the stable result file.
func (m *Manager) ConsumeResult() (*Result, error) {
	if m == nil {
		return nil, nil
	}
	data, err := os.ReadFile(m.resultFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read update result: %w", err)
	}
	removeErr := os.Remove(m.resultFile)
	var result Result
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, errors.Join(fmt.Errorf("decode update result: %w", err), removeErr)
	}
	if err := validateResult(result); err != nil {
		return nil, errors.Join(err, removeErr)
	}
	m.mu.Lock()
	m.snapshot.Result = cloneResult(&result)
	m.mu.Unlock()
	if removeErr != nil {
		return &result, fmt.Errorf("consume update result: %w", removeErr)
	}
	return &result, nil
}

func validateResult(result Result) error {
	if result.SchemaVersion != 1 {
		return fmt.Errorf("unsupported update result schema version %d", result.SchemaVersion)
	}
	if strings.TrimSpace(result.Version) == "" {
		return errors.New("update result version is required")
	}
	if result.Status != "updated" && result.Status != "failed" && result.Status != "relaunch_failed" {
		return fmt.Errorf("unsupported update result status %q", result.Status)
	}
	if result.Status != "updated" && (result.Error == nil || result.Error.Code == "" || result.Error.Message == "") {
		return errors.New("failed update result requires an error code and message")
	}
	return nil
}

func stageFile(source, directory, base, extension string, mode os.FileMode) (string, error) {
	digest, err := fileDigest(source)
	if err != nil {
		return "", err
	}
	name := base + "-" + digest[:16] + extension
	target := filepath.Join(directory, name)
	if current, err := fileDigest(target); err == nil && current == digest {
		return target, nil
	}
	input, err := os.Open(source)
	if err != nil {
		return "", err
	}
	defer input.Close()
	temporary, err := os.CreateTemp(directory, "."+base+"-*")
	if err != nil {
		return "", err
	}
	temporaryPath := temporary.Name()
	defer os.Remove(temporaryPath)
	if _, err := io.Copy(temporary, input); err != nil {
		_ = temporary.Close()
		return "", err
	}
	if err := temporary.Sync(); err != nil {
		_ = temporary.Close()
		return "", err
	}
	if err := temporary.Chmod(mode); err != nil && runtime.GOOS != "windows" {
		_ = temporary.Close()
		return "", err
	}
	if err := temporary.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(temporaryPath, target); err != nil {
		return "", err
	}
	return target, nil
}

func fileDigest(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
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
	if source.RelaunchError != nil {
		value := *source.RelaunchError
		result.RelaunchError = &value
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
