package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/HouByte/flanker/internal/auth"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/config"
	"github.com/HouByte/flanker/internal/core"
	"github.com/HouByte/flanker/internal/eventstream"
	"github.com/HouByte/flanker/internal/httpapi"
	"github.com/HouByte/flanker/internal/mcpserver"
	"github.com/HouByte/flanker/internal/platform"
)

const (
	fullToken      = "flanker-full-test-token"
	readToken      = "flanker-read-test-token"
	limitedToken   = "flanker-limited-test-token"
	workspaceToken = "flanker-workspace-test-token"
	writeOnlyToken = "flanker-write-only-test-token"
)

type testHarness struct {
	t           *testing.T
	core        *core.Core
	auth        *auth.Store
	mcp         *mcpserver.Server
	api         *httpapi.Server
	server      *httptest.Server
	workspaceID platform.ID
	dbPath      string
	cancel      context.CancelFunc
}

func newTestHarness(t *testing.T) *testHarness {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	dataDir := filepath.Join(t.TempDir(), "data")
	local, err := core.Open(ctx, config.Config{DataDir: dataDir}, core.Options{
		EventMergeWindow:   2 * time.Millisecond,
		OutboxPollInterval: 5 * time.Millisecond,
		ReminderInterval:   time.Hour,
	})
	if err != nil {
		cancel()
		t.Fatalf("core.Open(): %v", err)
	}
	store := auth.NewStore()
	if err := store.AddToken(fullToken, auth.Grant{Principal: local.Principal(), Scopes: capability.AllScopes()}); err != nil {
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("add full token: %v", err)
	}
	readScopes := []capability.Scope{
		capability.ScopeWorkspaceRead, capability.ScopeTodoRead, capability.ScopeTagRead,
	}
	if err := store.AddToken(readToken, auth.Grant{Principal: local.Principal(), Scopes: readScopes}); err != nil {
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("add read token: %v", err)
	}
	if err := store.AddToken(limitedToken, auth.Grant{Principal: local.Principal(), Scopes: []capability.Scope{capability.ScopeTodoRead}}); err != nil {
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("add limited token: %v", err)
	}
	if err := store.AddToken(workspaceToken, auth.Grant{Principal: local.Principal(), Scopes: []capability.Scope{capability.ScopeWorkspaceRead}}); err != nil {
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("add workspace token: %v", err)
	}
	writeScopes := []capability.Scope{capability.ScopeTodoRead, capability.ScopeTodoWrite}
	if err := store.AddToken(writeOnlyToken, auth.Grant{Principal: local.Principal(), Scopes: writeScopes}); err != nil {
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("add write-only token: %v", err)
	}
	mcpServer, err := mcpserver.New(mcpserver.Options{
		Invoker: local, Auth: store, EventLog: local.EventLog(),
		Descriptors: local.Gateway().Registry(), PollInterval: 5 * time.Millisecond,
	})
	if err != nil {
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("mcpserver.New(): %v", err)
	}
	api, err := httpapi.New(httpapi.Options{
		Invoker: local, Auth: store, EventLog: local.EventLog(), MCPHandler: mcpServer.Handler(),
		AllowedOrigins: []string{"https://portal.example.test"},
		SSEPoll:        5 * time.Millisecond,
		SSEKeepAlive:   20 * time.Millisecond,
		MaxBodyBytes:   4096,
	})
	if err != nil {
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("httpapi.New(): %v", err)
	}
	server := httptest.NewServer(api)
	if err := local.Start(ctx, eventstream.DiscardSink{}); err != nil {
		server.Close()
		cancel()
		_ = local.Shutdown(context.Background())
		t.Fatalf("core.Start(): %v", err)
	}
	h := &testHarness{
		t: t, core: local, auth: store, mcp: mcpServer, api: api, server: server,
		workspaceID: local.Principal().WorkspaceID(), dbPath: filepath.Join(dataDir, "flanker.db"), cancel: cancel,
	}
	go func() {
		_ = mcpServer.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		server.Close()
		shutdownCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if err := local.Shutdown(shutdownCtx); err != nil {
			t.Errorf("core.Shutdown(): %v", err)
		}
	})
	return h
}

func (h *testHarness) request(method, path, token string, headers map[string]string, body any) (int, http.Header, []byte) {
	h.t.Helper()
	var reader io.Reader
	if body != nil {
		switch value := body.(type) {
		case []byte:
			reader = bytes.NewReader(value)
		case string:
			reader = bytes.NewBufferString(value)
		default:
			encoded, err := json.Marshal(value)
			if err != nil {
				h.t.Fatalf("marshal request body: %v", err)
			}
			reader = bytes.NewReader(encoded)
		}
	}
	req, err := http.NewRequest(method, h.server.URL+path, reader)
	if err != nil {
		h.t.Fatalf("new request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := h.server.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		h.t.Fatalf("read response: %v", err)
	}
	return resp.StatusCode, resp.Header.Clone(), respBody
}

func decodeDataEnvelope(t *testing.T, body []byte, dst any) string {
	t.Helper()
	var envelope struct {
		RequestID string          `json:"request_id"`
		Data      json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(body, &envelope); err != nil {
		t.Fatalf("decode envelope %s: %v", body, err)
	}
	if envelope.RequestID == "" {
		t.Fatalf("response envelope missing request_id: %s", body)
	}
	if dst != nil {
		if err := json.Unmarshal(envelope.Data, dst); err != nil {
			t.Fatalf("decode envelope data %s: %v", envelope.Data, err)
		}
	}
	return envelope.RequestID
}

func decodeProblem(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var result map[string]any
	if err := json.Unmarshal(body, &result); err != nil {
		t.Fatalf("decode problem %s: %v", body, err)
	}
	return result
}

type bearerRoundTripper struct {
	base  http.RoundTripper
	token string
}

func (t bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(clone)
}

func (h *testHarness) connectMCP(token, version string, options *mcp.ClientOptions) (*mcp.ClientSession, func()) {
	h.t.Helper()
	client := mcp.NewClient(&mcp.Implementation{Name: "flanker-test-client", Version: "1.0.0"}, options)
	transport := &mcp.StreamableClientTransport{
		Endpoint:   h.server.URL + "/flanker/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{token: token}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	var sessionOptions *mcp.ClientSessionOptions
	if version != "" {
		sessionOptions = &mcp.ClientSessionOptions{ProtocolVersion: version}
	}
	session, err := client.Connect(ctx, transport, sessionOptions)
	if err != nil {
		cancel()
		h.t.Fatalf("MCP connect: %v", err)
	}
	cleanup := func() {
		_ = session.Close()
		cancel()
	}
	h.t.Cleanup(cleanup)
	return session, cleanup
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) (*mcp.CallToolResult, []byte) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("CallTool(%s): %v", name, err)
	}
	return result, toolResultJSON(t, result)
}

func toolResultJSON(t *testing.T, result *mcp.CallToolResult) []byte {
	t.Helper()
	if result == nil || len(result.Content) == 0 {
		t.Fatalf("tool result has no content: %+v", result)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("tool result content type = %T, want *mcp.TextContent", result.Content[0])
	}
	return []byte(text.Text)
}
