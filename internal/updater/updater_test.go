package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type commandRecorder struct {
	mu    sync.Mutex
	args  [][]string
	paths []string
}

func (r *commandRecorder) record(path string, args []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.paths = append(r.paths, path)
	r.args = append(r.args, append([]string(nil), args...))
}

func (r *commandRecorder) calls() [][]string {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := make([][]string, len(r.args))
	for i := range r.args {
		result[i] = append([]string(nil), r.args[i]...)
	}
	return result
}

func TestFakeHelperProcess(t *testing.T) {
	if os.Getenv("FLANKER_FAKE_HELPER") != "1" {
		return
	}
	_, _ = fmt.Fprint(os.Stdout, os.Getenv("FLANKER_FAKE_OUTPUT"))
	if raw := os.Getenv("FLANKER_FAKE_DELAY_MS"); raw != "" {
		delay, _ := strconv.Atoi(raw)
		time.Sleep(time.Duration(delay) * time.Millisecond)
	}
	code, _ := strconv.Atoi(os.Getenv("FLANKER_FAKE_EXIT"))
	os.Exit(code)
}

func fakeCommand(recorder *commandRecorder, output string, delay time.Duration, exitCode int) func(string, ...string) *exec.Cmd {
	return func(path string, args ...string) *exec.Cmd {
		if recorder != nil {
			recorder.record(path, args)
		}
		command := exec.Command(os.Args[0], "-test.run=^TestFakeHelperProcess$")
		command.Env = append(os.Environ(),
			"FLANKER_FAKE_HELPER=1",
			"FLANKER_FAKE_OUTPUT="+output,
			"FLANKER_FAKE_DELAY_MS="+strconv.FormatInt(delay.Milliseconds(), 10),
			"FLANKER_FAKE_EXIT="+strconv.Itoa(exitCode),
		)
		return command
	}
}

func newTestManager(t *testing.T, command func(string, ...string) *exec.Cmd, emit func(Event)) *Manager {
	t.Helper()
	root := t.TempDir()
	header := filepath.Join(root, "helper")
	if runtime.GOOS == "windows" {
		header += ".exe"
	}
	if err := os.WriteFile(header, []byte("fake installer helper"), 0o700); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(root, "product.yaml")
	if err := os.WriteFile(manifest, []byte("schema_version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	manager, err := New(Options{
		PackagedHelper:   header,
		PackagedManifest: manifest,
		StableDir:        filepath.Join(root, "stable"),
		RelaunchPath:     filepath.Join(root, "installed", "Flanker"),
		CurrentVersion:   "1.2.3",
		Channel:          "stable",
		Emit:             emit,
		command:          command,
	})
	if err != nil {
		t.Fatal(err)
	}
	return manager
}

func TestPrepareForwardsEventsAndStopsAtReady(t *testing.T) {
	output := strings.Join([]string{
		`{"event":"update.available","version":"1.2.3","channel":"stable"}`,
		`{"event":"update.progress","phase":"downloading","downloaded":5,"total":10}`,
		`{"event":"update.progress","phase":"verifying","downloaded":10,"total":10}`,
		`{"event":"update.ready","version":"1.2.3","release":"/prepared/release.json","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,
	}, "\n") + "\n"
	var emitted []Event
	recorder := &commandRecorder{}
	manager := newTestManager(t, fakeCommand(recorder, output, 0, 0), func(event Event) {
		emitted = append(emitted, event)
	})

	if err := manager.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := manager.Snapshot()
	if snapshot.State != "ready" || snapshot.Version != "1.2.3" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if manager.prepared == nil || manager.prepared.path != "/prepared/release.json" {
		t.Fatalf("prepared release = %+v", manager.prepared)
	}
	if len(emitted) != 4 || emitted[3].Event != "update.ready" {
		t.Fatalf("emitted events = %+v", emitted)
	}
	args := recorder.calls()[0]
	want := []string{"update", "--manifest", manager.manifest, "--latest", "--channel", "stable", "--prepare", "--current-version", "1.2.3", "--events", "ndjson"}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("prepare args = %q, want %q", args, want)
	}
}

func TestPrepareNotAvailableIsANormalCurrentState(t *testing.T) {
	output := `{"event":"update.not_available","version":"1.2.2","current_version":"1.2.3","channel":"stable"}` + "\n"
	manager := newTestManager(t, fakeCommand(nil, output, 0, 0), nil)
	if err := manager.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot := manager.Snapshot()
	if snapshot.State != "current" || snapshot.Version != "1.2.2" || snapshot.CurrentVersion != "1.2.3" {
		t.Fatalf("snapshot = %+v", snapshot)
	}
	if manager.prepared != nil {
		t.Fatalf("not-available result prepared release: %+v", manager.prepared)
	}
}

func TestPrepareReturnsHelperError(t *testing.T) {
	output := "" +
		`{"event":"update.progress","phase":"downloading","downloaded":9,"total":10}` + "\n" +
		`{"event":"update.progress","phase":"verifying","downloaded":10,"total":10}` + "\n" +
		`{"event":"update.error","code":"checksum_mismatch","message":"archive checksum did not match"}` + "\n"
	manager := newTestManager(t, fakeCommand(nil, output, 0, 1), nil)
	err := manager.Prepare(context.Background())
	var helperError *HelperError
	if !errors.As(err, &helperError) || helperError.Code != "checksum_mismatch" {
		t.Fatalf("Prepare error = %v", err)
	}
	if snapshot := manager.Snapshot(); snapshot.State != "error" || snapshot.Error == nil || snapshot.Error.Code != "checksum_mismatch" || snapshot.Downloaded != nil || snapshot.Total != nil {
		t.Fatalf("snapshot = %+v", snapshot)
	}
}

func TestPrepareRejectsSecondHelper(t *testing.T) {
	output := `{"event":"update.available","version":"1.2.3","channel":"stable"}` + "\n"
	started := make(chan struct{}, 1)
	manager := newTestManager(t, fakeCommand(nil, output, 250*time.Millisecond, 0), func(event Event) {
		if event.Event == "update.available" {
			started <- struct{}{}
		}
	})
	done := make(chan error, 1)
	go func() { done <- manager.Prepare(context.Background()) }()
	<-started
	if err := manager.Prepare(context.Background()); !errors.Is(err, ErrBusy) {
		t.Fatalf("second Prepare error = %v, want ErrBusy", err)
	}
	<-done
}

func TestStartUpdateWaitsForHelperReadinessAndPreventsDuplicateLaunch(t *testing.T) {
	outputs := []string{
		`{"event":"update.ready","version":"1.2.3","release":"/prepared/release.json"}` + "\n",
		`{"event":"update.progress","phase":"waiting"}` + "\n",
		`{"event":"update.progress","phase":"waiting"}` + "\n",
	}
	var call int
	recorder := &commandRecorder{}
	manager := newTestManager(t, func(path string, args ...string) *exec.Cmd {
		recorder.record(path, args)
		index := call
		call++
		return fakeCommand(nil, outputs[index], 200*time.Millisecond, 0)(path, args...)
	}, nil)
	if err := manager.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := manager.StartUpdate(4242); err != nil {
		t.Fatal(err)
	}
	if err := manager.StartUpdate(4242); !errors.Is(err, ErrBusy) {
		t.Fatalf("second StartUpdate error = %v, want ErrBusy", err)
	}
	args := recorder.calls()[1]
	want := []string{
		"update", "--manifest", manager.manifest,
		"--release", "/prepared/release.json",
		"--wait-pid", "4242",
		"--wait-timeout", "30s",
		"--relaunch", manager.relaunchPath,
		"--result-file", manager.resultFile,
		"--events", "ndjson",
	}
	if strings.Join(args, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("apply args = %q, want %q", args, want)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		manager.mu.Lock()
		busy := manager.busy
		manager.mu.Unlock()
		if !busy {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if snapshot := manager.Snapshot(); snapshot.State != "waiting" || snapshot.Error != nil {
		t.Fatalf("closed event pipe changed the apply status: %+v", snapshot)
	}
}

func TestStartUpdateShowsTimeoutErrorWhileApplicationRemainsRunning(t *testing.T) {
	outputs := []string{
		`{"event":"update.ready","version":"1.2.3","release":"/prepared/release.json"}` + "\n",
		`{"event":"update.progress","phase":"waiting"}` + "\n" + `{"event":"update.error","code":"process_timeout","message":"timed out waiting for application process to exit"}` + "\n",
	}
	var call int
	manager := newTestManager(t, func(path string, args ...string) *exec.Cmd {
		index := call
		call++
		exitCode := 0
		if index > 0 {
			exitCode = 1
		}
		return fakeCommand(nil, outputs[index], 100*time.Millisecond, exitCode)(path, args...)
	}, nil)
	if err := manager.Prepare(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := manager.StartUpdate(4242); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		snapshot := manager.Snapshot()
		if snapshot.State == "error" && snapshot.Error != nil && snapshot.Error.Code == "process_timeout" {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timeout event was not surfaced: %+v", manager.Snapshot())
}

func TestDecodeEventCoversHelperProtocol(t *testing.T) {
	lines := []string{
		`{"event":"update.available","version":"2.0.0","channel":"stable"}`,
		`{"event":"update.not_available","version":"2.0.0","current_version":"2.0.0","channel":"stable"}`,
		`{"event":"update.progress","phase":"installing","downloaded":2,"total":2}`,
		`{"event":"update.ready","version":"2.0.0","release":"/prepared.json","sha256":"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}`,
		`{"event":"update.complete","version":"2.0.0"}`,
		`{"event":"update.error","code":"cache_invalid","message":"cache is damaged"}`,
	}
	for _, line := range lines {
		if _, err := DecodeEvent([]byte(line)); err != nil {
			t.Fatalf("DecodeEvent(%s): %v", line, err)
		}
	}
	for _, line := range []string{`{}`, `{"event":"update.progress","phase":"invented"}`, `not-json`} {
		if _, err := DecodeEvent([]byte(line)); err == nil {
			t.Fatalf("DecodeEvent(%s) succeeded", line)
		}
	}
}

func TestConsumeResultExposesFieldsAndRemovesFile(t *testing.T) {
	manager := newTestManager(t, fakeCommand(nil, "", 0, 0), nil)
	data := `{"schema_version":1,"version":"1.2.4","status":"failed","previous_version":"1.2.3","at":"2026-12-27T00:00:00Z","error":{"code":"replace_failed","message":"replacement failed"},"relaunch_error":{"code":"previous_relaunch_failed","message":"old version did not launch"}}`
	if err := os.WriteFile(manager.resultFile, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	result, err := manager.ConsumeResult()
	if err != nil {
		t.Fatal(err)
	}
	if result.Version != "1.2.4" || result.PreviousVersion != "1.2.3" || result.Status != "failed" || result.Error == nil || result.Error.Code != "replace_failed" || result.RelaunchError == nil {
		t.Fatalf("result = %+v", result)
	}
	snapshot := manager.Snapshot()
	if snapshot.Result == nil || snapshot.Result.Version != "1.2.4" {
		t.Fatalf("snapshot result = %+v", snapshot.Result)
	}
	if _, err := os.Stat(manager.resultFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("result file still exists: %v", err)
	}
	again, err := manager.ConsumeResult()
	if err != nil || again != nil {
		t.Fatalf("second ConsumeResult = %+v, %v", again, err)
	}
}

func TestNewStagesResourcesOutsideInstallDirectory(t *testing.T) {
	manager := newTestManager(t, fakeCommand(nil, "", 0, 0), nil)
	for _, path := range []string{manager.helper, manager.manifest} {
		if strings.Contains(path, string(filepath.Separator)+"installed"+string(filepath.Separator)) {
			t.Fatalf("staged resource remained in install directory: %s", path)
		}
		if filepath.Dir(path) != filepath.Dir(manager.resultFile) {
			t.Fatalf("staged resource directory = %s, want %s", filepath.Dir(path), filepath.Dir(manager.resultFile))
		}
	}
	if err := os.WriteFile(manager.helper, []byte("corrupt"), 0o700); err != nil {
		t.Fatal(err)
	}
	sourceDir := t.TempDir()
	sourceHelper := filepath.Join(sourceDir, "helper")
	if runtime.GOOS == "windows" {
		sourceHelper += ".exe"
	}
	if err := os.WriteFile(sourceHelper, []byte("fake installer helper"), 0o700); err != nil {
		t.Fatal(err)
	}
	sourceManifest := filepath.Join(sourceDir, "product.yaml")
	if err := os.WriteFile(sourceManifest, []byte("schema_version: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reloaded, err := New(Options{
		PackagedHelper:   sourceHelper,
		PackagedManifest: sourceManifest,
		StableDir:        filepath.Dir(manager.resultFile),
		RelaunchPath:     filepath.Join(sourceDir, "Flanker"),
		CurrentVersion:   "1.2.3",
		command:          fakeCommand(nil, "", 0, 0),
	})
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(reloaded.helper); err != nil || string(data) != "fake installer helper" {
		t.Fatalf("staged helper was not repaired: %q, %v", data, err)
	}
}
