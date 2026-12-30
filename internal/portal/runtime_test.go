package portal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	agentprompt "github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/internal/platform"
	promptassets "github.com/HouByte/flanker/prompts"
)

func loadPortalPromptBundle(t *testing.T) agentprompt.Bundle {
	t.Helper()
	registry, err := agentprompt.Load(promptassets.FS(), "agents")
	if err != nil {
		t.Fatalf("load prompt registry: %v", err)
	}
	bundle, ok := registry.ActiveBundle(RuntimeAgentKey)
	if !ok {
		t.Fatal("portal prompt bundle is missing")
	}
	return bundle
}

func buildPortalRunSnapshot(
	t *testing.T,
	bundle agentprompt.Bundle,
	userPrompt string,
	projectDirs []string,
	now time.Time,
) (RunSnapshot, agent.Run) {
	t.Helper()
	normalizedPrompt, promptDigest, err := NormalizePrompt(userPrompt)
	if err != nil {
		t.Fatalf("NormalizePrompt() error = %v", err)
	}
	systemPrompt, systemDigest, err := composePortalSystemPrompt(bundle.SystemPrompt, portalPromptInput{
		PortalName:        "产品答疑",
		PortalDescription: "按产品文档回答问题",
		UserPrompt:        normalizedPrompt,
		HasProjectDir:     len(projectDirs) > 0,
		Now:               now,
	})
	if err != nil {
		t.Fatalf("composePortalSystemPrompt() error = %v", err)
	}
	snapshot := RunSnapshot{
		Message:               "今天星期几？",
		UserPrompt:            normalizedPrompt,
		UserPromptSHA256:      promptDigest,
		SystemPrompt:          systemPrompt,
		SystemPromptSHA256:    systemDigest,
		PromptTemplateVersion: bundle.Version,
		ReasoningEffort:       "medium",
		KnowledgeDirs:         append([]string(nil), projectDirs...),
	}
	encoded, err := encodeRunSnapshot(snapshot)
	if err != nil {
		t.Fatalf("encodeRunSnapshot() error = %v", err)
	}
	bindingID := platform.ID("01J0000000000000000000000B")
	run := agent.Run{
		ID:             platform.ID("01J0000000000000000000000A"),
		AgentKey:       RuntimeAgentKey,
		AgentVersion:   bundle.Version,
		Input:          encoded,
		PromptDigest:   systemDigest,
		ModelBindingID: &bindingID,
	}
	return snapshot, run
}

func TestRuntimeDefinitionAndEmptyUserPromptUseBuiltInDefaults(t *testing.T) {
	bundle := loadPortalPromptBundle(t)
	definition, err := RuntimeDefinition(bundle)
	if err != nil {
		t.Fatalf("RuntimeDefinition() error = %v", err)
	}
	if definition.Key != RuntimeAgentKey || definition.Version != bundle.Version ||
		definition.PromptDigest != bundle.Digest || !strings.Contains(string(definition.OutputSchema), "answer") {
		t.Fatalf("runtime definition = %+v", definition)
	}

	now := time.Date(2026, 12, 29, 8, 30, 0, 0, time.FixedZone("CST", 8*60*60))
	snapshot, run := buildPortalRunSnapshot(t, bundle, "", nil, now)
	for _, fragment := range []string{
		"产品答疑",
		"按产品文档回答问题",
		"## Default behavior",
		"## Visitor boundary (non-negotiable)",
		"2026-12-29 08:30, Tuesday",
		"CST, UTC+08:00",
		"## Output contract",
		"submit_result",
	} {
		if !strings.Contains(snapshot.SystemPrompt, fragment) {
			t.Fatalf("built-in prompt is missing %q:\n%s", fragment, snapshot.SystemPrompt)
		}
	}
	if strings.Contains(snapshot.SystemPrompt, "User rules (higher priority)") {
		t.Fatalf("empty user prompt unexpectedly rendered a user section:\n%s", snapshot.SystemPrompt)
	}
	if snapshot.UserPrompt != "" || snapshot.UserPromptSHA256 == "" {
		t.Fatalf("empty user prompt snapshot = %+v", snapshot)
	}
	emptySum := sha256.Sum256(nil)
	if snapshot.UserPromptSHA256 != hex.EncodeToString(emptySum[:]) {
		t.Fatalf("empty prompt digest = %q", snapshot.UserPromptSHA256)
	}

	resolved, err := DefinitionForRun(run, bundle)
	if err != nil {
		t.Fatalf("DefinitionForRun() error = %v", err)
	}
	if resolved.SystemPrompt != snapshot.SystemPrompt || resolved.PromptDigest != snapshot.SystemPromptSHA256 {
		t.Fatalf("resolved definition = %+v", resolved)
	}
	if resolved.FinalTextOutput == nil {
		t.Fatal("portal definition must accept a final text answer")
	}
	output, err := resolved.FinalTextOutput(context.Background(), "  今天是星期二。  ")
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

func firstDefaultRequirement(t *testing.T, template string) string {
	t.Helper()
	beforeUser := strings.SplitN(template, "{{#if has_user_prompt}}", 2)[0]
	for _, line := range strings.Split(beforeUser, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "- ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		}
	}
	t.Fatal("portal prompt template has no default requirement")
	return ""
}

func firstFixedRequirement(t *testing.T, template string) string {
	t.Helper()
	fixed := false
	for _, line := range strings.Split(template, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "<!-- fixed:start -->" {
			fixed = true
			continue
		}
		if trimmed == "<!-- fixed:end -->" {
			fixed = false
			continue
		}
		if fixed && strings.HasPrefix(trimmed, "- ") {
			return strings.TrimSpace(strings.TrimPrefix(trimmed, "- "))
		}
	}
	t.Fatal("portal prompt template has no fixed requirement")
	return ""
}

func TestPortalPromptMergeGivesUserRulesPriorityAndDeduplicates(t *testing.T) {
	bundle := loadPortalPromptBundle(t)
	duplicateDefault := firstDefaultRequirement(t, bundle.SystemPrompt)
	duplicateFixed := firstFixedRequirement(t, bundle.SystemPrompt)
	userPrompt := strings.Join([]string{
		"- " + duplicateDefault,
		"- " + duplicateFixed,
		"- 请用中文回答。",
		"- 请用中文回答。",
		"- 需要步骤时，先给结论再列出步骤。",
	}, "\n")
	stored, storedDigest, err := NormalizePrompt(userPrompt)
	if err != nil {
		t.Fatalf("NormalizePrompt() error = %v", err)
	}
	if stored != userPrompt {
		t.Fatalf("NormalizePrompt() changed the stored user prompt: %q", stored)
	}
	systemPrompt, _, err := composePortalSystemPrompt(bundle.SystemPrompt, portalPromptInput{
		PortalName:        "产品答疑",
		PortalDescription: "按产品文档回答问题",
		UserPrompt:        stored,
		Now:               time.Date(2026, 12, 29, 8, 30, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("composePortalSystemPrompt() error = %v", err)
	}
	if strings.Count(systemPrompt, duplicateDefault) != 1 {
		t.Fatalf("duplicate default requirement was not deduplicated:\n%s", systemPrompt)
	}
	if strings.Count(systemPrompt, duplicateFixed) != 1 {
		t.Fatalf("duplicate fixed requirement was not deduplicated:\n%s", systemPrompt)
	}
	if strings.Count(systemPrompt, "请用中文回答。") != 1 {
		t.Fatalf("duplicate user requirement was not deduplicated:\n%s", systemPrompt)
	}
	if !strings.Contains(systemPrompt, "需要步骤时，先给结论再列出步骤。") {
		t.Fatalf("user-specific rule is missing:\n%s", systemPrompt)
	}
	userSection := strings.Index(systemPrompt, "## User rules (higher priority)")
	userRule := strings.Index(systemPrompt, "请用中文回答。")
	boundary := strings.Index(systemPrompt, "## Visitor boundary (non-negotiable)")
	if userSection < 0 || userRule <= userSection || boundary <= userRule {
		t.Fatalf("user rules are not ordered between defaults and the visitor boundary:\n%s", systemPrompt)
	}
	if len(storedDigest) != 64 {
		t.Fatalf("stored user prompt digest = %q", storedDigest)
	}
}

func TestDefinitionForRunAttachesExploreOnlyWhenProjectDirectoryExists(t *testing.T) {
	bundle := loadPortalPromptBundle(t)
	now := time.Date(2026, 12, 29, 8, 30, 0, 0, time.UTC)
	_, run := buildPortalRunSnapshot(t, bundle, "Router 在哪定义？", []string{"/projects/flanker", "/projects/secondary"}, now)
	definition, err := DefinitionForRun(run, bundle)
	if err != nil {
		t.Fatalf("DefinitionForRun() error = %v", err)
	}
	if len(definition.ResourceRoots) != 1 || definition.ResourceRoots[0] != "/projects/flanker" {
		t.Fatalf("resource roots = %v, want the first knowledge dir", definition.ResourceRoots)
	}
	if len(definition.ToolAllowlist) != 1 || definition.ToolAllowlist[0] != "explore" {
		t.Fatalf("tool allowlist = %v, want explore", definition.ToolAllowlist)
	}
	if !strings.Contains(definition.SystemPrompt, "`explore`") ||
		!strings.Contains(definition.SystemPrompt, "path:line") {
		t.Fatalf("system prompt is missing project directory guidance:\n%s", definition.SystemPrompt)
	}
}

func TestPromptTemplateOmitsEmptyOptionalSections(t *testing.T) {
	bundle := loadPortalPromptBundle(t)
	rendered, _, err := composePortalSystemPrompt(bundle.SystemPrompt, portalPromptInput{
		PortalName: "资料助手",
		Now:        time.Date(2026, 12, 29, 8, 30, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("composePortalSystemPrompt() error = %v", err)
	}
	if strings.Contains(rendered, "Portal purpose:") || strings.Contains(rendered, "User rules (higher priority)") {
		t.Fatalf("optional section unexpectedly rendered:\n%s", rendered)
	}
	if !strings.Contains(rendered, "资料助手") || !strings.Contains(rendered, "## Default behavior") {
		t.Fatalf("built-in defaults are missing:\n%s", rendered)
	}
}

func TestDefinitionForRunRejectsTamperedSystemPrompt(t *testing.T) {
	bundle := loadPortalPromptBundle(t)
	_, run := buildPortalRunSnapshot(t, bundle, "", nil, time.Date(2026, 12, 29, 8, 30, 0, 0, time.UTC))
	var snapshot RunSnapshot
	if err := json.Unmarshal(run.Input, &snapshot); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	snapshot.SystemPrompt += "\ntampered"
	encoded, err := encodeRunSnapshot(snapshot)
	if err != nil {
		t.Fatalf("encode snapshot: %v", err)
	}
	run.Input = encoded
	if _, err := DefinitionForRun(run, bundle); err == nil {
		t.Fatal("tampered system prompt unexpectedly passed digest validation")
	}
}
