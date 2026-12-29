package explore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"

	einotool "github.com/cloudwego/eino/components/tool"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/runtime"
	"github.com/HouByte/flanker/internal/platform"
)

// RunRequest describes one parent-triggered explore run.
type RunRequest struct {
	Question             string
	Breadth              string
	Roots                []string
	ParentRunID          platform.ID
	ParentModelBindingID platform.ID
}

// RunResult contains the report returned to the parent agent.
type RunResult struct {
	Report string
}

// Runner executes the built-in explore agent and supplies its mindctx tools.
type Runner struct {
	executor   runtime.Executor
	tools      ToolSource
	definition agent.Definition
	logger     *slog.Logger
}

// NewRunner creates a runner with the supplied executor and tool source.
func NewRunner(executor runtime.Executor, tools ToolSource, definition agent.Definition, logger *slog.Logger) *Runner {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Runner{
		executor:   executor,
		tools:      tools,
		definition: definition.Clone(),
		logger:     logger,
	}
}

// NewRuntimeRunner creates a runner backed by a dedicated Eino executor.
func NewRuntimeRunner(models runtime.ModelResolver, tools ToolSource, definition agent.Definition, logger *slog.Logger) *Runner {
	runner := NewRunner(nil, tools, definition, logger)
	runner.executor = runtime.NewEinoExecutor(models, runner, logger)
	return runner
}

// Tools returns the mindctx tools for the request definition's roots.
func (r *Runner) Tools(ctx context.Context, request runtime.Request) ([]einotool.BaseTool, error) {
	if r == nil || r.tools == nil || len(request.Definition.ResourceRoots) == 0 {
		return nil, nil
	}
	return r.tools.Tools(ctx, append([]string(nil), request.Definition.ResourceRoots...))
}

// Run executes one explore request and returns its validated report.
func (r *Runner) Run(ctx context.Context, request RunRequest) (RunResult, error) {
	if r == nil || r.executor == nil {
		return RunResult{}, errors.New("explore runner is not configured")
	}
	if len(request.Roots) == 0 {
		return RunResult{}, platform.NewValidation("roots", "required", "explore requires at least one project root")
	}
	questionRequest, err := decodeQuestionRequestFromRequest(request)
	if err != nil {
		return RunResult{}, err
	}
	input, err := json.Marshal(questionRequest)
	if err != nil {
		return RunResult{}, fmt.Errorf("encode explore run input: %w", err)
	}
	definition := r.definition.Clone()
	definition.ResourceRoots = append([]string(nil), request.Roots...)
	if request.ParentModelBindingID.Valid() {
		parentBindingID := request.ParentModelBindingID
		definition.ModelPolicy = agent.ModelPolicy{
			BindingID:       &parentBindingID,
			ReasoningEffort: string(DefaultReasoningEffort),
		}
		r.logger.Debug("explore uses the parent model", "run_id", request.ParentRunID.String(), "binding_id", parentBindingID.String())
	}
	run := agent.Run{
		ID:             request.ParentRunID,
		AgentKey:       AgentKey,
		AgentVersion:   definition.Version,
		PromptVersion:  definition.Version,
		PromptDigest:   definition.PromptDigest,
		InvocationKind: agent.InvocationOneShot,
		Status:         agent.StatusRunning,
		Input:          input,
	}
	result, err := r.executor.Execute(ctx, runtime.Request{Run: run, Definition: definition})
	if err != nil {
		return RunResult{}, classifyExploreExecutionError(err)
	}
	return decodeRunOutput(ctx, result)
}

func decodeRunOutput(ctx context.Context, result runtime.Result) (RunResult, error) {
	var output Result
	if err := json.Unmarshal(result.Output, &output); err != nil {
		return RunResult{}, errors.New("explore executor returned invalid output")
	}
	if err := ValidateOutput(ctx, result.Output); err != nil {
		return RunResult{}, err
	}
	return RunResult{Report: output.Report}, nil
}

func classifyExploreExecutionError(err error) error {
	var executionErr *runtime.Error
	if errors.As(err, &executionErr) &&
		executionErr.Code == runtime.ErrorCodeModelFailed &&
		executionErr.Message == "model provider rate limited the request" {
		return platform.NewRateLimit(60, "the explore model is rate limited; retry later or select another model for this portal")
	}
	return fmt.Errorf("execute explore agent: %w", err)
}

func decodeQuestionRequestFromRequest(request RunRequest) (questionRequest, error) {
	if request.ParentRunID != "" && !request.ParentRunID.Valid() {
		return questionRequest{}, platform.NewValidation("parent_run_id", "invalid", "parent run ID must be a canonical ULID")
	}
	raw, err := json.Marshal(questionRequest{Question: request.Question, Breadth: request.Breadth})
	if err != nil {
		return questionRequest{}, err
	}
	return decodeQuestionRequest(raw)
}
