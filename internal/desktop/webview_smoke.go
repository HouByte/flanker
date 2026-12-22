package desktop

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	webViewSmokeEnv          = "FLANKER_WEBVIEW_SMOKE"
	webViewSmokeTimeoutEnv   = "FLANKER_WEBVIEW_SMOKE_TIMEOUT"
	webViewSmokeEventName    = "flanker:webview-smoke"
	webViewSmokeProgressName = "flanker:webview-smoke-progress"
	defaultSmokeTimeout      = 90 * time.Second
	smokeWaitAfterExitLimit  = 5 * time.Second
)

//go:embed webview_smoke.js
var webViewSmokeScript string

type webViewSmokeReport struct {
	OK     bool            `json:"ok"`
	Checks map[string]bool `json:"checks"`
	Error  string          `json:"error,omitempty"`
}

type webViewSmoke struct {
	logger  *slog.Logger
	timeout time.Duration

	mu     sync.Mutex
	ctx    context.Context
	timer  *time.Timer
	report *webViewSmokeReport
	failed error
	done   chan struct{}
	once   sync.Once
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
	if logger == nil {
		logger = slog.Default()
	}
	return &webViewSmoke{
		logger:  logger,
		timeout: timeout,
		done:    make(chan struct{}),
	}
}

func (a *App) domReady(ctx context.Context) {
	if a == nil || a.smoke == nil {
		return
	}
	a.smoke.start(ctx)
}

func (s *webViewSmoke) start(ctx context.Context) {
	if s == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	s.logger.Info("starting WebView smoke", "timeout", s.timeout.String())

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
		if len(report.Checks) == 0 {
			s.complete(nil, errors.New("webview smoke report contained no checks"))
			runtime.Quit(ctx)
			return
		}
		if report.OK {
			for name, passed := range report.Checks {
				if !passed {
					report.OK = false
					if report.Error == "" {
						report.Error = "webview check failed: " + name
					}
					break
				}
			}
		}
		s.complete(&report, nil)
		runtime.Quit(ctx)
	})

	s.mu.Lock()
	s.timer = time.AfterFunc(s.timeout, func() {
		s.complete(nil, fmt.Errorf("webview smoke timed out after %s", s.timeout))
		runtime.Quit(ctx)
	})
	s.mu.Unlock()

	runtime.WindowExecJS(ctx, webViewSmokeScript)
	s.logger.Info("WebView smoke script injected")
}

func (s *webViewSmoke) complete(report *webViewSmokeReport, err error) {
	if s == nil {
		return
	}
	s.once.Do(func() {
		s.mu.Lock()
		if s.timer != nil {
			s.timer.Stop()
		}
		s.report = cloneSmokeReport(report)
		s.failed = err
		s.mu.Unlock()
		if report != nil {
			s.logger.Info("webview smoke report", "ok", report.OK, "checks", report.Checks, "error", report.Error)
		} else if err != nil {
			s.logger.Error("webview smoke failed before report", "error", err)
		}
		close(s.done)
	})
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
