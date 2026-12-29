package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"github.com/cloudwego/eino/adk"
	einomodel "github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/compose"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/model/einoruntime"
	"github.com/HouByte/flanker/internal/platform"
)

// ModelResolver resolves the runtime model of one agent execution.
type ModelResolver interface {
	ResolveSlot(ctx context.Context, slotKey model.SlotKey) (einoruntime.Target, error)
	ResolveBinding(ctx context.Context, bindingID platform.ID) (einoruntime.Target, error)
	ChatModel(ctx context.Context, target einoruntime.Target) (einomodel.ToolCallingChatModel, error)
}

// EinoExecutor runs agent definitions through the Eino ChatModelAgent.
type EinoExecutor struct {
	models ModelResolver
	tools  ToolProvider
	logger *slog.Logger
}

// NewEinoExecutor creates the Eino backed agent executor.
func NewEinoExecutor(models ModelResolver, tools ToolProvider, logger *slog.Logger) *EinoExecutor {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &EinoExecutor{models: models, tools: tools, logger: logger}
}

// Execute runs one agent definition and returns its validated structured output.
func (e *EinoExecutor) Execute(ctx context.Context, request Request) (Result, error) {
	definition := request.Definition
	if len(definition.OutputSchema) == 0 {
		return Result{}, newError(ErrorCodeExecutionFailed, "agent definition requires an output schema", nil)
	}
	if e.models == nil {
		return Result{}, newError(ErrorCodeModelUnconfigured, "model runtime is not configured", nil)
	}
	contract, err := parseSchema(definition.OutputSchema)
	if err != nil {
		return Result{}, newError(ErrorCodeExecutionFailed, "agent output schema is invalid", err)
	}
	if definition.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, definition.Timeout)
		defer cancel()
	}
	ctx = model.WithAgentRunID(ctx, request.Run.ID)
	e.logger.Debug("agent execution started", "agent_key", definition.Key, "run_id", request.Run.ID.String())

	target, err := e.resolveTarget(ctx, request)
	if err != nil {
		return Result{}, err
	}
	if target.BindingID.Valid() {
		ctx = agent.WithCurrentModelBindingID(ctx, target.BindingID)
	}
	if !target.SupportsTools {
		return Result{}, newError(ErrorCodeModelToolsUnsupported, "model does not support tool calling", nil)
	}
	chatModel, err := e.models.ChatModel(ctx, target)
	if err != nil {
		return Result{}, classifyModelError(err)
	}
	messages, err := buildModelMessages(ctx, definition, request.Run.Input)
	if err != nil {
		return Result{}, err
	}

	submit := newSubmitResultTool(definition, contract, request.Run.Input)
	tools := []tool.BaseTool{submit}
	if e.tools != nil {
		extra, err := e.tools.Tools(ctx, request)
		if err != nil {
			return Result{}, err
		}
		tools = append(tools, extra...)
	}

	agentRunner, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name:        definition.Key,
		Description: definition.Description,
		Instruction: definition.SystemPrompt,
		Model:       chatModel,
		ToolsConfig: adk.ToolsConfig{
			ToolsNodeConfig: compose.ToolsNodeConfig{Tools: tools},
		},
		GenModelInput: rawInstructionInput,
		MaxIterations: definition.MaxIterations,
	})
	if err != nil {
		return Result{}, newError(ErrorCodeExecutionFailed, "agent could not be created", err)
	}

	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: agentRunner})
	iterator := runner.Run(ctx, messages)
	steps := make([]agent.Step, 0, 8)
	var finalText string
	for {
		event, ok := iterator.Next()
		if !ok {
			break
		}
		if event == nil {
			continue
		}
		if event.Err != nil {
			return Result{}, classifyExecutionError(ctx, event.Err)
		}
		if message := eventMessage(event); message != nil &&
			message.Role == schema.Assistant && len(message.ToolCalls) == 0 && strings.TrimSpace(message.Content) != "" {
			finalText = message.Content
		}
		steps = append(steps, stepsFromEvent(request, event)...)
	}

	output, ok := submit.result()
	if !ok {
		output, ok = finalTextOutput(ctx, definition, contract, request.Run.Input, finalText)
	}
	if !ok {
		return Result{}, newError(ErrorCodeOutputInvalid, "agent did not submit a valid structured result", nil)
	}
	bindingID := target.BindingID
	return Result{
		Output:         output,
		Steps:          steps,
		ModelBindingID: &bindingID,
	}, nil
}

func (e *EinoExecutor) resolveTarget(ctx context.Context, request Request) (einoruntime.Target, error) {
	var (
		target einoruntime.Target
		err    error
	)
	if request.Run.ModelBindingID != nil {
		target, err = e.models.ResolveBinding(ctx, *request.Run.ModelBindingID)
	} else if request.Definition.ModelPolicy.BindingID != nil {
		target, err = e.models.ResolveBinding(ctx, *request.Definition.ModelPolicy.BindingID)
	} else {
		slotName := request.Definition.ModelPolicy.Slot
		if slotName == "" {
			slotName = string(model.SlotAssistant)
		}
		slotKey := model.SlotKey(slotName)
		if !slotKey.Valid() {
			return einoruntime.Target{}, newError(ErrorCodeModelUnconfigured, "agent model slot is not supported", nil)
		}
		target, err = e.models.ResolveSlot(ctx, slotKey)
	}
	if err != nil {
		return einoruntime.Target{}, classifyModelError(err)
	}
	if raw := strings.TrimSpace(request.Definition.ModelPolicy.ReasoningEffort); raw != "" {
		effort, parseErr := model.ParseReasoningEffort(raw)
		if parseErr != nil {
			return einoruntime.Target{}, newError(ErrorCodeModelUnconfigured, "agent reasoning effort is not supported", parseErr)
		}
		target.ReasoningEffort = effort
	}
	return target, nil
}

// rawInstructionInput prepends the system prompt verbatim. It replaces the
// default formatter so prompt text is never interpreted as a template.
func rawInstructionInput(_ context.Context, instruction string, input *adk.AgentInput) ([]*schema.Message, error) {
	messages := make([]*schema.Message, 0, len(input.Messages)+1)
	if instruction != "" {
		messages = append(messages, schema.SystemMessage(instruction))
	}
	messages = append(messages, input.Messages...)
	return messages, nil
}

func buildModelMessages(ctx context.Context, definition agent.Definition, input json.RawMessage) ([]*schema.Message, error) {
	mapped := make([]agent.Message, 0, 1)
	if definition.InputMapper != nil {
		produced, err := definition.InputMapper(ctx, input)
		if err != nil {
			return nil, newError(ErrorCodeExecutionFailed, "agent input could not be mapped", err)
		}
		mapped = produced
	} else {
		mapped = append(mapped, agent.Message{Role: agent.RoleUser, Content: string(input)})
	}
	messages := make([]*schema.Message, 0, len(mapped))
	for _, message := range mapped {
		switch message.Role {
		case agent.RoleAssistant:
			messages = append(messages, schema.AssistantMessage(message.Content, nil))
		default:
			messages = append(messages, schema.UserMessage(message.Content))
		}
	}
	return messages, nil
}

// finalTextOutput converts a free-text final answer into structured output
// when the definition allows it and the result still passes the schema and
// domain validators.
func finalTextOutput(
	ctx context.Context,
	definition agent.Definition,
	contract *schemaNode,
	input json.RawMessage,
	text string,
) (json.RawMessage, bool) {
	if definition.FinalTextOutput == nil || strings.TrimSpace(text) == "" {
		return nil, false
	}
	encoded, err := definition.FinalTextOutput(ctx, text)
	if err != nil || len(encoded) == 0 {
		return nil, false
	}
	decoder := json.NewDecoder(strings.NewReader(string(encoded)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, false
	}
	if problems := contract.validate(value, "result"); len(problems) > 0 {
		return nil, false
	}
	validatorCtx := agent.WithRunInput(ctx, input)
	for _, validator := range definition.Validators {
		if err := validator(validatorCtx, encoded); err != nil {
			return nil, false
		}
	}
	return encoded, true
}

func eventMessage(event *adk.AgentEvent) *schema.Message {
	if event == nil || event.Output == nil || event.Output.MessageOutput == nil {
		return nil
	}
	return event.Output.MessageOutput.Message
}

func stepsFromEvent(request Request, event *adk.AgentEvent) []agent.Step {
	message := eventMessage(event)
	if message == nil {
		return nil
	}
	steps := make([]agent.Step, 0, 2)
	if len(message.ToolCalls) > 0 {
		payload, err := json.Marshal(map[string]any{"tool_calls": message.ToolCalls})
		if err == nil {
			steps = append(steps, agent.Step{
				RunID:   request.Run.ID,
				Kind:    agent.StepKindToolCall,
				Payload: payload,
			})
		}
	}
	if message.Role == schema.Tool {
		payload, err := json.Marshal(map[string]any{
			"tool_call_id": message.ToolCallID,
			"content":      message.Content,
		})
		if err == nil {
			steps = append(steps, agent.Step{
				RunID:   request.Run.ID,
				Kind:    agent.StepKindToolResult,
				Payload: payload,
			})
		}
		return steps
	}
	if message.Role == schema.Assistant && message.Content != "" {
		payload, err := json.Marshal(map[string]any{"content": message.Content})
		if err == nil {
			steps = append(steps, agent.Step{
				RunID:   request.Run.ID,
				Kind:    agent.StepKindMessage,
				Payload: payload,
			})
		}
	}
	return steps
}

func classifyModelError(err error) error {
	if err == nil {
		return nil
	}
	var executionErr *Error
	if errors.As(err, &executionErr) {
		return executionErr
	}
	info := einoruntime.ClassifyError(err)
	switch info.Code {
	case einoruntime.ErrorCodeSlotUnconfigured:
		return newError(ErrorCodeModelUnconfigured, "no model is configured for this agent", err)
	case einoruntime.ErrorCodeModelNotVerified:
		return newError(ErrorCodeModelNotVerified, "model is not verified", err)
	case einoruntime.ErrorCodeConnectionDisabled:
		return newError(ErrorCodeModelConnectionDisabled, "model connection is disabled", err)
	case einoruntime.ErrorCodeCredentialMissing:
		return newError(ErrorCodeModelCredentialMissing, "model credential is missing", err)
	case einoruntime.ErrorCodeToolCallingUnsupported:
		return newError(ErrorCodeModelToolsUnsupported, "model does not support tool calling", err)
	default:
		return newError(ErrorCodeModelFailed, "model call failed", err)
	}
}

func classifyExecutionError(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	var executionErr *Error
	if errors.As(err, &executionErr) {
		return executionErr
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
		return newError(ErrorCodeTimeout, "agent execution timed out", err)
	}
	if errors.Is(err, context.Canceled) {
		return newError(ErrorCodeExecutionFailed, "agent execution was canceled", err)
	}
	switch einoruntime.ClassifyError(err).Code {
	case einoruntime.ErrorCodeRateLimited:
		return newError(ErrorCodeModelFailed, "model provider rate limited the request", err)
	case einoruntime.ErrorCodeUnauthorized:
		return newError(ErrorCodeModelFailed, "model provider rejected the credential", err)
	case einoruntime.ErrorCodeUnreachable:
		return newError(ErrorCodeModelFailed, "model provider is unreachable", err)
	case einoruntime.ErrorCodeTimeout:
		return newError(ErrorCodeTimeout, "model call timed out", err)
	case einoruntime.ErrorCodeUpstreamError,
		einoruntime.ErrorCodeModelNotFound,
		einoruntime.ErrorCodeToolCallingUnsupported:
		return newError(ErrorCodeModelFailed, "model call failed", err)
	}
	return newError(ErrorCodeExecutionFailed, fmt.Sprintf("agent execution failed: %v", err), err)
}
