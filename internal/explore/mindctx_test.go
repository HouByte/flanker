package explore

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// connectTestServer starts an in-process MCP server that exposes one read tool
// and returns a client session connected to it.
func connectTestServer(t *testing.T, handler mcp.ToolHandler) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	clientTransport, serverTransport := mcp.NewInMemoryTransports()
	server := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "v1"}, nil)
	server.AddTool(&mcp.Tool{
		Name:        "read",
		Description: "Read one file",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"file_path": map[string]any{"type": "string", "description": "Project-relative file path."},
				"limit":     map[string]any{"type": "integer"},
			},
			"required": []any{"file_path"},
		},
	}, handler)
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatalf("connect test server: %v", err)
	}
	t.Cleanup(func() { _ = serverSession.Close() })

	client := mcp.NewClient(&mcp.Implementation{Name: "flanker-explore", Version: "v1"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connect test client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func listedTool(t *testing.T, session *mcp.ClientSession, name string) *mcp.Tool {
	t.Helper()
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools() error = %v", err)
	}
	for _, definition := range listed.Tools {
		if definition.Name == name {
			return definition
		}
	}
	t.Fatalf("tool %s is missing", name)
	return nil
}

func TestMindctxToolConvertsContractAndCallsTheServer(t *testing.T) {
	var received json.RawMessage
	session := connectTestServer(t, func(_ context.Context, request *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		received = request.Params.Arguments
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: `{"text":"1\tpackage internal"}`}},
		}, nil
	})

	guard := NewGuard([]string{t.TempDir()})
	converted, err := newMindctxTool(session, listedTool(t, session, "read"), guard)
	if err != nil {
		t.Fatalf("newMindctxTool() error = %v", err)
	}

	info, err := converted.Info(context.Background())
	if err != nil {
		t.Fatalf("Info() error = %v", err)
	}
	if info.Name != "read" || info.Desc != "Read one file" {
		t.Fatalf("tool info = %q/%q, want read/Read one file", info.Name, info.Desc)
	}
	if info.ParamsOneOf == nil {
		t.Fatal("tool info must carry the MCP input schema")
	}
	convertedSchema, err := info.ParamsOneOf.ToJSONSchema()
	if err != nil {
		t.Fatalf("ToJSONSchema() error = %v", err)
	}
	encodedSchema, err := json.Marshal(convertedSchema)
	if err != nil {
		t.Fatalf("encode converted schema: %v", err)
	}
	if !strings.Contains(string(encodedSchema), "file_path") {
		t.Fatalf("converted schema = %s, want the file_path property", encodedSchema)
	}

	output, err := converted.InvokableRun(context.Background(), `{"file_path":"internal/router.go","limit":10}`)
	if err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	if !strings.Contains(output, "package internal") {
		t.Fatalf("output = %q, want the server text", output)
	}
	var arguments map[string]any
	if err := json.Unmarshal(received, &arguments); err != nil {
		t.Fatalf("server arguments are not valid JSON: %v", err)
	}
	if arguments["file_path"] != "internal/router.go" {
		t.Fatalf("server arguments = %v, want the forwarded file path", arguments)
	}
}

func TestMindctxToolRejectsPathsOutsideTheRoot(t *testing.T) {
	called := false
	session := connectTestServer(t, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		called = true
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: "{}"}}}, nil
	})
	guard := NewGuard([]string{t.TempDir()})
	converted, err := newMindctxTool(session, listedTool(t, session, "read"), guard)
	if err != nil {
		t.Fatalf("newMindctxTool() error = %v", err)
	}

	for _, arguments := range []string{`{"file_path":"../secret.txt"}`, `{"file_path":"/etc/passwd"}`, `not json`} {
		output, err := converted.InvokableRun(context.Background(), arguments)
		if err != nil {
			t.Fatalf("InvokableRun(%s) must not fail the run: %v", arguments, err)
		}
		if !strings.Contains(output, "error") {
			t.Fatalf("output = %q, want a structured error", output)
		}
	}
	if called {
		t.Fatal("a rejected path must never reach the MCP server")
	}
}

func TestMindctxToolReportsServerFailures(t *testing.T) {
	session := connectTestServer(t, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			IsError: true,
			Content: []mcp.Content{&mcp.TextContent{Text: "configuration error: path must not escape the project root"}},
		}, nil
	})
	guard := NewGuard([]string{t.TempDir()})
	converted, err := newMindctxTool(session, listedTool(t, session, "read"), guard)
	if err != nil {
		t.Fatalf("newMindctxTool() error = %v", err)
	}
	output, err := converted.InvokableRun(context.Background(), `{"file_path":"internal/router.go"}`)
	if err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	if !strings.Contains(output, "error") || !strings.Contains(output, "must not escape") {
		t.Fatalf("output = %q, want the server failure", output)
	}
}

func TestMindctxToolRejectsResultPathsOutsideTheRoot(t *testing.T) {
	session := connectTestServer(t, func(context.Context, *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		return &mcp.CallToolResult{
			Content: []mcp.Content{&mcp.TextContent{Text: `{"files":[{"path":"../secret.txt"}]}`}},
		}, nil
	})
	guard := NewGuard([]string{t.TempDir()})
	converted, err := newMindctxTool(session, listedTool(t, session, "read"), guard)
	if err != nil {
		t.Fatalf("newMindctxTool() error = %v", err)
	}
	output, err := converted.InvokableRun(context.Background(), `{"file_path":"internal/router.go"}`)
	if err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	if !strings.Contains(output, "error") {
		t.Fatalf("output = %q, want a structured error", output)
	}
}

func TestMindctxSourceRejectsUnusableConfiguration(t *testing.T) {
	source := NewMindctxSource("/nonexistent/mindctx", nil)
	if _, err := source.Tools(context.Background(), nil); err == nil {
		t.Fatal("Tools() must reject an empty root list")
	}
	if _, err := source.Tools(context.Background(), []string{t.TempDir()}); err == nil {
		t.Fatal("Tools() must fail when the binary cannot be started")
	}
	if _, err := NewMindctxSource("", nil).Tools(context.Background(), []string{t.TempDir()}); err == nil {
		t.Fatal("Tools() must reject an empty binary path")
	}
}

func TestMindctxSourceSearchesWithTheRealBinary(t *testing.T) {
	binary := os.Getenv("FLANKER_MINDCTX_BINARY")
	if binary == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skipf("home directory is unavailable: %v", err)
		}
		binary = filepath.Join(home, ".local", "bin", "mindctx")
	}
	if _, err := os.Stat(binary); err != nil {
		t.Skipf("mindctx is not installed at %s", binary)
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "router.go"), []byte("package portal\n\nfunc Router() {}\n"), 0o644); err != nil {
		t.Fatalf("write fixture file: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	tools, err := NewMindctxSource(binary, nil).Tools(ctx, []string{root})
	if err != nil {
		t.Fatalf("Tools() error = %v", err)
	}
	var search einotool.InvokableTool
	for _, candidate := range tools {
		info, err := candidate.Info(ctx)
		if err != nil {
			t.Fatalf("Info() error = %v", err)
		}
		if info.Name == "search" {
			invokable, ok := candidate.(einotool.InvokableTool)
			if !ok {
				t.Fatal("the search tool must be invokable")
			}
			search = invokable
		}
	}
	if search == nil {
		t.Fatalf("mindctx tools = %d, want a search tool", len(tools))
	}

	output, err := search.InvokableRun(ctx, `{"pattern":"Router"}`)
	if err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	if !strings.Contains(output, "router.go") {
		t.Fatalf("output = %q, want the fixture file", output)
	}

	rejected, err := search.InvokableRun(ctx, `{"pattern":"Router","path":"../"}`)
	if err != nil {
		t.Fatalf("InvokableRun() error = %v", err)
	}
	if !strings.Contains(rejected, "error") {
		t.Fatalf("output = %q, want a structured error for a path outside the root", rejected)
	}
}

func TestMindctxV022ResolvesAndUsesStateDir(t *testing.T) {
	binary := os.Getenv("FLANKER_MINDCTX_BINARY")
	if binary == "" {
		t.Skip("FLANKER_MINDCTX_BINARY is not set")
	}
	versionOutput, err := exec.Command(binary, "--version").CombinedOutput()
	if err != nil {
		t.Fatalf("mindctx --version error = %v", err)
	}
	version, err := parseMindctxVersion(string(versionOutput))
	if err != nil {
		t.Fatalf("parse mindctx version: %v", err)
	}
	if compareMindctxVersion(version, mindctxVersion{0, 2, 2}) < 0 {
		t.Skipf("mindctx %s does not support --state-dir", version)
	}
	resolved, err := ResolveMindctxBinary(binary)
	if err != nil {
		t.Fatalf("ResolveMindctxBinary() error = %v", err)
	}
	if resolved != filepath.Clean(binary) {
		t.Fatalf("resolved binary = %q, want %q", resolved, filepath.Clean(binary))
	}

	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "router.go"), []byte("package portal\n\nfunc Router() {}\n"), 0o644); err != nil {
		t.Fatalf("write fixture file: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	stateRoot := filepath.Join(t.TempDir(), "flanker", "mindctx")
	source := NewMindctxSource(binary, nil, WithMindctxStateRoot(stateRoot))
	tools, err := source.Tools(ctx, []string{root})
	if err != nil {
		t.Fatalf("Tools() with --state-dir error = %v", err)
	}
	if len(tools) != len(mindctxToolOrder) {
		t.Fatalf("mindctx tools = %d, want %d", len(tools), len(mindctxToolOrder))
	}
}

func TestParseMindctxVersion(t *testing.T) {
	for _, raw := range []string{"mindctx 0.2.2", "mindctx v0.2.2\n", "mindctx 0.2.2-beta.1", "0.2.2+build"} {
		version, err := parseMindctxVersion(raw)
		if err != nil {
			t.Fatalf("parseMindctxVersion(%q) error = %v", raw, err)
		}
		if version != (mindctxVersion{0, 2, 2}) {
			t.Fatalf("parseMindctxVersion(%q) = %s", raw, version)
		}
	}
	for _, raw := range []string{"", "mindctx", "mindctx latest", "mindctx 0.two.2"} {
		if _, err := parseMindctxVersion(raw); err == nil {
			t.Fatalf("parseMindctxVersion(%q) accepted an invalid version", raw)
		}
	}
}
