package desktop

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	webViewSmokeEnv          = "FLANKER_WEBVIEW_SMOKE"
	webViewSmokeTimeoutEnv   = "FLANKER_WEBVIEW_SMOKE_TIMEOUT"
	webViewSmokeProfileEnv   = "FLANKER_WEBVIEW_PROFILE_DIR"
	webViewSmokeEventName    = "flanker:webview-smoke"
	webViewSmokeProgressName = "flanker:webview-smoke-progress"
	defaultSmokeTimeout      = 90 * time.Second
	smokeWaitAfterExitLimit  = 5 * time.Second
)

var webViewSmokeRequiredChecks = []string{
	"connection_ready",
	"platform_shell",
	"platform_brand_visibility",
	"panel_left_icon",
	"window_controls_presence",
	"composition_guard",
	"quick_create_unicode",
	"tag_filter",
	"drag_pointer_selection",
	"nav_collapse_persistence",
	"settings_pane_persistence",
	"shortcut_meta_k",
	"shortcut_ctrl_k",
	"shortcut_meta_comma",
	"shortcut_ctrl_comma",
	"command_palette_escape",
	"dialog_escape",
	"scrolling",
	"window_resize",
	"responsive_390_no_overflow",
	"settings_pane_escape",
	"preferences_restored",
}

//go:embed webview_smoke.js
var webViewSmokeScript string

type webViewSmokeReport struct {
	OK     bool            `json:"ok"`
	Checks map[string]bool `json:"checks"`
	Error  string          `json:"error,omitempty"`
}

type webViewSmoke struct {
	logger       *slog.Logger
	timeout      time.Duration
	profileDir   string
	profileOwned bool

	mu         sync.Mutex
	ctx        context.Context
	quit       func(context.Context)
	timer      *time.Timer
	armed      bool
	injected   bool
	report     *webViewSmokeReport
	failed     error
	done       chan struct{}
	once       sync.Once
	eventsOnce sync.Once
}

func newWebViewSmokeFromEnv(logger *slog.Logger) *webViewSmoke {
	if strings.TrimSpace(os.Getenv(webViewSmokeEnv)) != "1" {
		return nil
	}
	timeout := defaultSmokeTimeout
	if raw := strings.TrimSpace(os.Getenv(webViewSmokeTimeoutEnv)); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
			timeout = time.Duration(seconds) * time.Second
		} else if parsed, err := time.ParseDuration(raw); err == nil && parsed > 0 {
			timeout = parsed
		}
	}
	profileDir := strings.TrimSpace(os.Getenv(webViewSmokeProfileEnv))
	if profileDir != "" {
		if absolute, err := filepath.Abs(profileDir); err == nil {
			profileDir = absolute
		}
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &webViewSmoke{
		logger:     logger,
		timeout:    timeout,
		profileDir: profileDir,
		done:       make(chan struct{}),
	}
}

func (s *webViewSmoke) prepareProfile() error {
	if s == nil {
		return nil
	}
	if s.profileDir == "" {
		dir, err := os.MkdirTemp("", "flanker-webview-profile-*")
		if err != nil {
			return fmt.Errorf("create WebView smoke profile: %w", err)
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			_ = os.RemoveAll(dir)
			return fmt.Errorf("secure WebView smoke profile: %w", err)
		}
		s.profileDir = dir
		s.profileOwned = true
		return nil
	}
	absolute, err := filepath.Abs(s.profileDir)
	if err != nil {
		return fmt.Errorf("resolve WebView smoke profile: %w", err)
	}
	if err := os.MkdirAll(absolute, 0o700); err != nil {
		return fmt.Errorf("create WebView smoke profile directory: %w", err)
	}
	if err := os.Chmod(absolute, 0o700); err != nil {
		return fmt.Errorf("secure WebView smoke profile directory: %w", err)
	}
	s.profileDir = absolute
	return nil
}

func (s *webViewSmoke) cleanupProfile() error {
	if s == nil || !s.profileOwned || s.profileDir == "" {
		return nil
	}
	if err := os.RemoveAll(s.profileDir); err != nil {
		return fmt.Errorf("remove WebView smoke profile: %w", err)
	}
	s.profileDir = ""
	return nil
}

func (a *App) domReady(ctx context.Context) {
	if a == nil || a.smoke == nil {
		return
	}
	a.smoke.inject(ctx)
}

func (s *webViewSmoke) armWatchdog(ctx context.Context, quit func(context.Context)) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if quit == nil {
		quit = runtime.Quit
	}
	s.mu.Lock()
	if s.armed {
		s.mu.Unlock()
		return
	}
	s.armed = true
	s.ctx = ctx
	s.quit = quit
	timeout := s.timeout
	if timeout <= 0 {
		timeout = defaultSmokeTimeout
	}
	s.timer = time.AfterFunc(timeout, func() {
		s.complete(nil, fmt.Errorf("webview smoke timed out after %s", timeout))
		quit(ctx)
	})
	s.mu.Unlock()
	s.logger.Info("starting WebView smoke watchdog", "timeout", timeout.String())
}

func (s *webViewSmoke) inject(ctx context.Context) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.armWatchdog(ctx, runtime.Quit)
	s.eventsOnce.Do(func() {
		runtime.EventsOn(ctx, webViewSmokeProgressName, func(optionalData ...interface{}) {
			if len(optionalData) == 0 {
				s.logger.Info("WebView smoke progress", "step", "empty")
				return
			}
			s.logger.Info("WebView smoke progress", "step", fmt.Sprint(optionalData...))
		})
		runtime.EventsOn(ctx, webViewSmokeEventName, func(optionalData ...interface{}) {
			if len(optionalData) == 0 {
				s.complete(nil, errors.New("webview smoke callback contained no data"))
				runtime.Quit(ctx)
				return
			}
			raw, ok := optionalData[0].(string)
			if !ok {
				s.complete(nil, errors.New("webview smoke callback data was not a string"))
				runtime.Quit(ctx)
				return
			}
			var report webViewSmokeReport
			if err := json.Unmarshal([]byte(raw), &report); err != nil {
				s.complete(nil, fmt.Errorf("decode webview smoke report: %w", err))
				runtime.Quit(ctx)
				return
			}
			s.complete(&report, nil)
			runtime.Quit(ctx)
		})
	})

	s.mu.Lock()
	if s.injected {
		s.mu.Unlock()
		return
	}
	select {
	case <-s.done:
		s.mu.Unlock()
		return
	default:
	}
	s.injected = true
	s.mu.Unlock()

	runtime.WindowExecJS(ctx, webViewSmokeScript)
	s.logger.Info("WebView smoke script injected")
}

func (s *webViewSmoke) complete(report *webViewSmokeReport, err error) {
	if s == nil {
		return
	}
	s.once.Do(func() {
		if err == nil {
			err = validateWebViewSmokeReport(report)
		}
		s.mu.Lock()
		if s.timer != nil {
			s.timer.Stop()
		}
		s.report = cloneSmokeReport(report)
		s.failed = err
		s.mu.Unlock()
		if report != nil {
			s.logger.Info("webview smoke report", "ok", report.OK, "checks", report.Checks, "error", report.Error, "validation_error", errorText(err))
		}
		if err != nil {
			s.logger.Error("webview smoke failed", "error", err)
		}
		close(s.done)
	})
}

func validateWebViewSmokeReport(report *webViewSmokeReport) error {
	if report == nil {
		return errors.New("webview smoke report is missing")
	}
	if len(report.Checks) == 0 {
		return errors.New("webview smoke report contained no checks")
	}
	if !report.OK {
		if report.Error != "" {
			return fmt.Errorf("webview smoke reported failure: %s", report.Error)
		}
		return errors.New("webview smoke report ok flag is false")
	}
	if report.Error != "" {
		return fmt.Errorf("webview smoke report has error with ok=true: %s", report.Error)
	}
	for _, name := range webViewSmokeRequiredChecks {
		passed, exists := report.Checks[name]
		if !exists {
			return fmt.Errorf("webview smoke report is missing required check %q", name)
		}
		if !passed {
			return fmt.Errorf("webview smoke required check %q failed", name)
		}
	}
	for name, passed := range report.Checks {
		if !passed {
			return fmt.Errorf("webview smoke check %q failed", name)
		}
	}
	return nil
}

func (s *webViewSmoke) wait() (webViewSmokeReport, error) {
	if s == nil {
		return webViewSmokeReport{}, errors.New("webview smoke is disabled")
	}
	select {
	case <-s.done:
	case <-time.After(smokeWaitAfterExitLimit):
		s.complete(nil, errors.New("webview smoke exited without reporting a result"))
		<-s.done
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed != nil {
		return webViewSmokeReport{}, s.failed
	}
	if s.report == nil {
		return webViewSmokeReport{}, errors.New("webview smoke produced no report")
	}
	return *cloneSmokeReport(s.report), nil
}

func cloneSmokeReport(report *webViewSmokeReport) *webViewSmokeReport {
	if report == nil {
		return nil
	}
	copied := *report
	copied.Checks = make(map[string]bool, len(report.Checks))
	for name, passed := range report.Checks {
		copied.Checks[name] = passed
	}
	return &copied
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
