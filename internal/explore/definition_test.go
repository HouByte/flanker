package explore

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/prompts"
)

func exploreBundle(t *testing.T) prompt.Bundle {
	t.Helper()
	registry, err := prompt.Load(prompts.FS(), "agents")
	if err != nil {
		t.Fatalf("prompt.Load() error = %v", err)
	}
	bundle, ok := registry.ActiveBundle(AgentKey)
	if !ok {
		t.Fatal("the explore prompt bundle is missing")
	}
	return bundle
}

func TestDefinitionRunsOnTheQuickSlotWithMediumEffort(t *testing.T) {
	definition, err := Definition(exploreBundle(t))
	if err != nil {
		t.Fatalf("Definition() error = %v", err)
	}
	if err := definition.Validate(); err != nil {
		t.Fatalf("definition must be valid: %v", err)
	}
	if definition.Key != AgentKey {
		t.Fatalf("key = %q, want %q", definition.Key, AgentKey)
	}
	if definition.Kind != agent.KindBuiltin {
		t.Fatalf("kind = %q, want %q", definition.Kind, agent.KindBuiltin)
	}
	if definition.ModelPolicy.Slot != "quick" {
		t.Fatalf("model slot = %q, want quick", definition.ModelPolicy.Slot)
	}
	if definition.ModelPolicy.ReasoningEffort != "medium" {
		t.Fatalf("reasoning effort = %q, want medium", definition.ModelPolicy.ReasoningEffort)
	}
	if len(definition.ToolAllowlist) != 0 {
		t.Fatalf("tool allowlist = %v, want no declared tools", definition.ToolAllowlist)
	}
	if definition.MaxIterations != 6 {
		t.Fatalf("max iterations = %d, want 6", definition.MaxIterations)
	}
	if definition.Timeout.Milliseconds() != 45000 {
		t.Fatalf("timeout = %s, want 45s", definition.Timeout)
	}
	if definition.InputMapper == nil || definition.FinalTextOutput == nil {
		t.Fatal("definition requires an input mapper and a final text output builder")
	}
	if len(definition.Validators) != 1 {
		t.Fatalf("validators = %d, want 1", len(definition.Validators))
	}
}

func TestDefinitionOutputSchemaIsReport(t *testing.T) {
	definition, err := Definition(exploreBundle(t))
	if err != nil {
		t.Fatalf("Definition() error = %v", err)
	}
	var schema struct {
		Type                 string                     `json:"type"`
		AdditionalProperties bool                       `json:"additionalProperties"`
		Required             []string                   `json:"required"`
		Properties           map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(definition.OutputSchema, &schema); err != nil {
		t.Fatalf("output schema is not valid JSON: %v", err)
	}
	if schema.Type != "object" || schema.AdditionalProperties {
		t.Fatalf("output schema = %s, want a closed object", definition.OutputSchema)
	}
	if len(schema.Required) != 1 || schema.Required[0] != "report" {
		t.Fatalf("required = %v, want [report]", schema.Required)
	}
	if len(schema.Properties) != 1 {
		t.Fatalf("properties = %v, want only report", schema.Properties)
	}
	var report map[string]any
	if err := json.Unmarshal(schema.Properties["report"], &report); err != nil {
		t.Fatalf("report property is not valid JSON: %v", err)
	}
	if report["type"] != "string" {
		t.Fatalf("report property = %v, want a string", report)
	}
}

func TestDefinitionRejectsForeignBundle(t *testing.T) {
	bundle := exploreBundle(t)
	bundle.AgentKey = "translation"
	if _, err := Definition(bundle); err == nil {
		t.Fatal("Definition() must reject a bundle of another agent")
	}
}

func TestDefinitionRejectsBundleWithoutOutputSchema(t *testing.T) {
	bundle := exploreBundle(t)
	bundle.OutputSchema = nil
	if _, err := Definition(bundle); err == nil {
		t.Fatal("Definition() must reject a bundle without an output schema")
	}
}

func TestMapInputBuildsOneUserMessage(t *testing.T) {
	messages, err := MapInput(context.Background(), json.RawMessage(`{"question":"where is the router","breadth":"thorough"}`))
	if err != nil {
		t.Fatalf("MapInput() error = %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	if messages[0].Role != agent.RoleUser {
		t.Fatalf("role = %q, want %q", messages[0].Role, agent.RoleUser)
	}
	if !strings.Contains(messages[0].Content, "where is the router") {
		t.Fatalf("content = %q, want the question", messages[0].Content)
	}
	if !strings.Contains(messages[0].Content, "thorough") {
		t.Fatalf("content = %q, want the requested breadth", messages[0].Content)
	}
}

func TestMapInputOmitsAbsentBreadth(t *testing.T) {
	messages, err := MapInput(context.Background(), json.RawMessage(`{"question":"where is the router"}`))
	if err != nil {
		t.Fatalf("MapInput() error = %v", err)
	}
	if len(messages) != 1 {
		t.Fatalf("messages = %d, want 1", len(messages))
	}
	if strings.Contains(strings.ToLower(messages[0].Content), "breadth") {
		t.Fatalf("content = %q, want no breadth instruction", messages[0].Content)
	}
}

func TestMapInputRejectsMissingQuestion(t *testing.T) {
	for _, raw := range []string{`{}`, `{"question":"   "}`, `{"breadth":"quick"}`} {
		if _, err := MapInput(context.Background(), json.RawMessage(raw)); err == nil {
			t.Fatalf("MapInput(%s) must reject a missing question", raw)
		}
	}
	if _, err := MapInput(context.Background(), json.RawMessage(`not json`)); err == nil {
		t.Fatal("MapInput() must reject input that is not JSON")
	}
}

func TestMapInputRejectsUnknownBreadth(t *testing.T) {
	if _, err := MapInput(context.Background(), json.RawMessage(`{"question":"q","breadth":"deep"}`)); err == nil {
		t.Fatal("MapInput() must reject an unsupported breadth")
	}
}

func TestReportFromTextWrapsText(t *testing.T) {
	encoded, err := reportFromText(context.Background(), "the router lives in internal/portal")
	if err != nil {
		t.Fatalf("reportFromText() error = %v", err)
	}
	var output struct {
		Report string `json:"report"`
	}
	if err := json.Unmarshal(encoded, &output); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	if output.Report != "the router lives in internal/portal" {
		t.Fatalf("report = %q, want the free text", output.Report)
	}
}

func TestValidateOutputRequiresReport(t *testing.T) {
	if err := ValidateOutput(context.Background(), json.RawMessage(`{"report":"answer"}`)); err != nil {
		t.Fatalf("ValidateOutput() error = %v", err)
	}
	for _, raw := range []string{`{"report":""}`, `{"report":"   "}`, `{}`, `not json`} {
		if err := ValidateOutput(context.Background(), json.RawMessage(raw)); err == nil {
			t.Fatalf("ValidateOutput(%s) must reject an empty report", raw)
		}
	}
}
