package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

func TestHTTPServerTimeoutsProtectShutdownAndAllowSSE(t *testing.T) {
	t.Parallel()
	server := newHTTPServer(nil, nil, defaultHTTPServerTimeouts)
	if server.ReadTimeout <= 0 || server.ReadTimeout >= shutdownTimeout {
		t.Fatalf("ReadTimeout = %v, want positive and below shutdown timeout %v", server.ReadTimeout, shutdownTimeout)
	}
	if server.ReadHeaderTimeout <= 0 || server.ReadHeaderTimeout > server.ReadTimeout {
		t.Fatalf("ReadHeaderTimeout = %v, want positive and <= ReadTimeout %v", server.ReadHeaderTimeout, server.ReadTimeout)
	}
	if server.IdleTimeout <= 0 {
		t.Fatalf("IdleTimeout = %v, want positive", server.IdleTimeout)
	}
	if server.WriteTimeout != 0 {
		t.Fatalf("WriteTimeout = %v, want 0 so SSE responses remain long-lived", server.WriteTimeout)
	}
}

func TestSlowAuthenticatedBodyDoesNotBlockShutdownPastReadTimeout(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	entered := make(chan struct{})
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			w.WriteHeader(http.StatusRequestTimeout)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	server := newHTTPServer(handler, func(net.Listener) context.Context {
		return context.Background()
	}, httpServerTimeouts{readHeader: 500 * time.Millisecond, read: 150 * time.Millisecond, idle: time.Second})
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- server.Serve(listener)
	}()

	conn, err := net.DialTimeout("tcp", listener.Addr().String(), time.Second)
	if err != nil {
		_ = server.Close()
		t.Fatalf("dial server: %v", err)
	}
	defer conn.Close()
	rawRequest := fmt.Sprintf(
		"POST /flanker/mcp HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer slow-test-token\r\nContent-Type: application/json\r\nContent-Length: 8\r\n\r\n{",
		listener.Addr().String(),
	)
	if _, err := io.WriteString(conn, rawRequest); err != nil {
		_ = server.Close()
		t.Fatalf("write slow request: %v", err)
	}
	select {
	case <-entered:
	case <-time.After(time.Second):
		_ = server.Close()
		t.Fatal("server did not enter handler for slow request")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		t.Fatalf("Shutdown() error = %v after %v", err, time.Since(start))
	}
	if elapsed := time.Since(start); elapsed >= 1800*time.Millisecond {
		t.Fatalf("Shutdown() took %v, want bounded well below the shutdown timeout", elapsed)
	}
	select {
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			t.Fatalf("Serve() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Serve() did not exit after Shutdown")
	}
}
