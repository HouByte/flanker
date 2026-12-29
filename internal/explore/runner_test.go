package explore

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	einomodel "github.com/cloudwego/eino/components/model"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/runtime"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/platform"
)

type fakeExecutor struct {
	request runtime.Request
	calls   int
	output  json.RawMessage
	err     error
}

func (f *fakeExecutor) Execute(_ context.Context, request runtime.Request) (runtime.Result, error) {
	f.calls++
	f.request = request
	if f.err != nil {
		return runtime.Result{}, f.err
	}
	return runtime.Result{Output: f.output}, nil
}

type fakeToolSource struct {
	roots []string
	tools []einotool.BaseTool
	err   error
}

func (f *fakeToolSource) Tools(_ context.Context, roots []string) ([]einotool.BaseTool, error) {
	f.roots = roots
	return f.tools, f.err
}

func newTestRunner(t *testing.T, executor runtime.Executor, tools ToolSource) *Runner {
	t.Helper()
	definition, err := Definition(exploreBundle(t))
	if err != nil {
		t.Fatalf("Definition() error = %v", err)
	}
	return NewRunner(executor, tools, definition, nil)
}

func TestRunnerReturnsTheReport(t *testing.T) {
	executor := &fakeExecutor{output: json.RawMessage(`{"report":"internal/portal/runtime.go:42"}`)}
	runner := newTestRunner(t, executor, nil)

	result, err := runner.Run(context.Background(), RunRequest{
		Question:    "where is the router",
		Breadth:     "medium",
		Roots:       []string{"/projects/flanker", "/projects/other"},
		ParentRunID: platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV"),
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Report != "internal/portal/runtime.go:42" {
		t.Fatalf("report = %q, want the executor output", result.Report)
	}

	if executor.request.Run.ID != platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV") {
		t.Fatalf("run id = %q, want the parent run id", executor.request.Run.ID)
	}
	if executor.request.Run.AgentKey != AgentKey {
		t.Fatalf("agent key = %q, want %q", executor.request.Run.AgentKey, AgentKey)
	}
	var input struct {
		Question string `json:"question"`
		Breadth  string `json:"breadth"`
	}
	if err := json.Unmarshal(executor.request.Run.Input, &input); err != nil {
		t.Fatalf("run input is not valid JSON: %v", err)
	}
	if input.Question != "where is the router" || input.Breadth != "medium" {
		t.Fatalf("run input = %+v, want the question and breadth", input)
	}
	if executor.request.Definition.ResourceRoots == nil {
		t.Fatal("the executor definition must carry the resource roots")
	}
	if len(executor.request.Definition.ResourceRoots) != 2 ||
		executor.request.Definition.ResourceRoots[0] != "/projects/flanker" {
		t.Fatalf("resource roots = %v, want the request roots", executor.request.Definition.ResourceRoots)
	}
	if executor.request.Definition.ModelPolicy.Slot != "quick" {
		t.Fatalf("model slot = %q, want quick", executor.request.Definition.ModelPolicy.Slot)
	}
}

func TestRunnerKeepsTheSharedDefinitionUnchanged(t *testing.T) {
	executor := &fakeExecutor{output: json.RawMessage(`{"report":"answer"}`)}
	runner := newTestRunner(t, executor, nil)
	if _, err := runner.Run(context.Background(), RunRequest{
		Question: "q",
		Roots:    []string{"/projects/flanker"},
	}); err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(runner.definition.ResourceRoots) != 0 {
		t.Fatalf("shared definition roots = %v, want none", runner.definition.ResourceRoots)
	}
}

func TestRunnerRejectsUnusableRequests(t *testing.T) {
	executor := &fakeExecutor{output: json.RawMessage(`{"report":"answer"}`)}
	runner := newTestRunner(t, executor, nil)

	if _, err := runner.Run(context.Background(), RunRequest{Question: "q"}); err == nil {
		t.Fatal("Run() must reject an empty root list")
	}
	if _, err := runner.Run(context.Background(), RunRequest{Roots: []string{"/projects/flanker"}}); err == nil {
		t.Fatal("Run() must reject an empty question")
	}
	if _, err := runner.Run(context.Background(), RunRequest{
		Question: "q",
		Breadth:  "deep",
		Roots:    []string{"/projects/flanker"},
	}); err == nil {
		t.Fatal("Run() must reject an unsupported breadth")
	}
	if executor.calls != 0 {
		t.Fatalf("executor calls = %d, want none", executor.calls)
	}
}

func TestRunnerSurfacesExecutorFailures(t *testing.T) {
	executor := &fakeExecutor{err: errors.New("model call failed")}
	runner := newTestRunner(t, executor, nil)

	_, err := runner.Run(context.Background(), RunRequest{Question: "q", Roots: []string{"/projects/flanker"}})
	if err == nil {
		t.Fatal("Run() must surface an executor failure")
	}
	if !strings.Contains(err.Error(), "model call failed") {
		t.Fatalf("error = %v, want the executor failure", err)
	}
}

func TestRunnerMapsModelRateLimit(t *testing.T) {
	executor := &fakeExecutor{err: &runtime.Error{
		Code:    runtime.ErrorCodeModelFailed,
		Message: "model provider rate limited the request",
	}}
	runner := newTestRunner(t, executor, nil)
	_, err := runner.Run(context.Background(), RunRequest{Question: "q", Roots: []string{"/projects/flanker"}})
	if err == nil {
		t.Fatal("Run() must surface the rate limit")
	}
	var rateLimit *platform.RateLimitError
	if !errors.As(err, &rateLimit) || !strings.Contains(rateLimit.Message, "explore model") {
		t.Fatalf("error = %v, want an explore-model rate limit", err)
	}
}

func TestRunnerUsesParentModelAsPrimary(t *testing.T) {
	parentBindingID := platform.ID("01J0000000000000000000000C")
	executor := &fakeExecutor{output: json.RawMessage(`{"report":"parent report"}`)}
	runner := newTestRunner(t, executor, nil)
	result, err := runner.Run(context.Background(), RunRequest{
		Question:             "q",
		Roots:                []string{"/projects/flanker"},
		ParentRunID:          platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV"),
		ParentModelBindingID: parentBindingID,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Report != "parent report" {
		t.Fatalf("report = %q", result.Report)
	}
	if executor.calls != 1 {
		t.Fatalf("executor calls = %d, want 1", executor.calls)
	}
	policy := executor.request.Definition.ModelPolicy
	if policy.BindingID == nil || *policy.BindingID != parentBindingID || policy.Slot != "" {
		t.Fatalf("model policy = %+v, want parent binding", policy)
	}
}

func TestRunnerRejectsUnusableOutput(t *testing.T) {
	for _, output := range []string{`not json`, `{"report":""}`, `{}`} {
		executor := &fakeExecutor{output: json.RawMessage(output)}
		runner := newTestRunner(t, executor, nil)
		if _, err := runner.Run(context.Background(), RunRequest{
			Question: "q",
			Roots:    []string{"/projects/flanker"},
		}); err == nil {
			t.Fatalf("Run() must reject output %s", output)
		}
	}
}

func TestRunnerProvidesToolsForTheRequestRoots(t *testing.T) {
	source := &fakeToolSource{}
	runner := newTestRunner(t, &fakeExecutor{}, source)

	tools, err := runner.Tools(context.Background(), runtime.Request{
		Definition: agent.Definition{ResourceRoots: []string{"/projects/flanker"}},
	})
	if err != nil {
		t.Fatalf("Tools() error = %v", err)
	}
	if len(tools) != 0 {
		t.Fatalf("tools = %d, want none", len(tools))
	}
	if len(source.roots) != 1 || source.roots[0] != "/projects/flanker" {
		t.Fatalf("tool source roots = %v, want the definition roots", source.roots)
	}
}

type runnerFakeResolver struct {
	model einomodel.ToolCallingChatModel
}

func (r runnerFakeResolver) ResolveSlot(context.Context, model.SlotKey) (einoruntime.Target, error) {
	return einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true}, nil
}

func (r runnerFakeResolver) ResolveBinding(context.Context, platform.ID) (einoruntime.Target, error) {
	return einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true}, nil
}

func (r runnerFakeResolver) ChatModel(context.Context, einoruntime.Target) (einomodel.ToolCallingChatModel, error) {
	return r.model, nil
}

type runnerFakeModel struct {
	responses []*schema.Message
	runIDs    []platform.ID
}

func (m *runnerFakeModel) Generate(ctx context.Context, _ []*schema.Message, _ ...einomodel.Option) (*schema.Message, error) {
	if runID, ok := model.AgentRunIDFromContext(ctx); ok {
		m.runIDs = append(m.runIDs, runID)
	}
	if len(m.responses) == 0 {
		return nil, errors.New("unexpected model call")
	}
	response := m.responses[0]
	m.responses = m.responses[1:]
	return response, nil
}

func (m *runnerFakeModel) Stream(context.Context, []*schema.Message, ...einomodel.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("streaming is not supported")
}

func (m *runnerFakeModel) WithTools([]*schema.ToolInfo) (einomodel.ToolCallingChatModel, error) {
	return m, nil
}

type runnerNamedTool struct {
	name   string
	output string
	calls  *[]string
}

func (t *runnerNamedTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: t.name, Desc: t.name}, nil
}

func (t *runnerNamedTool) InvokableRun(context.Context, string, ...einotool.Option) (string, error) {
	*t.calls = append(*t.calls, t.name)
	return t.output, nil
}

func runnerToolCall(name, arguments string) *schema.Message {
	return &schema.Message{
		Role: schema.Assistant,
		ToolCalls: []schema.ToolCall{{
			ID:   name + "-call",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      name,
				Arguments: arguments,
			},
		}},
	}
}

func TestRunnerExecutesSearchReadAndReportThroughEino(t *testing.T) {
	var calls []string
	source := &fakeToolSource{tools: []einotool.BaseTool{
		&runnerNamedTool{name: "search", output: `{"files":["router.go"]}`, calls: &calls},
		&runnerNamedTool{name: "read", output: `1\tpackage portal`, calls: &calls},
	}}
	chatModel := &runnerFakeModel{responses: []*schema.Message{
		runnerToolCall("search", `{"pattern":"Router"}`),
		runnerToolCall("read", `{"file_path":"router.go"}`),
		runnerToolCall(runtime.SubmitResultToolName, `{"report":"Router is in router.go:1"}`),
	}}
	definition, err := Definition(exploreBundle(t))
	if err != nil {
		t.Fatalf("Definition() error = %v", err)
	}
	runner := NewRuntimeRunner(runnerFakeResolver{model: chatModel}, source, definition, nil)
	parentRunID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	result, err := runner.Run(context.Background(), RunRequest{
		Question:    "where is the router",
		Breadth:     "quick",
		Roots:       []string{"/projects/flanker"},
		ParentRunID: parentRunID,
	})
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Report != "Router is in router.go:1" {
		t.Fatalf("report = %q", result.Report)
	}
	if !slices.Equal(calls, []string{"search", "read"}) {
		t.Fatalf("tool calls = %v, want search then read", calls)
	}
	if len(source.roots) != 1 || source.roots[0] != "/projects/flanker" {
		t.Fatalf("tool source roots = %v", source.roots)
	}
	if len(chatModel.runIDs) == 0 {
		t.Fatal("model usage was not attributed to a run")
	}
	for _, runID := range chatModel.runIDs {
		if runID != parentRunID {
			t.Fatalf("usage run ID = %q, want parent %q", runID, parentRunID)
		}
	}
}
