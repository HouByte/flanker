package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/httpapi"
	"github.com/HouByte/flanker/internal/logging"
	"github.com/HouByte/flanker/internal/mcpserver"
	"github.com/HouByte/flanker/internal/serverconfig"
)

const (
	shutdownTimeout       = 10 * time.Second
	httpReadHeaderTimeout = 5 * time.Second
	httpReadTimeout       = 5 * time.Second
	httpIdleTimeout       = 75 * time.Second
	httpMaxHeaderBytes    = 1 << 20
)

type httpServerTimeouts struct {
	readHeader time.Duration
	read       time.Duration
	idle       time.Duration
}

var defaultHTTPServerTimeouts = httpServerTimeouts{
	readHeader: httpReadHeaderTimeout,
	read:       httpReadTimeout,
	idle:       httpIdleTimeout,
}

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "flanker-server: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	appCfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("load application config: %w", err)
	}
	serverCfg, err := serverconfig.Load(os.LookupEnv)
	if err != nil {
		return fmt.Errorf("load server config: %w", err)
	}
	logger := logging.New(os.Stderr, appCfg.LogLevel)
	logger.Info("starting standalone server", "addr", serverCfg.Addr)

	local, err := core.Open(ctx, appCfg, core.Options{Logger: logger})
	if err != nil {
		return fmt.Errorf("open core: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := local.Shutdown(shutdownCtx); err != nil && !errors.Is(err, context.Canceled) {
			logger.Error("close core failed", "error", err)
		}
	}()

	authStore := auth.NewStore()
	if err := authStore.AddKey(serverCfg.Key, auth.Grant{
		Principal: local.Principal(),
		Scopes:    serverCfg.Scopes,
	}); err != nil {
		return fmt.Errorf("configure API key: %w", err)
	}

	mcpHandler, err := mcpserver.New(mcpserver.Options{
		Invoker:     local,
		Auth:        authStore,
		EventLog:    local.EventLog(),
		Descriptors: local.Gateway().Registry(),
		Logger:      logger,
	})
	if err != nil {
		return fmt.Errorf("configure MCP server: %w", err)
	}
	httpHandler, err := httpapi.New(httpapi.Options{
		Invoker:             local,
		Auth:                authStore,
		EventLog:            local.EventLog(),
		MCPHandler:          mcpHandler.Handler(),
		AllowedOrigins:      serverCfg.AllowedOrigins,
		Logger:              logger,
		PortalPrincipal:     local.Principal(),
		PortalVisitorSecret: local.PortalVisitorSecret(),
	})
	if err != nil {
		return fmt.Errorf("configure HTTP server: %w", err)
	}
	if err := local.Start(ctx, eventstream.DiscardSink{}); err != nil {
		return fmt.Errorf("start core workers: %w", err)
	}

	workerCtx, cancelWorkers := context.WithCancel(ctx)
	defer cancelWorkers()
	mcpErr := make(chan error, 1)
	go func() {
		mcpErr <- mcpHandler.Run(workerCtx)
	}()

	listener, err := net.Listen("tcp", serverCfg.Addr)
	if err != nil {
		return fmt.Errorf("listen on configured address: %w", err)
	}
	httpServer := newHTTPServer(httpHandler, func(net.Listener) context.Context {
		return workerCtx
	}, defaultHTTPServerTimeouts)
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- httpServer.Serve(listener)
	}()
	logger.Info("standalone server listening", "addr", listener.Addr().String())

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("standalone server shutting down")
	case err := <-serveErr:
		if !errors.Is(err, http.ErrServerClosed) {
			runErr = fmt.Errorf("serve HTTP: %w", err)
		}
	case err := <-mcpErr:
		if err != nil {
			runErr = fmt.Errorf("run MCP notifications: %w", err)
		} else {
			runErr = errors.New("MCP notification worker stopped unexpectedly")
		}
	}
	cancelWorkers()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		_ = httpServer.Close()
		if runErr == nil {
			runErr = fmt.Errorf("shutdown HTTP server: %w", err)
		}
	}
	cancel()
	if err := local.Shutdown(shutdownCtx); err != nil && runErr == nil && !errors.Is(err, context.Canceled) {
		runErr = fmt.Errorf("shutdown core: %w", err)
	}
	return runErr
}

func newHTTPServer(handler http.Handler, baseContext func(net.Listener) context.Context, timeouts httpServerTimeouts) *http.Server {
	return &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: timeouts.readHeader,
		ReadTimeout:       timeouts.read,
		IdleTimeout:       timeouts.idle,
		MaxHeaderBytes:    httpMaxHeaderBytes,
		BaseContext:       baseContext,
	}
}
