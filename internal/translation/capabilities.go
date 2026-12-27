package translation

import (
	"context"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/outbox"
)

// CapabilityDefinitions returns the translation capability definitions.
func CapabilityDefinitions(service *Service) []capability.Definition {
	segmentSchema := capability.ObjectSchema(map[string]any{
		"id":   capability.StringSchema(),
		"text": capability.StringSchema(),
	}, "id", "text")

	translateOutput := capability.ObjectSchema(map[string]any{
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
				Name:        CapabilityTranslate,
				Title:       "Translate text",
				Description: "Submit one translation run to the built-in translation agent and return the queued run.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"segments":    capability.ArraySchema(segmentSchema),
					"source_lang": capability.StringSchema(),
					"target_lang": capability.StringSchema(),
					"domain":      capability.StringSchema(),
					"glossary": capability.ArraySchema(capability.ObjectSchema(map[string]any{
						"source": capability.StringSchema(),
						"target": capability.StringSchema(),
					}, "source", "target")),
					"phonetic": capability.EnumSchema(PhoneticNone, PhoneticSource, PhoneticTarget, PhoneticBoth),
					"preserve": capability.ArraySchema(capability.EnumSchema(PreserveMarkdown, PreserveCode, PreservePlain)),
				}, "segments", "source_lang", "target_lang"),
				OutputSchema:  translateOutput,
				RequiredScope: capability.ScopeAgentRun,
				Idempotency:   capability.IdempotencyRequired,
				EmittedEvents: []string{
					outbox.TopicAgentRunQueued,
					outbox.TopicAgentRunSucceeded,
					outbox.TopicAgentRunFailed,
				},
				TargetType: "agent_run",
				Mutating:   true,
			},
			Handler: func(ctx context.Context, call capability.Call) (any, error) {
				var request TranslateRequest
				if err := capability.DecodeObject(call.Input, &request); err != nil {
					return nil, err
				}
				run, err := service.Translate(ctx, call.Principal, request, call.RequestID)
				if err != nil {
					return nil, err
				}
				return agent.ToRunDTO(run), nil
			},
		},
		{
			Descriptor: capability.Descriptor{
				Name:        CapabilityLexiconLookup,
				Title:       "Look up a translation term",
				Description: "Look up one term in the built-in high frequency lexicon without calling a model.",
				InputSchema: capability.ObjectSchema(map[string]any{
					"term":        capability.StringSchema(),
					"source_lang": capability.StringSchema(),
					"target_lang": capability.StringSchema(),
				}, "term", "source_lang", "target_lang"),
				OutputSchema: capability.ObjectSchema(map[string]any{
					"found":       capability.BooleanSchema(),
					"term":        capability.StringSchema(),
					"translation": capability.StringSchema(),
					"source_lang": capability.StringSchema(),
					"target_lang": capability.StringSchema(),
					"note":        capability.StringSchema(),
				}, "found", "term", "source_lang", "target_lang"),
				RequiredScope: capability.ScopeAgentRead,
				Idempotency:   capability.IdempotencyNone,
				EmittedEvents: []string{},
				Mutating:      false,
			},
			Handler: func(_ context.Context, call capability.Call) (any, error) {
				var request LookupRequest
				if err := capability.DecodeObject(call.Input, &request); err != nil {
					return nil, err
				}
				if err := request.Validate(); err != nil {
					return nil, err
				}
				entry, found := service.Lookup(request.SourceLang, request.TargetLang, request.Term)
				result := LookupResult{
					Found:      found,
					Term:       request.Term,
					SourceLang: request.SourceLang,
					TargetLang: request.TargetLang,
				}
				if found {
					result.Translation = entry.Translation
					result.Note = entry.Note
				}
				return result, nil
			},
		},
	}
}
