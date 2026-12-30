package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	stdruntime "runtime"
	"sync"
	"time"

	"github.com/HouByte/flanker/internal/buildinfo"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/logging"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/settings"
	"github.com/HouByte/flanker/internal/updater"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	wailsWindows "github.com/wailsapp/wails/v2/pkg/options/windows"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const appName = "Flanker"

// appEdition separates local test builds from the released application.
var appEdition = config.EditionRelease

// singleInstanceID returns the lock identity of the running edition.
func singleInstanceID() string {
	if appEdition == config.EditionBeta {
		return "io.github.houbyte.flanker.beta"
	}
	return "io.github.houbyte.flanker"
}

// appDisplayName returns the user visible name of the running edition.
func appDisplayName() string {
	if appEdition == config.EditionBeta {
		return "Flanker(Beta)"
	}
	return appName
}

type desktopCore interface {
	Principal() identity.Principal
	InvokeJSON(ctx context.Context, raw []byte, fallbackRequestID string) gateway.Envelope
	Start(ctx context.Context, sink eventstream.Sink) error
	Shutdown(ctx context.Context) error
}

type desktopTray interface {
	Start(ctx context.Context)
	Stop()
}

type updateController interface {
	Snapshot() updater.Snapshot
	Prepare(context.Context) error
	StartUpdate(int) error
}

// AppInfo describes the running desktop application shell.
type AppInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// App is the Wails binding surface for desktop infrastructure.
type App struct {
	logger   *slog.Logger
	core     desktopCore
	settings *settings.Service
	smoke    *webViewSmoke
	tray     desktopTray
	updates  updateController
	quit     func()

	mu       sync.Mutex
	ctx      context.Context
	ids      platform.Generator
	active   map[string]map[uint64]context.CancelFunc
	nextCanc uint64
}

func newApp(localCore desktopCore, logger *slog.Logger) *App {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &App{
		logger: logger,
		core:   localCore,
		ids:    platform.NewULIDGenerator(),
		active: make(map[string]map[uint64]context.CancelFunc),
	}
}

// Info returns static application metadata without exposing host details.
func (a *App) Info() AppInfo {
	return AppInfo{Name: appDisplayName(), Version: buildinfo.Version}
}

// SelectDirectory opens the native directory picker and returns an empty string when cancelled.
func (a *App) SelectDirectory(title string) (string, error) {
	if a == nil {
		return "", errors.New("desktop shell is unavailable")
	}
	selected, err := runtime.OpenDirectoryDialog(a.baseContext(), runtime.OpenDialogOptions{Title: title})
	if err != nil {
		return "", err
	}
	return selected, nil
}

// UpdateStatus returns the current update presentation state and last consumed result.
func (a *App) UpdateStatus() updater.Snapshot {
	if a == nil || a.updates == nil {
		return updater.Snapshot{
			State: "unavailable",
			Error: &updater.Failure{Code: "updater_unavailable", Message: updater.ErrUnavailable.Error()},
		}
	}
	return a.updates.Snapshot()
}

// CheckForUpdate discovers, downloads and verifies an update in the current channel.
func (a *App) CheckForUpdate() error {
	if a == nil || a.updates == nil {
		return updater.ErrUnavailable
	}
	if err := a.updates.Prepare(a.baseContext()); err != nil {
		a.logError("check for update failed", "error", err)
		return err
	}
	return nil
}

// RestartForUpdate hands the prepared release to the platform installer, then asks Wails to run its normal shutdown.
func (a *App) RestartForUpdate() error {
	if a == nil || a.updates == nil {
		return updater.ErrUnavailable
	}
	if err := a.updates.StartUpdate(os.Getpid()); err != nil {
		a.logError("start update installation failed", "error", err)
		return err
	}
	if a.quit == nil {
		return errors.New("desktop quit is unavailable")
	}
	a.quit()
	return nil
}

func (a *App) emitUpdate(event updater.Event) {
	a.mu.Lock()
	ctx := a.ctx
	a.mu.Unlock()
	if ctx != nil {
		runtime.EventsEmit(ctx, updater.EventName, event)
	}
	if event.Event == "update.error" {
		a.logError("update reported failure", "code", event.Code, "error", event.Message)
	}
}

func (a *App) logError(message string, args ...any) {
	if a != nil && a.logger != nil {
		a.logger.Error(message, args...)
	}
}

// Invoke executes one JSON capability request and always returns a structured JSON envelope.
func (a *App) Invoke(requestJSON string) string {
	if a == nil {
		return `{"request_id":"","error":{"code":"internal_error","message":"local core is unavailable"}}`
	}
	requestID := a.requestIDHint(requestJSON)
	if requestID == "" {
		requestID = a.nextRequestID()
	}

	if a.core == nil {
		encoded, _ := json.Marshal(gateway.Envelope{
			RequestID: requestID,
			Error:     &gateway.Error{Code: gateway.CodeInternal, Message: "local core is unavailable"},
		})
		return string(encoded)
	}

	baseCtx := a.baseContext()
	requestCtx, cancel := context.WithCancel(baseCtx)
	token := a.registerCancel(requestID, cancel)
	defer func() {
		a.unregisterCancel(requestID, token)
		cancel()
	}()

	response := a.core.InvokeJSON(requestCtx, []byte(requestJSON), requestID)
	if response.RequestID == "" {
		response.RequestID = requestID
	}
	encoded, err := json.Marshal(response)
	if err != nil {
		if a.logger != nil {
			a.logger.Error("encode capability response failed", "request_id", requestID, "error", err)
		}
		fallback, _ := json.Marshal(gateway.Envelope{
			RequestID: requestID,
			Error:     &gateway.Error{Code: gateway.CodeInternal, Message: "local core returned an invalid response"},
		})
		return string(fallback)
	}
	return string(encoded)
}

// Cancel requests cancellation of all in-flight invocations sharing requestID.
func (a *App) Cancel(requestID string) {
	if a == nil || requestID == "" {
		return
	}
	a.mu.Lock()
	cancels := a.active[requestID]
	delete(a.active, requestID)
	a.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
}

func (a *App) startup(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	a.mu.Unlock()

	if a.smoke != nil {
		a.smoke.armWatchdog(ctx, runtime.Quit)
	}
	if a.tray != nil {
		a.tray.Start(ctx)
	}
	if a.logger != nil {
		a.logger.Info("desktop shell ready")
	}
	if a.core == nil {
		return
	}
	if err := a.core.Start(ctx, wailsEventSink{ctx: ctx}); err != nil {
		if a.logger != nil {
			a.logger.Error("start local core pipelines failed", "error", err)
		}
		return
	}
	if a.settings != nil {
		if err := a.settings.Initialize(ctx, a.core.Principal()); err != nil && a.logger != nil {
			a.logger.Error("start local features failed", "error", err)
		}
	}
}

func (a *App) shutdown(_ context.Context) {
	a.cancelAll()
	if a.core != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if a.settings != nil {
			if err := a.settings.Close(closeCtx); err != nil && a.logger != nil {
				a.logger.Error("shutdown local features failed", "error", err)
			}
		}
		if err := a.core.Shutdown(closeCtx); err != nil && a.logger != nil {
			a.logger.Error("shutdown local core failed", "error", err)
		}
		cancel()
	}
	if a.logger != nil {
		a.logger.Info("desktop shell stopped")
	}
}

func (a *App) baseContext() context.Context {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *App) requestIDHint(raw string) string {
	var envelope struct {
		RequestID json.RawMessage `json:"request_id"`
	}
	if json.Unmarshal([]byte(raw), &envelope) != nil || len(envelope.RequestID) == 0 {
		return ""
	}
	var value string
	if json.Unmarshal(envelope.RequestID, &value) != nil || !validRequestIDHint(value) {
		return ""
	}
	return value
}

func (a *App) nextRequestID() string {
	a.mu.Lock()
	if a.ids == nil {
		a.ids = platform.NewULIDGenerator()
	}
	ids := a.ids
	a.mu.Unlock()
	if id, err := ids.NewID(); err == nil {
		return "req_" + id.String()
	}
	return fmt.Sprintf("req_%d", time.Now().UTC().UnixNano())
}

func (a *App) registerCancel(requestID string, cancel context.CancelFunc) uint64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.active == nil {
		a.active = make(map[string]map[uint64]context.CancelFunc)
	}
	if a.active[requestID] == nil {
		a.active[requestID] = make(map[uint64]context.CancelFunc)
	}
	a.nextCanc++
	token := a.nextCanc
	a.active[requestID][token] = cancel
	return token
}

func (a *App) unregisterCancel(requestID string, token uint64) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entries := a.active[requestID]
	if entries == nil {
		return
	}
	delete(entries, token)
	if len(entries) == 0 {
		delete(a.active, requestID)
	}
}

func (a *App) cancelAll() {
	a.mu.Lock()
	all := a.active
	a.active = make(map[string]map[uint64]context.CancelFunc)
	a.mu.Unlock()
	for _, entries := range all {
		for _, cancel := range entries {
			cancel()
		}
	}
}

func validRequestIDHint(value string) bool {
	if len(value) == 0 || len(value) > 128 {
		return false
	}
	for i := 0; i < len(value); i++ {
		if value[i] < 0x21 || value[i] > 0x7e {
			return false
		}
	}
	return true
}

type wailsEventSink struct {
	ctx context.Context
}

func (s wailsEventSink) Publish(ctx context.Context, batches []eventstream.Batch) error {
	if s.ctx == nil {
		return errors.New("wails runtime context is unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	runtime.EventsEmit(s.ctx, eventstream.EventName, eventstream.Envelope{Batches: batches, Cursor: eventstream.MaxBatchCursor(batches)})
	return nil
}

func openDesktopCore(cfg config.Config, logger *slog.Logger, extra ...capability.Definition) (*core.Core, error) {
	return core.Open(context.Background(), cfg, core.Options{Logger: logger, ExtraDefinitions: extra})
}

func applyPlatformWindowOptions(opts *options.App, goos string) {
	if opts == nil {
		return
	}
	switch goos {
	case "darwin":
		opts.Frameless = false
		opts.HideWindowOnClose = true
		if opts.Mac == nil {
			opts.Mac = &mac.Options{}
		}
		opts.Mac.TitleBar = mac.TitleBarHiddenInset()
	case "windows":
		opts.Frameless = true
		opts.HideWindowOnClose = true
		if opts.Windows == nil {
			opts.Windows = &wailsWindows.Options{}
		}
		opts.Windows.DisableFramelessWindowDecorations = false
	}
}

func desktopWindowOptions(app *App, assets fs.FS) *options.App {
	var windowsOptions *wailsWindows.Options
	if app != nil && app.smoke != nil && app.smoke.profileDir != "" {
		windowsOptions = &wailsWindows.Options{WebviewUserDataPath: app.smoke.profileDir}
	}
	opts := &options.App{
		Title:            appDisplayName(),
		Width:            1120,
		Height:           720,
		MinWidth:         390,
		MinHeight:        560,
		BackgroundColour: &options.RGBA{R: 255, G: 255, B: 255, A: 1},
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		OnStartup:  app.startup,
		OnDomReady: app.domReady,
		OnShutdown: app.shutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId: singleInstanceID(),
			OnSecondInstanceLaunch: func(options.SecondInstanceData) {
				// The running instance keeps the window; the second process exits.
			},
		},
		Windows: windowsOptions,
		Bind: []interface{}{
			app,
		},
	}
	if stdruntime.GOOS == "darwin" {
		opts.Menu = desktopApplicationMenu(app)
		opts.Mac = &mac.Options{
			About: &mac.AboutInfo{
				Title:   appDisplayName() + " " + buildinfo.Version,
				Message: "Local-first personal Agent workbench\nCopyright (c) 2026 HouByte\nMIT License",
			},
		}
	}
	applyPlatformWindowOptions(opts, stdruntime.GOOS)
	return opts
}

// Run starts the Wails desktop shell with the supplied frontend assets.
func Run(assets fs.FS) error {
	app := newApp(nil, nil)
	app.quit = func() { runtime.Quit(app.baseContext()) }
	app.smoke = newWebViewSmokeFromEnv(nil)
	var localCore *core.Core

	if !buildinfo.BindingsBuild {
		cfg, err := config.LoadForEdition(appEdition)
		if err != nil {
			return fault.Wrap(err, "load configuration")
		}
		if err := cfg.EnsureDataDir(); err != nil {
			return fault.Wrap(err, "prepare application data")
		}

		logger := logging.New(os.Stderr, cfg.LogLevel)
		app.logger = logger
		if app.smoke != nil {
			app.smoke.logger = logger
			if err := app.smoke.prepareProfile(); err != nil {
				return fault.Wrap(err, "prepare WebView smoke profile")
			}
		}
		logger.Info("starting desktop application", "version", buildinfo.Version, "data_dir", cfg.DataDir)
		if executable, executableErr := os.Executable(); executableErr == nil {
			if err := configureUpdater(app, executable, cfg.DataDir, buildinfo.Version, logger); err != nil {
				logger.Warn("desktop updater unavailable", "error", err)
			}
		} else {
			logger.Warn("desktop updater unavailable", "error", executableErr)
		}

		settingsService, err := settings.NewService(cfg.DataDir, logger)
		if err != nil {
			return fault.Wrap(err, "load local settings")
		}
		localCore, err = openDesktopCore(cfg, logger, settings.CapabilityDefinitions(settingsService)...)
		if err != nil {
			return fault.Wrap(err, "open local core")
		}
		if _, err := settingsService.EnsureKey(); err != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = localCore.Shutdown(closeCtx)
			cancel()
			return fault.Wrap(err, "initialize local API key")
		}
		if err := settingsService.AttachRuntime(
			settings.FeatureLocalService,
			newLocalServiceRuntime(localCore, defaultLocalServiceListenAddr, logger),
		); err != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = localCore.Shutdown(closeCtx)
			cancel()
			return fault.Wrap(err, "attach local service runtime")
		}
		app.core = localCore
		app.settings = settingsService
	}

	app.tray = newDesktopTray(app, appDisplayName(), app.logger)
	runErr := wails.Run(desktopWindowOptions(app, assets))
	if app.tray != nil {
		app.tray.Stop()
	}
	if localCore != nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		if app.settings != nil {
			_ = app.settings.Close(closeCtx)
		}
		_ = localCore.Shutdown(closeCtx)
		cancel()
	}
	profileErr := app.smoke.cleanupProfile()
	if runErr != nil {
		if app.smoke != nil {
			app.smoke.complete(nil, runErr)
		}
		return errors.Join(fault.Wrap(runErr, "run desktop application"), profileErr)
	}
	if app.smoke != nil {
		report, smokeErr := app.smoke.wait()
		if smokeErr != nil {
			return errors.Join(fault.Wrap(smokeErr, "run WebView smoke"), profileErr)
		}
		if !report.OK {
			return errors.Join(fmt.Errorf("WebView smoke failed: %s", report.Error), profileErr)
		}
		app.logger.Info("WebView smoke passed", "checks", len(report.Checks))
	}
	if profileErr != nil {
		return profileErr
	}
	return nil
}

func configureUpdater(app *App, executable, dataDir, currentVersion string, logger *slog.Logger) error {
	if appEdition != config.EditionRelease {
		// A test edition never installs a release over the installed application.
		return nil
	}
	manifest, err := updater.PackagedManifest(executable)
	if err != nil {
		return err
	}
	relaunch, err := updater.ApplicationPath(executable)
	if err != nil {
		return err
	}
	manager, err := updater.New(updater.Options{
		ManifestPath:   manifest,
		StableDir:      filepath.Join(dataDir, "updater"),
		RelaunchPath:   relaunch,
		CurrentVersion: currentVersion,
		Channel:        updater.DefaultChannel,
		Emit:           app.emitUpdate,
	})
	if err != nil {
		return err
	}
	result, resultErr := manager.ConsumeResult()
	if result != nil && logger != nil {
		if result.Status == "updated" {
			logger.Info("consumed update result", "version", result.Version, "previous_version", result.PreviousVersion, "status", result.Status)
		} else {
			args := []any{"version", result.Version, "previous_version", result.PreviousVersion, "status", result.Status}
			if result.Error != nil {
				args = append(args, "error_code", result.Error.Code, "error", result.Error.Message)
			}
			logger.Error("previous update did not complete", args...)
		}
	}
	app.updates = manager
	return resultErr
}
