package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	wailsmenu "github.com/wailsapp/wails/v2/pkg/menu"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	wailsWindows "github.com/wailsapp/wails/v2/pkg/options/windows"
)

func TestInfo(t *testing.T) {
	info := (&App{}).Info()
	if info.Name != appName {
		t.Fatalf("Name = %q, want %q", info.Name, appName)
	}
	if info.Version != appVersion {
		t.Fatalf("Version = %q, want %q", info.Version, appVersion)
	}
}

func TestAppInvokeReturnsStructuredEnvelopeFromDesktopWiring(t *testing.T) {
	cfg := config.Config{DataDir: filepath.Join(t.TempDir(), "flanker-data")}
	localCore, err := openDesktopCore(cfg, nil)
	if err != nil {
		t.Fatalf("openDesktopCore() error = %v", err)
	}
	app := newApp(localCore, nil)
	defer func() {
		_ = localCore.Shutdown(context.Background())
	}()

	rawSession := app.Invoke(`{"request_id":"req_session","capability":"session.get","input":{}}`)
	var sessionEnvelope gateway.Envelope
	if err := json.Unmarshal([]byte(rawSession), &sessionEnvelope); err != nil {
		t.Fatalf("decode session envelope: %v", err)
	}
	if sessionEnvelope.Error != nil || sessionEnvelope.RequestID != "req_session" {
		t.Fatalf("session envelope = %+v", sessionEnvelope)
	}
	var session gateway.SessionData
	if err := json.Unmarshal(sessionEnvelope.Data, &session); err != nil {
		t.Fatalf("decode session data: %v", err)
	}
	if session.Workspace.ID == "" || session.User.ID == "" {
		t.Fatalf("session data = %+v", session)
	}

	rawInvalid := app.Invoke(`{`)
	var invalidEnvelope gateway.Envelope
	if err := json.Unmarshal([]byte(rawInvalid), &invalidEnvelope); err != nil {
		t.Fatalf("decode invalid request envelope: %v", err)
	}
	if invalidEnvelope.Error == nil || invalidEnvelope.Error.Code != gateway.CodeInvalidRequest {
		t.Fatalf("invalid envelope = %+v", invalidEnvelope)
	}
	if invalidEnvelope.RequestID == "" {
		t.Fatal("bridge did not generate a request ID for an invalid request")
	}
}

func TestAppInvokeWithoutCoreIsStructured(t *testing.T) {
	raw := newApp(nil, nil).Invoke(`{"request_id":"req_offline","capability":"session.get","input":{}}`)
	var envelope gateway.Envelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("decode offline envelope: %v", err)
	}
	if envelope.Error == nil || envelope.Error.Code != gateway.CodeInternal || envelope.RequestID != "req_offline" {
		t.Fatalf("offline envelope = %+v", envelope)
	}
}

type blockingCore struct {
	entered chan struct{}
	once    sync.Once
}

func (c *blockingCore) Principal() identity.Principal { return identity.Principal{} }

func (c *blockingCore) InvokeJSON(ctx context.Context, _ []byte, fallbackRequestID string) gateway.Envelope {
	c.once.Do(func() { close(c.entered) })
	<-ctx.Done()
	return gateway.Envelope{
		RequestID: fallbackRequestID,
		Error:     &gateway.Error{Code: gateway.CodeCancelled, Message: "request was cancelled"},
	}
}

func (c *blockingCore) Start(context.Context, eventstream.Sink) error { return nil }
func (c *blockingCore) Shutdown(context.Context) error                { return nil }

func TestAppCancelCancelsInFlightRequest(t *testing.T) {
	local := &blockingCore{entered: make(chan struct{})}
	app := newApp(local, nil)
	result := make(chan string, 1)
	go func() {
		result <- app.Invoke(`{"request_id":"req_cancel","capability":"todo.list","workspace_id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","input":{}}`)
	}()
	<-local.entered
	app.Cancel("req_cancel")

	raw := <-result
	var envelope gateway.Envelope
	if err := json.Unmarshal([]byte(raw), &envelope); err != nil {
		t.Fatalf("decode cancelled envelope: %v", err)
	}
	if envelope.Error == nil || envelope.Error.Code != gateway.CodeCancelled || envelope.RequestID != "req_cancel" {
		t.Fatalf("cancelled envelope = %+v", envelope)
	}
	app.mu.Lock()
	active := len(app.active)
	app.mu.Unlock()
	if active != 0 {
		t.Fatalf("active request count after completion = %d, want 0", active)
	}
}

func TestWailsEventSinkRequiresRuntimeContext(t *testing.T) {
	if err := (wailsEventSink{}).Publish(context.Background(), []eventstream.Batch{}); err == nil {
		t.Fatal("wailsEventSink published without a Wails runtime context")
	}
}

func TestApplyPlatformWindowOptionsMacOS(t *testing.T) {
	existingMenu := &wailsmenu.Menu{}
	existingAbout := &mac.AboutInfo{Title: "Existing About"}
	opts := &options.App{
		Frameless: true,
		Menu:      existingMenu,
		Mac:       &mac.Options{About: existingAbout},
	}

	applyPlatformWindowOptions(opts, "darwin")

	if opts.Frameless {
		t.Fatal("macOS window is frameless")
	}
	if !opts.HideWindowOnClose {
		t.Fatal("macOS window does not hide on close")
	}
	if opts.Menu != existingMenu {
		t.Fatal("macOS application menu was replaced")
	}
	if opts.Mac == nil || opts.Mac.About != existingAbout {
		t.Fatalf("macOS About metadata = %+v", opts.Mac)
	}
	if opts.Mac.TitleBar == nil || *opts.Mac.TitleBar != *mac.TitleBarHiddenInset() {
		t.Fatalf("macOS title bar = %+v, want hidden inset", opts.Mac.TitleBar)
	}
	if opts.Windows != nil {
		t.Fatalf("macOS options unexpectedly initialized Windows options: %+v", opts.Windows)
	}
}

func TestApplyPlatformWindowOptionsWindows(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "webview-profile")
	opts := &options.App{
		Windows: &wailsWindows.Options{
			WebviewUserDataPath:               profile,
			DisableFramelessWindowDecorations: true,
		},
	}

	applyPlatformWindowOptions(opts, "windows")

	if !opts.Frameless {
		t.Fatal("Windows window is not frameless")
	}
	if !opts.HideWindowOnClose {
		t.Fatal("Windows window does not hide on close")
	}
	if opts.Windows == nil {
		t.Fatal("Windows options were not initialized")
	}
	if opts.Windows.DisableFramelessWindowDecorations {
		t.Fatal("Windows frameless decorations were disabled")
	}
	if opts.Windows.WebviewUserDataPath != profile {
		t.Fatalf("WebviewUserDataPath = %q, want %q", opts.Windows.WebviewUserDataPath, profile)
	}
	if opts.Mac != nil {
		t.Fatalf("Windows options unexpectedly initialized macOS options: %+v", opts.Mac)
	}
}

func TestApplyPlatformWindowOptionsWindowsInitializesOptions(t *testing.T) {
	opts := &options.App{}

	applyPlatformWindowOptions(opts, "windows")

	if opts.Windows == nil {
		t.Fatal("Windows options were not initialized")
	}
	if opts.Windows.DisableFramelessWindowDecorations {
		t.Fatal("Windows frameless decorations were disabled")
	}
}

func TestDesktopWindowAllowsNarrowLayouts(t *testing.T) {
	opts := desktopWindowOptions(&App{}, nil)
	if opts.MinWidth != 390 {
		t.Fatalf("MinWidth = %d, want 390", opts.MinWidth)
	}
	if opts.MinWidth > 720 {
		t.Fatalf("MinWidth = %d, narrow overlays require <= 720", opts.MinWidth)
	}
	if opts.BackgroundColour == nil || opts.BackgroundColour.R != 255 || opts.BackgroundColour.G != 255 || opts.BackgroundColour.B != 255 {
		t.Fatalf("BackgroundColour = %+v, want white canvas 255/255/255", opts.BackgroundColour)
	}
	wantHide := stdruntime.GOOS == "darwin" || stdruntime.GOOS == "windows"
	if opts.HideWindowOnClose != wantHide {
		t.Fatalf("HideWindowOnClose = %v, want %v on %s", opts.HideWindowOnClose, wantHide, stdruntime.GOOS)
	}
	switch stdruntime.GOOS {
	case "darwin":
		if opts.Frameless {
			t.Fatal("macOS window is frameless")
		}
		if opts.Menu == nil {
			t.Fatal("macOS application menu is not configured")
		}
		if opts.Mac == nil || opts.Mac.About == nil || !strings.Contains(opts.Mac.About.Title, appName) {
			t.Fatalf("macOS About metadata = %+v", opts.Mac)
		}
		if opts.Mac.TitleBar == nil || *opts.Mac.TitleBar != *mac.TitleBarHiddenInset() {
			t.Fatalf("macOS title bar = %+v, want hidden inset", opts.Mac.TitleBar)
		}
	case "windows":
		if !opts.Frameless {
			t.Fatal("Windows window is not frameless")
		}
		if opts.Windows == nil || opts.Windows.DisableFramelessWindowDecorations {
			t.Fatalf("Windows options = %+v", opts.Windows)
		}
	}
}

func TestMacApplicationMenuExposesAboutAndSettings(t *testing.T) {
	appMenu := desktopApplicationMenu(&App{})
	if len(appMenu.Items) == 0 || appMenu.Items[0].SubMenu == nil {
		t.Fatal("application menu has no app submenu")
	}
	var labels []string
	for _, item := range appMenu.Items[0].SubMenu.Items {
		if item.Label != "" {
			labels = append(labels, item.Label)
		}
	}
	want := []string{"关于 " + appName, "设置…", "隐藏 " + appName, "退出 " + appName}
	if strings.Join(labels, "|") != strings.Join(want, "|") {
		t.Fatalf("app menu labels = %v, want %v", labels, want)
	}
}

func TestDesktopTrayIsConfiguredOnSupportedPlatforms(t *testing.T) {
	tray := newDesktopTray(nil, appName, nil)
	want := stdruntime.GOOS == "darwin" || stdruntime.GOOS == "windows"
	if (tray != nil) != want {
		t.Fatalf("desktop tray configured = %v, want %v on %s", tray != nil, want, stdruntime.GOOS)
	}
}

func TestWebViewSmokeIsOptInAndReportsChecks(t *testing.T) {
	t.Setenv(webViewSmokeEnv, "")
	t.Setenv(webViewSmokeProfileEnv, "")
	if smoke := newWebViewSmokeFromEnv(nil); smoke != nil {
		t.Fatal("webview smoke enabled without explicit opt-in")
	}
	t.Setenv(webViewSmokeEnv, "1")
	smoke := newWebViewSmokeFromEnv(nil)
	if smoke == nil {
		t.Fatal("webview smoke was not enabled")
	}
	smoke.complete(validWebViewSmokeReport(), nil)
	report, err := smoke.wait()
	if err != nil {
		t.Fatalf("wait() error = %v", err)
	}
	if !report.OK ||
		len(report.Checks) != len(webViewSmokeRequiredChecks) ||
		!report.Checks["composition_guard"] ||
		!report.Checks["settings_pane_persistence"] ||
		!report.Checks["settings_pane_escape"] {
		t.Fatalf("report = %+v", report)
	}
}

func TestWebViewSmokeReportRequiresEveryCheckAndTrueOK(t *testing.T) {
	tests := []struct {
		name   string
		report *webViewSmokeReport
		want   string
	}{
		{name: "nil report", report: nil, want: "missing"},
		{name: "empty report", report: &webViewSmokeReport{OK: true, Checks: map[string]bool{}}, want: "no checks"},
		{name: "ok false", report: func() *webViewSmokeReport {
			report := validWebViewSmokeReport()
			report.OK = false
			return report
		}(), want: "ok flag"},
		{name: "missing required check", report: func() *webViewSmokeReport {
			report := validWebViewSmokeReport()
			delete(report.Checks, "tag_filter")
			return report
		}(), want: "missing required check"},
		{name: "required check false", report: func() *webViewSmokeReport {
			report := validWebViewSmokeReport()
			report.Checks["drag_pointer_selection"] = false
			return report
		}(), want: "failed"},
		{name: "extra check false", report: func() *webViewSmokeReport {
			report := validWebViewSmokeReport()
			report.Checks["unexpected_extra"] = false
			return report
		}(), want: "unexpected_extra"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateWebViewSmokeReport(tt.report)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("validateWebViewSmokeReport() error = %v, want substring %q", err, tt.want)
			}
		})
	}
	if err := validateWebViewSmokeReport(validWebViewSmokeReport()); err != nil {
		t.Fatalf("valid report rejected: %v", err)
	}
}

func TestAppStartupArmsSmokeWatchdog(t *testing.T) {
	smoke := &webViewSmoke{
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		timeout: time.Hour,
		done:    make(chan struct{}),
	}
	app := newApp(nil, nil)
	app.smoke = smoke
	app.startup(context.Background())
	smoke.mu.Lock()
	armed := smoke.armed
	smoke.mu.Unlock()
	if !armed {
		t.Fatal("App.startup did not arm the WebView smoke watchdog")
	}
	smoke.complete(nil, errors.New("test cleanup"))
}

func TestWebViewSmokeWatchdogQuitsBeforePageReady(t *testing.T) {
	smoke := &webViewSmoke{
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		timeout: 20 * time.Millisecond,
		done:    make(chan struct{}),
	}
	quit := make(chan struct{}, 1)
	smoke.armWatchdog(context.Background(), func(context.Context) { quit <- struct{}{} })
	select {
	case <-quit:
	case <-time.After(time.Second):
		t.Fatal("watchdog did not quit when page ready never arrived")
	}
	select {
	case <-smoke.done:
	case <-time.After(time.Second):
		t.Fatal("watchdog did not complete the smoke report")
	}
	if _, err := smoke.wait(); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("wait() error = %v, want timeout", err)
	}
}

func TestWebViewSmokeOwnsAndCleansTemporaryProfile(t *testing.T) {
	t.Setenv(webViewSmokeProfileEnv, "")
	smoke := &webViewSmoke{logger: slog.New(slog.NewTextHandler(io.Discard, nil)), profileDir: ""}
	if err := smoke.prepareProfile(); err != nil {
		t.Fatalf("prepareProfile() error = %v", err)
	}
	profile := smoke.profileDir
	if profile == "" {
		t.Fatal("profile directory was not allocated")
	}
	if _, err := os.Stat(profile); err != nil {
		t.Fatalf("stat temporary profile: %v", err)
	}
	if err := smoke.cleanupProfile(); err != nil {
		t.Fatalf("cleanupProfile() error = %v", err)
	}
	if _, err := os.Stat(profile); !os.IsNotExist(err) {
		t.Fatalf("temporary profile still exists: %v", err)
	}
}

func TestDesktopWindowUsesSmokeProfileForWindowsWebView(t *testing.T) {
	profile := filepath.Join(t.TempDir(), "webview-profile")
	opts := desktopWindowOptions(&App{smoke: &webViewSmoke{profileDir: profile}}, nil)
	if opts.Windows == nil || opts.Windows.WebviewUserDataPath != profile {
		t.Fatalf("Windows options = %+v, want WebviewUserDataPath %q", opts.Windows, profile)
	}
	if normal := desktopWindowOptions(&App{}, nil); normal.Windows != nil && normal.Windows.WebviewUserDataPath != "" {
		t.Fatalf("normal window unexpectedly set Windows profile: %+v", normal.Windows)
	}
}

func validWebViewSmokeReport() *webViewSmokeReport {
	checks := make(map[string]bool, len(webViewSmokeRequiredChecks))
	for _, name := range webViewSmokeRequiredChecks {
		checks[name] = true
	}
	return &webViewSmokeReport{OK: true, Checks: checks}
}

func TestDesktopWindowWiresDomReadySmokeHook(t *testing.T) {
	opts := desktopWindowOptions(&App{}, nil)
	if opts.OnDomReady == nil {
		t.Fatal("OnDomReady hook is not wired")
	}
}
