package portal

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/platform"
)

func TestDefinitionForRunInjectsPortalRuntimeInstructions(t *testing.T) {
	prompt, digest, err := NormalizePrompt("# 角色\n你是产品答疑助手。")
	if err != nil {
		t.Fatalf("NormalizePrompt() error = %v", err)
	}
	snapshot, err := encodeRunSnapshot(RunSnapshot{
		Message:         "今天星期几",
		PromptText:      prompt,
		PromptSHA256:    digest,
		ReasoningEffort: "medium",
	})
	if err != nil {
		t.Fatalf("encodeRunSnapshot() error = %v", err)
	}
	bindingID := platform.ID("01J0000000000000000000000B")
	run := agent.Run{
		ID:             platform.ID("01J0000000000000000000000A"),
		AgentKey:       RuntimeAgentKey,
		AgentVersion:   1,
		Input:          snapshot,
		PromptDigest:   digest,
		ModelBindingID: &bindingID,
	}
	now := time.Date(2026, 12, 29, 8, 30, 0, 0, time.FixedZone("CST", 8*60*60))

	definition, err := DefinitionForRun(run, now)
	if err != nil {
		t.Fatalf("DefinitionForRun() error = %v", err)
	}
	for _, fragment := range []string{prompt, portalVisitorInstruction, "2026-12-29", "Tuesday", "UTC+08:00", portalOutputInstruction} {
		if !strings.Contains(definition.SystemPrompt, fragment) {
			t.Fatalf("system prompt is missing %q:\n%s", fragment, definition.SystemPrompt)
		}
	}
	if definition.FinalTextOutput == nil {
		t.Fatal("portal definition must accept a final text answer")
	}
	output, err := definition.FinalTextOutput(context.Background(), "  今天是星期二。  ")
	if err != nil {
		t.Fatalf("FinalTextOutput() error = %v", err)
	}
	var payload map[string]string
	if err := json.Unmarshal(output, &payload); err != nil {
		t.Fatalf("decode fallback output: %v", err)
	}
	if payload["answer"] != "今天是星期二。" {
		t.Fatalf("fallback answer = %q", payload["answer"])
	}
}
