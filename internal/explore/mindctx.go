package explore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// MindctxBinaryEnv overrides automatic mindctx binary discovery.
	MindctxBinaryEnv = "FLANKER_MINDCTX_BINARY"

	mindctxMinimumVersion  = "0.2.2"
	mindctxToolNameSearch  = "search"
	mindctxToolNameGlob    = "glob"
	mindctxToolNameRead    = "read"
	mindctxToolNameOutline = "outline"
)

var mindctxToolOrder = []string{
	mindctxToolNameSearch,
	mindctxToolNameGlob,
	mindctxToolNameOutline,
	mindctxToolNameRead,
}

// ToolSource creates the mindctx-backed tools for one project root set.
type ToolSource interface {
	Tools(ctx context.Context, roots []string) ([]einotool.BaseTool, error)
}

// MindctxSource launches one mindctx MCP session per tool resolution.
type MindctxSource struct {
	binary    string
	logger    *slog.Logger
	stateRoot string
}

// MindctxOption configures a MindctxSource.
type MindctxOption func(*MindctxSource)

// WithMindctxStateRoot sets the root below which per-project state directories
// are allocated.
func WithMindctxStateRoot(root string) MindctxOption {
	return func(source *MindctxSource) {
		source.stateRoot = strings.TrimSpace(root)
	}
}

// NewMindctxSource creates a source that launches the supplied mindctx binary.
func NewMindctxSource(binary string, logger *slog.Logger, options ...MindctxOption) *MindctxSource {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	source := &MindctxSource{binary: strings.TrimSpace(binary), logger: logger}
	for _, option := range options {
		if option != nil {
			option(source)
		}
	}
	return source
}

// Tools starts mindctx and converts its four read-only MCP tools to Eino tools.
func (s *MindctxSource) Tools(ctx context.Context, roots []string) ([]einotool.BaseTool, error) {
	if s == nil || strings.TrimSpace(s.binary) == "" {
		return nil, errors.New("mindctx binary is not available")
	}
	if len(roots) == 0 || strings.TrimSpace(roots[0]) == "" {
		return nil, errors.New("explore requires at least one project root")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	root, err := filepath.Abs(strings.TrimSpace(roots[0]))
	if err != nil {
		return nil, fmt.Errorf("resolve mindctx root: %w", err)
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("stat mindctx root: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("mindctx root is not a directory: %s", root)
	}

	args := []string{"serve", "--root", root, "--wire", "envelope"}
	if s.stateRoot != "" {
		args = append(args, "--state-dir", projectStateDir(s.stateRoot, root))
	}
	command := exec.CommandContext(ctx, s.binary, args...)
	hideCommandWindow(command)
	transport := &mcp.CommandTransport{Command: command}
	client := mcp.NewClient(
		&mcp.Implementation{Name: "flanker-explore", Version: "v1"},
		&mcp.ClientOptions{Logger: s.logger},
	)
	session, err := client.Connect(ctx, transport, nil)
	if err != nil {
		return nil, fmt.Errorf("connect mindctx MCP server: %w", err)
	}
	listed, err := session.ListTools(ctx, nil)
	if err != nil {
		_ = session.Close()
		return nil, fmt.Errorf("list mindctx tools: %w", err)
	}
	byName := make(map[string]*mcp.Tool, len(listed.Tools))
	for _, definition := range listed.Tools {
		if definition != nil {
			byName[definition.Name] = definition
		}
	}
	guard := NewGuard([]string{root})
	tools := make([]einotool.BaseTool, 0, len(mindctxToolOrder))
	for _, name := range mindctxToolOrder {
		definition, ok := byName[name]
		if !ok {
			_ = session.Close()
			return nil, fmt.Errorf("mindctx tool %s is missing", name)
		}
		converted, err := newMindctxTool(session, definition, guard)
		if err != nil {
			_ = session.Close()
			return nil, err
		}
		tools = append(tools, converted)
	}
	if done := ctx.Done(); done != nil {
		go func() {
			<-done
			_ = session.Close()
		}()
	}
	return tools, nil
}

type mindctxTool struct {
	session    *mcp.ClientSession
	definition *mcp.Tool
	guard      *Guard
	parameters *schema.ParamsOneOf
}

func newMindctxTool(session *mcp.ClientSession, definition *mcp.Tool, guard *Guard) (einotool.InvokableTool, error) {
	if session == nil || definition == nil || strings.TrimSpace(definition.Name) == "" {
		return nil, errors.New("mindctx tool definition is incomplete")
	}
	encoded, err := json.Marshal(definition.InputSchema)
	if err != nil {
		return nil, fmt.Errorf("encode mindctx tool schema: %w", err)
	}
	var parameters jsonschema.Schema
	if err := parameters.UnmarshalJSON(encoded); err != nil {
		return nil, fmt.Errorf("decode mindctx tool schema: %w", err)
	}
	return &mindctxTool{
		session:    session,
		definition: definition,
		guard:      guard,
		parameters: schema.NewParamsOneOfByJSONSchema(&parameters),
	}, nil
}

// Info returns the MCP tool contract in Eino form.
func (t *mindctxTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{
		Name:        t.definition.Name,
		Desc:        t.definition.Description,
		ParamsOneOf: t.parameters,
	}, nil
}

// InvokableRun validates paths before and after one mindctx MCP call.
func (t *mindctxTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...einotool.Option) (string, error) {
	decoder := json.NewDecoder(strings.NewReader(argumentsInJSON))
	decoder.UseNumber()
	var arguments map[string]any
	if err := decoder.Decode(&arguments); err != nil || arguments == nil {
		return toolError("invalid_arguments", "tool arguments must be a JSON object"), nil
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return toolError("invalid_arguments", "tool arguments must contain one JSON object"), nil
	}
	if t.guard != nil {
		if err := t.guard.CheckArguments(arguments); err != nil {
			return toolError("path_not_allowed", err.Error()), nil
		}
	}
	result, err := t.session.CallTool(ctx, &mcp.CallToolParams{
		Name:      t.definition.Name,
		Arguments: arguments,
	})
	if err != nil {
		return toolError("mindctx_unavailable", err.Error()), nil
	}
	output := toolResultText(result)
	if result == nil {
		return toolError("mindctx_unavailable", "mindctx returned no result"), nil
	}
	if result.IsError {
		if output == "" {
			output = "mindctx tool call failed"
		}
		return toolError("mindctx_error", output), nil
	}
	if t.guard != nil {
		if err := t.guard.CheckResult(output); err != nil {
			return toolError("path_not_allowed", err.Error()), nil
		}
	}
	return output, nil
}

func toolResultText(result *mcp.CallToolResult) string {
	if result == nil {
		return ""
	}
	parts := make([]string, 0, len(result.Content))
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok && text != nil {
			parts = append(parts, text.Text)
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, "\n")
	}
	if result.StructuredContent != nil {
		if encoded, err := json.Marshal(result.StructuredContent); err == nil {
			return string(encoded)
		}
	}
	return ""
}

func toolError(code, message string) string {
	encoded, _ := json.Marshal(map[string]any{
		"error": map[string]string{"code": code, "message": message},
	})
	return string(encoded)
}

func projectStateDir(base, root string) string {
	sum := sha256.Sum256([]byte(filepath.Clean(root)))
	return filepath.Join(base, hex.EncodeToString(sum[:]))
}

type mindctxCandidate struct {
	path        string
	versionFile string
}

// ResolveMindctxBinary applies the configured override, bundled resources,
// user-local install, and PATH lookup order.
func ResolveMindctxBinary(override string) (string, error) {
	executable, _ := os.Executable()
	home, _ := os.UserHomeDir()
	candidates := mindctxCandidates(override, executable, home)
	var failures []string
	for _, candidate := range candidates {
		if !isExecutableFile(candidate.path) {
			continue
		}
		if err := verifyMindctxCandidate(candidate); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", candidate.path, err))
			continue
		}
		return candidate.path, nil
	}
	if len(failures) > 0 {
		return "", fmt.Errorf("mindctx %s or newer is required: %s", mindctxMinimumVersion, strings.Join(failures, "; "))
	}
	return "", fmt.Errorf("mindctx %s or newer was not found", mindctxMinimumVersion)
}

func mindctxCandidates(override, executable, home string) []mindctxCandidate {
	binaryName := "mindctx"
	if runtime.GOOS == "windows" {
		binaryName += ".exe"
	}
	var candidates []mindctxCandidate
	if strings.TrimSpace(override) != "" {
		candidates = append(candidates, mindctxCandidate{path: filepath.Clean(strings.TrimSpace(override))})
	}
	if strings.TrimSpace(executable) != "" {
		directory := filepath.Dir(executable)
		var bundled []string
		if runtime.GOOS == "darwin" {
			bundled = append(bundled, filepath.Join(directory, "..", "Resources", "tools", "mindctx", binaryName))
		}
		bundled = append(bundled, filepath.Join(directory, "resources", "tools", "mindctx", binaryName))
		for _, path := range bundled {
			candidates = append(candidates, mindctxCandidate{
				path:        filepath.Clean(path),
				versionFile: filepath.Join(filepath.Dir(path), "VERSION"),
			})
		}
	}
	if strings.TrimSpace(home) != "" {
		candidates = append(candidates, mindctxCandidate{
			path: filepath.Join(home, ".local", "bin", binaryName),
		})
	}
	if path, err := exec.LookPath("mindctx"); err == nil {
		candidates = append(candidates, mindctxCandidate{path: filepath.Clean(path)})
	}
	seen := make(map[string]struct{}, len(candidates))
	unique := candidates[:0]
	for _, candidate := range candidates {
		key := filepath.Clean(candidate.path)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		candidate.path = key
		unique = append(unique, candidate)
	}
	return unique
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Ext(path), ".exe")
	}
	return info.Mode().Perm()&0o111 != 0
}

func verifyMindctxCandidate(candidate mindctxCandidate) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, candidate.path, "--version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("run --version: %w", err)
	}
	version, err := parseMindctxVersion(string(output))
	if err != nil {
		return err
	}
	minimum, _ := parseMindctxVersion("mindctx " + mindctxMinimumVersion)
	if compareMindctxVersion(version, minimum) < 0 {
		return fmt.Errorf("version %s is older than %s", version, mindctxMinimumVersion)
	}
	if candidate.versionFile != "" {
		raw, err := os.ReadFile(candidate.versionFile)
		if err != nil {
			return fmt.Errorf("read bundled VERSION: %w", err)
		}
		declared, err := parseMindctxVersion("mindctx " + strings.TrimSpace(string(raw)))
		if err != nil {
			return fmt.Errorf("parse bundled VERSION: %w", err)
		}
		if compareMindctxVersion(declared, version) != 0 {
			return fmt.Errorf("bundled VERSION %s does not match binary %s", declared, version)
		}
	}
	return nil
}

type mindctxVersion [3]int

func (v mindctxVersion) String() string {
	return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
}

func parseMindctxVersion(raw string) (mindctxVersion, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return mindctxVersion{}, errors.New("version output is empty")
	}
	value := strings.TrimPrefix(fields[len(fields)-1], "v")
	if index := strings.IndexAny(value, "-+"); index >= 0 {
		value = value[:index]
	}
	parts := strings.Split(value, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return mindctxVersion{}, fmt.Errorf("unsupported version %q", raw)
	}
	var version mindctxVersion
	for index, part := range parts {
		number, err := strconv.Atoi(part)
		if err != nil || number < 0 {
			return mindctxVersion{}, fmt.Errorf("unsupported version %q", raw)
		}
		version[index] = number
	}
	return version, nil
}

func compareMindctxVersion(left, right mindctxVersion) int {
	for index := range left {
		if left[index] < right[index] {
			return -1
		}
		if left[index] > right[index] {
			return 1
		}
	}
	return 0
}
