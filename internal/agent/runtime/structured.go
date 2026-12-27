package runtime

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"

	"github.com/HouByte/flanker/internal/agent"
)

// SubmitResultToolName is the synthetic terminal tool every structured agent
// uses to deliver its result.
const SubmitResultToolName = "submit_result"

// submitResultTool validates the structured output of one agent run.
type submitResultTool struct {
	info       *schema.ToolInfo
	schema     *schemaNode
	validators []agent.Validator
	finish     func(ctx context.Context) error
	input      json.RawMessage

	mu        sync.Mutex
	output    json.RawMessage
	submitted bool
}

func newSubmitResultTool(definition agent.Definition, contract *schemaNode, input json.RawMessage) *submitResultTool {
	info := &schema.ToolInfo{
		Name: SubmitResultToolName,
		Desc: "Submit the final structured result of this run. Call this tool exactly once with the complete result object.",
	}
	if converted := contract.toEino(); converted != nil {
		info.ParamsOneOf = schema.NewParamsOneOfByJSONSchema(converted)
	}
	return &submitResultTool{
		info:       info,
		schema:     contract,
		validators: definition.Validators,
		finish:     adk.SetToolReturnDirectly,
		input:      input,
	}
}

// Info returns the tool contract of the structured output.
func (t *submitResultTool) Info(context.Context) (*schema.ToolInfo, error) {
	return t.info, nil
}

// InvokableRun validates the submitted result and ends the run when it passes.
func (t *submitResultTool) InvokableRun(ctx context.Context, argumentsInJSON string, _ ...tool.Option) (string, error) {
	decoder := json.NewDecoder(bytes.NewReader([]byte(argumentsInJSON)))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return "", newError(ErrorCodeOutputInvalid, "structured output is not valid JSON", err)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return "", newError(ErrorCodeOutputInvalid, "structured output could not be encoded", err)
	}
	if problems := t.schema.validate(value, "result"); len(problems) > 0 {
		return submitFeedback("invalid", problems), nil
	}
	validatorCtx := agent.WithRunInput(ctx, t.input)
	for _, validator := range t.validators {
		if err := validator(validatorCtx, encoded); err != nil {
			return submitFeedback("invalid", []string{err.Error()}), nil
		}
	}
	t.mu.Lock()
	t.output = encoded
	t.submitted = true
	t.mu.Unlock()
	if t.finish != nil {
		if err := t.finish(ctx); err != nil {
			return "", newError(ErrorCodeExecutionFailed, "structured output could not end the run", err)
		}
	}
	return submitFeedback("accepted", nil), nil
}

// result returns the accepted structured output of the run.
func (t *submitResultTool) result() (json.RawMessage, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.output, t.submitted
}

func submitFeedback(status string, problems []string) string {
	payload := map[string]any{"status": status}
	if len(problems) > 0 {
		payload["errors"] = problems
	} else {
		payload["errors"] = []string{}
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Sprintf(`{"status":%q}`, status)
	}
	return string(encoded)
}
