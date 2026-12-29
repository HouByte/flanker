package explore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
)

// AgentKey is the key of the built-in explore agent.
const AgentKey = "explore"

// DefaultReasoningEffort is fixed for the current explore agent version.
const DefaultReasoningEffort = model.ReasoningEffortMedium

type questionRequest struct {
	Question string `json:"question"`
	Breadth  string `json:"breadth,omitempty"`
}

// Result is the structured output of the built-in explore agent.
type Result struct {
	Report string `json:"report"`
}

// Definition builds the explore agent definition from its prompt bundle.
func Definition(bundle prompt.Bundle) (agent.Definition, error) {
	if bundle.AgentKey != AgentKey {
		return agent.Definition{}, fmt.Errorf("prompt bundle %s is not the explore agent", bundle.AgentKey)
	}
	if len(bundle.OutputSchema) == 0 {
		return agent.Definition{}, errors.New("explore agent requires an output schema")
	}
	slot := strings.TrimSpace(bundle.Model.Slot)
	if slot == "" {
		slot = string(model.SlotQuick)
	}
	return agent.Definition{
		Key:             AgentKey,
		Version:         bundle.Version,
		Kind:            agent.KindBuiltin,
		Description:     bundle.Description,
		SystemPrompt:    bundle.SystemPrompt,
		OutputSchema:    bundle.OutputSchema,
		PromptDigest:    bundle.Digest,
		ModelPolicy:     agent.ModelPolicy{Slot: slot, ReasoningEffort: string(DefaultReasoningEffort)},
		ToolAllowlist:   bundle.Tools,
		MaxIterations:   bundle.MaxIterations,
		Timeout:         bundle.Timeout,
		InputMapper:     MapInput,
		FinalTextOutput: reportFromText,
		Validators:      []agent.Validator{ValidateOutput},
	}, nil
}

// MapInput turns an explore request into one structured user message.
func MapInput(_ context.Context, input json.RawMessage) ([]agent.Message, error) {
	request, err := decodeQuestionRequest(input)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(request)
	if err != nil {
		return nil, fmt.Errorf("encode explore request: %w", err)
	}
	return []agent.Message{{Role: agent.RoleUser, Content: string(payload)}}, nil
}

func decodeQuestionRequest(raw json.RawMessage) (questionRequest, error) {
	var request questionRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return questionRequest{}, platform.NewValidation("input", "invalid_json", "explore input must be a valid JSON object")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return questionRequest{}, platform.NewValidation("input", "invalid_json", "explore input must contain one JSON object")
	}
	request.Question = strings.TrimSpace(request.Question)
	if request.Question == "" {
		return questionRequest{}, platform.NewValidation("question", "required", "question is required")
	}
	breadth, err := normalizeBreadth(request.Breadth)
	if err != nil {
		return questionRequest{}, err
	}
	request.Breadth = breadth
	return request, nil
}

func normalizeBreadth(raw string) (string, error) {
	breadth := strings.ToLower(strings.TrimSpace(raw))
	switch breadth {
	case "", "quick", "medium", "thorough":
		return breadth, nil
	default:
		return "", platform.NewValidation("breadth", "invalid", "breadth must be quick, medium, or thorough")
	}
}

func reportFromText(_ context.Context, text string) (json.RawMessage, error) {
	report := strings.TrimSpace(text)
	if report == "" {
		return nil, errors.New("explore report is empty")
	}
	return json.Marshal(Result{Report: report})
}

// ValidateOutput requires a non-empty report.
func ValidateOutput(_ context.Context, output json.RawMessage) error {
	var result Result
	if err := json.Unmarshal(output, &result); err != nil {
		return errors.New("explore output must be a JSON object")
	}
	if strings.TrimSpace(result.Report) == "" {
		return errors.New("explore report must not be empty")
	}
	return nil
}
