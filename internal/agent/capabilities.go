package agent

import (
	"context"
	"encoding/json"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/platform"
)

// Capability names of the agent domain.
const (
	// CapabilityRunGet reads one agent run.
	CapabilityRunGet = "agent.run.get"
)

// RunDTO is the transport model of one agent run.
type RunDTO struct {
	ID             string            `json:"id"`
	AgentKey       string            `json:"agent_key"`
	AgentVersion   int               `json:"agent_version"`
	PromptVersion  int               `json:"prompt_version"`
	Status         string            `json:"status"`
	Input          json.RawMessage   `json:"input,omitempty"`
	Output         json.RawMessage   `json:"output,omitempty"`
	ErrorCode      *string           `json:"error_code,omitempty"`
	Usage          UsageDTO          `json:"usage"`
	ModelBindingID *string           `json:"model_binding_id,omitempty"`
	CreatedAtMs    int64             `json:"created_at_ms"`
	StartedAtMs    *int64            `json:"started_at_ms,omitempty"`
	EndedAtMs      *int64            `json:"ended_at_ms,omitempty"`
	Revision       platform.Revision `json:"revision"`
}

// UsageDTO is the transport model of the token usage of one agent run.
type UsageDTO struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// ToRunDTO converts one run into its transport model.
func ToRunDTO(run Run) RunDTO {
	dto := RunDTO{
		ID:            run.ID.String(),
		AgentKey:      run.AgentKey,
		AgentVersion:  run.AgentVersion,
		PromptVersion: run.PromptVersion,
		Status:        string(run.Status),
		Input:         run.Input,
		Output:        run.Output,
		ErrorCode:     run.ErrorCode,
		Usage: UsageDTO{
			InputTokens:  run.Usage.InputTokens,
			OutputTokens: run.Usage.OutputTokens,
			TotalTokens:  run.Usage.TotalTokens,
		},
		CreatedAtMs: platform.UnixMillis(run.CreatedAt),
		Revision:    run.Revision,
	}
	if run.ModelBindingID != nil {
		value := run.ModelBindingID.String()
		dto.ModelBindingID = &value
	}
	if run.StartedAt != nil {
		value := platform.UnixMillis(*run.StartedAt)
		dto.StartedAtMs = &value
	}
	if run.EndedAt != nil {
		value := platform.UnixMillis(*run.EndedAt)
		dto.EndedAtMs = &value
	}
	return dto
}

// CapabilityDefinitions returns the agent capability definitions.
func CapabilityDefinitions(service *Service) []capability.Definition {
	runSchema := capability.ObjectSchema(map[string]any{
		"id":               capability.StringSchema(),
		"agent_key":        capability.StringSchema(),
		"agent_version":    capability.IntegerSchema(),
		"prompt_version":   capability.IntegerSchema(),
		"status":           capability.StringSchema(),
		"input":            capability.AnySchema(),
		"output":           capability.AnySchema(),
		"error_code":       capability.NullableStringSchema(),
		"model_binding_id": capability.NullableStringSchema(),
		"usage": capability.ObjectSchema(map[string]any{
			"input_tokens":  capability.IntegerSchema(),
			"output_tokens": capability.IntegerSchema(),
			"total_tokens":  capability.IntegerSchema(),
		}, "input_tokens", "output_tokens", "total_tokens"),
		"created_at_ms": capability.IntegerSchema(),
		"started_at_ms": capability.NullableIntegerSchema(),
		"ended_at_ms":   capability.NullableIntegerSchema(),
		"revision":      capability.IntegerSchema(),
	}, "id", "agent_key", "agent_version", "prompt_version", "status", "usage", "created_at_ms", "revision")

	return []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityRunGet,
				Title:       "Get agent run",
				Description: "Return one agent run with its status, structured output, and token usage.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"run_id": capability.StringSchema(),
				}, "run_id"),
				OutputSchema:  runSchema,
				RequiredScope: capability.ScopeAgentRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				TargetType:    "agent_run",
				Mutating:      false,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var input struct {
					RunID string `json:"run_id"`
				}
				if err := capability.DecodeObject(call.Input, &input); err != nil {
					return nil, err
				}
				runID, err := platform.ParseID(input.RunID)
				if err != nil {
					return nil, platform.NewValidation("run_id", "invalid", "run_id must be a canonical ULID")
				}
				run, err := service.Get(ctx, runID)
				if err != nil {
					return nil, err
				}
				return ToRunDTO(run), nil
			},
		},
	}
}
