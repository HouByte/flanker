package desktop

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/httpapi"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/mcpserver"
	"github.com/HouByte/flanker/internal/settings"
)

const (
	defaultLocalServiceListenAddr = "127.0.0.1:8720"
	localServiceReadHeaderTimeout = 5 * time.Second
	localServiceReadTimeout       = 5 * time.Second
	localServiceIdleTimeout       = 75 * time.Second
	localServiceShutdownTimeout   = 5 * time.Second
)

type localServiceRuntime struct {
	mu         sync.Mutex
	core       *core.Core
	addr       string
	logger     *slog.Logger
	running    bool
	endpoint   string
	cancel     context.CancelFunc
	server     *http.Server
	auth       *auth.Store
	currentKey string
	lastError  string
	serveDone  chan struct{}
	mcpDone    chan struct{}
}

func newLocalServiceRuntime(localCore *core.Core, addr string, logger *slog.Logger) *localServiceRuntime {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &localServiceRuntime{
		core:   localCore,
		addr:   addr,
		logger: logger,
	}
}

func (r *localServiceRuntime) Start(
	_ context.Context,
	principal identity.Principal,
	featureID string,
	apiKey string,
) (settings.RuntimeInfo, error) {
	if r == nil || r.core == nil {
		return settings.RuntimeInfo{Status: settings.FeatureError, Error: "本地服务运行时不可用"}, errors.New("local service runtime is unavailable")
	}
	if featureID != settings.FeatureLocalService {
		return settings.RuntimeInfo{Status: settings.FeatureError, Error: "当前本地服务未注册"}, errors.New("feature is not supported by local service runtime")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running {
		return settings.RuntimeInfo{Status: settings.FeatureRunning, Endpoint: r.endpoint}, nil
	}

	listener, err := net.Listen("tcp", r.addr)
	if err != nil {
		message := "无法启动本地服务，请检查端口是否已被占用"
		r.lastError = message
		return settings.RuntimeInfo{Status: settings.FeatureError, Error: message}, err
	}
	keyStore := auth.NewStore()
	if err := keyStore.AddKey(apiKey, auth.Grant{
		Principal: principal,
		Scopes:    capability.AllScopes(),
	}); err != nil {
		_ = listener.Close()
		message := "无法配置本地服务 API Key"
		r.lastError = message
		return settings.RuntimeInfo{Status: settings.FeatureError, Error: message}, err
	}

	mcpHandler, err := mcpserver.New(mcpserver.Options{
		Invoker:     r.core,
		Auth:        keyStore,
		EventLog:    r.core.EventLog(),
		Descriptors: r.core.Gateway().Registry(),
		Logger:      r.logger,
	})
	if err != nil {
		_ = listener.Close()
		message := "无法启动本地服务"
		r.lastError = message
		return settings.RuntimeInfo{Status: settings.FeatureError, Error: message}, err
	}
	handler, err := httpapi.New(httpapi.Options{
		Invoker:             r.core,
		Auth:                keyStore,
		EventLog:            r.core.EventLog(),
		MCPHandler:          mcpHandler.Handler(),
		Logger:              r.logger,
		PortalPrincipal:     r.core.Principal(),
		PortalVisitorSecret: r.core.PortalVisitorSecret(),
	})
	if err != nil {
		_ = listener.Close()
		message := "无法启动本地服务"
		r.lastError = message
		return settings.RuntimeInfo{Status: settings.FeatureError, Error: message}, err
	}

	runCtx, cancel := context.WithCancel(context.Background())
	server := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: localServiceReadHeaderTimeout,
		ReadTimeout:       localServiceReadTimeout,
		IdleTimeout:       localServiceIdleTimeout,
		BaseContext: func(net.Listener) context.Context {
			return runCtx
		},
	}
	serveDone := make(chan struct{})
	mcpDone := make(chan struct{})
	r.running = true
	r.cancel = cancel
	r.server = server
	r.auth = keyStore
	r.currentKey = apiKey
	r.endpoint = "http://" + listener.Addr().String() + "/flanker/mcp"
	r.lastError = ""
	r.serveDone = serveDone
	r.mcpDone = mcpDone

	go func() {
		defer close(serveDone)
		serveErr := server.Serve(listener)
		if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			r.mu.Lock()
			if r.server == server {
				r.running = false
				r.lastError = "本地服务已停止"
			}
			r.mu.Unlock()
			r.logger.Error("local service HTTP server stopped unexpectedly", "error", serveErr)
		}
	}()
	go func() {
		defer close(mcpDone)
		if runErr := mcpHandler.Run(runCtx); runErr != nil && runCtx.Err() == nil {
			r.mu.Lock()
			if r.server == server {
				r.running = false
				r.lastError = "本地服务通知已停止"
			}
			r.mu.Unlock()
			r.logger.Error("local service notification worker stopped unexpectedly", "error", runErr)
		}
	}()
	r.logger.Info("local service started", "addr", listener.Addr().String())
	return settings.RuntimeInfo{Status: settings.FeatureRunning, Endpoint: r.endpoint}, nil
}

func (r *localServiceRuntime) Stop(ctx context.Context, featureID string) error {
	if r == nil || featureID != settings.FeatureLocalService {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}
	r.mu.Lock()
	if !r.running && r.server == nil {
		r.mu.Unlock()
		return nil
	}
	cancel := r.cancel
	server := r.server
	serveDone := r.serveDone
	mcpDone := r.mcpDone
	r.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if server != nil {
		shutdownCtx, shutdownCancel := context.WithTimeout(ctx, localServiceShutdownTimeout)
		shutdownErr := server.Shutdown(shutdownCtx)
		shutdownCancel()
		if shutdownErr != nil {
			_ = server.Close()
		}
	}
	waitChannel(serveDone, localServiceShutdownTimeout)
	waitChannel(mcpDone, localServiceShutdownTimeout)

	r.mu.Lock()
	r.running = false
	r.endpoint = ""
	r.cancel = nil
	r.server = nil
	r.auth = nil
	r.currentKey = ""
	r.lastError = ""
	r.serveDone = nil
	r.mcpDone = nil
	r.mu.Unlock()
	r.logger.Info("local service stopped")
	return nil
}

func (r *localServiceRuntime) UpdateKey(_ context.Context, featureID, oldKey, newKey string) error {
	if r == nil || featureID != settings.FeatureLocalService {
		return errors.New("feature is not supported by local service runtime")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.running || r.auth == nil {
		return nil
	}
	if oldKey != r.currentKey {
		return errors.New("current API key does not match")
	}
	if err := r.auth.ReplaceKey(oldKey, newKey); err != nil {
		return err
	}
	r.currentKey = newKey
	return nil
}

func (r *localServiceRuntime) Endpoint(featureID string) string {
	if r == nil || featureID != settings.FeatureLocalService || r.addr == "" {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.endpoint != "" {
		return r.endpoint
	}
	return "http://" + r.addr + "/flanker/mcp"
}

func (r *localServiceRuntime) Status(featureID string) settings.RuntimeInfo {
	if r == nil || r.core == nil || featureID != settings.FeatureLocalService {
		return settings.RuntimeInfo{Status: settings.FeatureStopped}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.lastError != "" {
		return settings.RuntimeInfo{Status: settings.FeatureError, Error: r.lastError}
	}
	if r.running {
		return settings.RuntimeInfo{Status: settings.FeatureRunning, Endpoint: r.endpoint}
	}
	return settings.RuntimeInfo{Status: settings.FeatureStopped}
}

func waitChannel(done <-chan struct{}, timeout time.Duration) {
	if done == nil {
		return
	}
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}
