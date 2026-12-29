package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	einomodel "github.com/cloudwego/eino/components/model"
	einotool "github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/runtime"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/platform"
)

type fakeChatModel struct {
	responses []func(input []*schema.Message) (*schema.Message, error)
	calls     int
}

func (m *fakeChatModel) Generate(_ context.Context, input []*schema.Message, _ ...einomodel.Option) (*schema.Message, error) {
	index := m.calls
	m.calls++
	if index >= len(m.responses) {
		return nil, errors.New("unexpected model call")
	}
	return m.responses[index](input)
}

func (m *fakeChatModel) Stream(context.Context, []*schema.Message, ...einomodel.Option) (*schema.StreamReader[*schema.Message], error) {
	return nil, errors.New("streaming is not supported")
}

func (m *fakeChatModel) WithTools([]*schema.ToolInfo) (einomodel.ToolCallingChatModel, error) {
	return m, nil
}

type fakeResolver struct {
	target einoruntime.Target
	model  einomodel.ToolCallingChatModel
	err    error
}

func (r fakeResolver) ResolveSlot(context.Context, model.SlotKey) (einoruntime.Target, error) {
	return r.target, r.err
}

func (r fakeResolver) ResolveBinding(context.Context, platform.ID) (einoruntime.Target, error) {
	return r.target, r.err
}

func (r fakeResolver) ChatModel(context.Context, einoruntime.Target) (einomodel.ToolCallingChatModel, error) {
	return r.model, nil
}

func toolCallMessage(t *testing.T, arguments string) *schema.Message {
	t.Helper()
	return namedToolCallMessage(runtime.SubmitResultToolName, arguments)
}

func namedToolCallMessage(name, arguments string) *schema.Message {
	return &schema.Message{
		Role: schema.Assistant,
		ToolCalls: []schema.ToolCall{{
			ID:   "call-1",
			Type: "function",
			Function: schema.FunctionCall{
				Name:      name,
				Arguments: arguments,
			},
		}},
	}
}

type bindingCaptureTool struct {
	binding platform.ID
	called  bool
}

func (t *bindingCaptureTool) Info(context.Context) (*schema.ToolInfo, error) {
	return &schema.ToolInfo{Name: "capture"}, nil
}

func (t *bindingCaptureTool) InvokableRun(ctx context.Context, _ string, _ ...einotool.Option) (string, error) {
	t.called = true
	t.binding, _ = agent.CurrentModelBindingIDFromContext(ctx)
	return `{}`, nil
}

type bindingCaptureProvider struct {
	tool *bindingCaptureTool
}

func (p bindingCaptureProvider) Tools(context.Context, runtime.Request) ([]einotool.BaseTool, error) {
	return []einotool.BaseTool{p.tool}, nil
}

func TestExecutorPassesResolvedBindingToToolContext(t *testing.T) {
	bindingID := platform.ID("01J0000000000000000000000C")
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return namedToolCallMessage("capture", `{}`), nil
		},
		func([]*schema.Message) (*schema.Message, error) {
			return toolCallMessage(t, `{"value":"ok"}`), nil
		},
	}}
	capture := &bindingCaptureTool{}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: bindingID, SupportsTools: true},
		model:  chatModel,
	}, bindingCaptureProvider{tool: capture}, nil)
	if _, err := executor.Execute(context.Background(), runtime.Request{Run: testRun(), Definition: testDefinition()}); err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	if !capture.called || capture.binding != bindingID {
		t.Fatalf("captured binding = %q, called=%v, want %q", capture.binding, capture.called, bindingID)
	}
}

func testDefinition() agent.Definition {
	return agent.Definition{
		Key:           "demo",
		Version:       1,
		Kind:          agent.KindBuiltin,
		Description:   "demo agent",
		SystemPrompt:  "you are a demo agent",
		OutputSchema:  json.RawMessage(`{"type":"object","additionalProperties":false,"required":["value"],"properties":{"value":{"type":"string"}}}`),
		PromptDigest:  "digest",
		ModelPolicy:   agent.ModelPolicy{Slot: "quick"},
		MaxIterations: 6,
		Timeout:       30 * time.Second,
	}
}

func testRun() agent.Run {
	return agent.Run{
		ID:       platform.ID("01J0000000000000000000000A"),
		AgentKey: "demo",
		Input:    json.RawMessage(`{"text":"hello"}`),
		Status:   agent.StatusRunning,
	}
}

func TestExecutorAcceptsValidStructuredOutput(t *testing.T) {
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return toolCallMessage(t, `{"value":"ok"}`), nil
		},
	}}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true},
		model:  chatModel,
	}, nil, nil)

	result, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: testDefinition(),
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	var output map[string]any
	if err := json.Unmarshal(result.Output, &output); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if output["value"] != "ok" {
		t.Fatalf("output = %v, want value ok", output)
	}
	if chatModel.calls != 1 {
		t.Fatalf("model calls = %d, want 1", chatModel.calls)
	}
	if result.ModelBindingID == nil {
		t.Fatal("model binding must be recorded on the result")
	}
}

func TestExecutorLetsTheModelFixInvalidOutput(t *testing.T) {
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return toolCallMessage(t, `{"wrong":"value"}`), nil
		},
		func(input []*schema.Message) (*schema.Message, error) {
			return toolCallMessage(t, `{"value":"fixed"}`), nil
		},
	}}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true},
		model:  chatModel,
	}, nil, nil)

	result, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: testDefinition(),
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	var output map[string]any
	if err := json.Unmarshal(result.Output, &output); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if output["value"] != "fixed" {
		t.Fatalf("output = %v, want the corrected value", output)
	}
	if chatModel.calls != 2 {
		t.Fatalf("model calls = %d, want 2", chatModel.calls)
	}
}

func TestExecutorFailsWhenTheModelNeverSubmits(t *testing.T) {
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return schema.AssistantMessage("no tool call", nil), nil
		},
	}}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true},
		model:  chatModel,
	}, nil, nil)

	_, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: testDefinition(),
	})
	if err == nil {
		t.Fatal("Execute() must fail when the model never submits a result")
	}
	var executionErr *runtime.Error
	if !errors.As(err, &executionErr) || executionErr.Code != runtime.ErrorCodeOutputInvalid {
		t.Fatalf("error = %v, want the invalid output code", err)
	}
}

func TestExecutorAcceptsFinalTextThroughTheDefinitionFallback(t *testing.T) {
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return schema.AssistantMessage("  今天是星期二。  ", nil), nil
		},
	}}
	definition := testDefinition()
	definition.FinalTextOutput = func(_ context.Context, text string) (json.RawMessage, error) {
		return json.Marshal(map[string]string{"value": strings.TrimSpace(text)})
	}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true},
		model:  chatModel,
	}, nil, nil)

	result, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: definition,
	})
	if err != nil {
		t.Fatalf("Execute() error = %v", err)
	}
	var output map[string]any
	if err := json.Unmarshal(result.Output, &output); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if output["value"] != "今天是星期二。" {
		t.Fatalf("output = %v, want the final text as the value", output)
	}
	if chatModel.calls != 1 {
		t.Fatalf("model calls = %d, want 1", chatModel.calls)
	}
}

func TestExecutorRejectsFinalTextThatBreaksTheOutputSchema(t *testing.T) {
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return schema.AssistantMessage("plain answer", nil), nil
		},
	}}
	definition := testDefinition()
	definition.FinalTextOutput = func(context.Context, string) (json.RawMessage, error) {
		return json.RawMessage(`{"other":"value"}`), nil
	}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true},
		model:  chatModel,
	}, nil, nil)

	_, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: definition,
	})
	var executionErr *runtime.Error
	if !errors.As(err, &executionErr) || executionErr.Code != runtime.ErrorCodeOutputInvalid {
		t.Fatalf("error = %v, want the invalid output code", err)
	}
}

func TestExecutorReportsModelFailures(t *testing.T) {
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return nil, errors.New("upstream refused the request")
		},
	}}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true},
		model:  chatModel,
	}, nil, nil)

	_, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: testDefinition(),
	})
	if err == nil {
		t.Fatal("Execute() must report a model failure")
	}
	var executionErr *runtime.Error
	if !errors.As(err, &executionErr) {
		t.Fatalf("error = %v, want a runtime error", err)
	}
	if executionErr.Code != runtime.ErrorCodeExecutionFailed && executionErr.Code != runtime.ErrorCodeModelFailed {
		t.Fatalf("error code = %q, want a model failure code", executionErr.Code)
	}
}

func TestExecutorClassifiesProviderRateLimitAsModelFailure(t *testing.T) {
	chatModel := &fakeChatModel{responses: []func([]*schema.Message) (*schema.Message, error){
		func([]*schema.Message) (*schema.Message, error) {
			return nil, errors.New("error, status code: 429, status: 429 Too Many Requests, message: rate limit reached")
		},
	}}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: true},
		model:  chatModel,
	}, nil, nil)

	_, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: testDefinition(),
	})
	var executionErr *runtime.Error
	if !errors.As(err, &executionErr) || executionErr.Code != runtime.ErrorCodeModelFailed {
		t.Fatalf("error = %v, want the model failure code", err)
	}
}

func TestExecutorRejectsModelsWithoutToolSupport(t *testing.T) {
	chatModel := &fakeChatModel{}
	executor := runtime.NewEinoExecutor(fakeResolver{
		target: einoruntime.Target{BindingID: platform.ID("01J0000000000000000000000C"), SupportsTools: false},
		model:  chatModel,
	}, nil, nil)

	_, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: testDefinition(),
	})
	var executionErr *runtime.Error
	if !errors.As(err, &executionErr) || executionErr.Code != runtime.ErrorCodeModelToolsUnsupported {
		t.Fatalf("error = %v, want the unsupported tools code", err)
	}
	if chatModel.calls != 0 {
		t.Fatalf("model calls = %d, want 0", chatModel.calls)
	}
}

func TestExecutorReportsModelResolutionFailures(t *testing.T) {
	executor := runtime.NewEinoExecutor(fakeResolver{
		err: &einoruntime.Error{Code: einoruntime.ErrorCodeSlotUnconfigured, Message: "slot quick is not configured"},
	}, nil, nil)

	_, err := executor.Execute(context.Background(), runtime.Request{
		Run:        testRun(),
		Definition: testDefinition(),
	})
	var executionErr *runtime.Error
	if !errors.As(err, &executionErr) || executionErr.Code != runtime.ErrorCodeModelUnconfigured {
		t.Fatalf("error = %v, want the unconfigured model code", err)
	}
}
