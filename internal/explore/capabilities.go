package explore

import (
	"context"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/platform"
)

// CapabilityExplore is the capability and parent-tool name for the explore subagent.
const CapabilityExplore = "explore"

// CapabilityDefinitions returns the explore capability definition.
func CapabilityDefinitions(runner *Runner) []capability.Definition {
	resultSchema := capability.ObjectSchema(map[string]any{
		"report": capability.StringSchema(),
	}, "report")
	return []capability.Definition{
		{
			Descriptor: capability.Descriptor{
				Name:  CapabilityExplore,
				Title: "Explore project files",
				Description: "Search and read one attached project directory to answer a focused code or file question. " +
					"Use it when the answer depends on files in the attached knowledge directories; do not use it for general conversation or when no directory is attached. " +
					"Returns a report with path:line citations.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"question": capability.StringSchema(),
					"breadth":  capability.EnumSchema("quick", "medium", "thorough"),
				}, "question"),
				OutputSchema:  resultSchema,
				RequiredScope: capability.ScopeAgentRun,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				Mutating:      false,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				input, err := decodeQuestionRequest(call.Input)
				if err != nil {
					return nil, err
				}
				roots, ok := agent.ResourceRootsFromContext(ctx)
				if !ok {
					return nil, platform.NewValidation("resource_roots", "required", "explore requires an attached project directory")
				}
				parentRunID, _ := agent.CurrentRunIDFromContext(ctx)
				parentModelBindingID, _ := agent.CurrentModelBindingIDFromContext(ctx)
				result, err := runner.Run(ctx, RunRequest{
					Question:             input.Question,
					Breadth:              input.Breadth,
					Roots:                roots,
					ParentRunID:          parentRunID,
					ParentModelBindingID: parentModelBindingID,
				})
				if err != nil {
					return nil, err
				}
				return Result{Report: result.Report}, nil
			},
		},
	}
}
