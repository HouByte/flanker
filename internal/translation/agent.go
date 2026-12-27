package translation

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/internal/platform"
)

// AgentKey is the key of the built-in translation agent.
const AgentKey = "translation"

// Definition builds the built-in translation agent definition from its prompt bundle.
func Definition(bundle prompt.Bundle) (agent.Definition, error) {
	if bundle.AgentKey != AgentKey {
		return agent.Definition{}, fmt.Errorf("prompt bundle %s is not the translation agent", bundle.AgentKey)
	}
	if len(bundle.OutputSchema) == 0 {
		return agent.Definition{}, fmt.Errorf("translation agent requires an output schema")
	}
	definition := agent.Definition{
		Key:           AgentKey,
		Version:       bundle.Version,
		Kind:          agent.KindBuiltin,
		Description:   bundle.Description,
		SystemPrompt:  bundle.SystemPrompt,
		OutputSchema:  bundle.OutputSchema,
		PromptDigest:  bundle.Digest,
		ModelPolicy:   agent.ModelPolicy{Slot: bundle.Model.Slot},
		ToolAllowlist: bundle.Tools,
		MaxIterations: bundle.MaxIterations,
		Timeout:       bundle.Timeout,
		InputMapper:   MapInput,
		Validators:    []agent.Validator{ValidateOutput},
	}
	if bundle.Model.BindingID != "" {
		bindingID, err := platform.ParseID(bundle.Model.BindingID)
		if err != nil {
			return agent.Definition{}, fmt.Errorf("parse translation agent model binding: %w", err)
		}
		definition.ModelPolicy.BindingID = &bindingID
	}
	return definition, nil
}

// MapInput turns a stored translation request into the structured user message
// sent to the model. Language, domain, glossary, and segments are passed as
// data and never formatted into the system prompt.
func MapInput(_ context.Context, input json.RawMessage) ([]agent.Message, error) {
	request, err := decodeRequest(input)
	if err != nil {
		return nil, err
	}
	payload := map[string]any{
		"source_lang": request.SourceLang,
		"target_lang": request.TargetLang,
		"segments":    request.translatableSegments(),
	}
	if request.Domain != "" {
		payload["domain"] = request.Domain
	}
	if len(request.Glossary) > 0 {
		payload["glossary"] = request.Glossary
	}
	if request.Phonetic != "" {
		payload["phonetic"] = request.Phonetic
	}
	if len(request.Preserve) > 0 {
		payload["preserve"] = request.Preserve
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode translation request: %w", err)
	}
	return []agent.Message{{Role: agent.RoleUser, Content: string(encoded)}}, nil
}

// ValidateOutput checks the translation invariants of the structured output:
// every requested segment has exactly one result and no result is empty.
func ValidateOutput(ctx context.Context, output json.RawMessage) error {
	var result TranslationResult
	if err := json.Unmarshal(output, &result); err != nil {
		return fmt.Errorf("translation output is not valid JSON")
	}
	input, ok := agent.RunInputFromContext(ctx)
	if !ok {
		return nil
	}
	request, err := decodeRequest(input)
	if err != nil {
		return fmt.Errorf("translation request is not valid JSON")
	}
	known := make(map[string]struct{}, len(request.Segments))
	for _, segment := range request.Segments {
		known[segment.ID] = struct{}{}
	}
	required := make(map[string]struct{}, len(request.Segments))
	for _, segment := range request.translatableSegments() {
		required[segment.ID] = struct{}{}
	}
	seen := make(map[string]int, len(result.Segments))
	for _, segment := range result.Segments {
		if _, ok := known[segment.ID]; !ok {
			return fmt.Errorf("segment %s is not part of the request", segment.ID)
		}
		seen[segment.ID]++
		if _, required := required[segment.ID]; required && strings.TrimSpace(segment.TranslatedText) == "" {
			return fmt.Errorf("segment %s has an empty translation", segment.ID)
		}
	}
	for id := range required {
		if seen[id] != 1 {
			return fmt.Errorf("segment %s must have exactly one result", id)
		}
	}
	return nil
}
