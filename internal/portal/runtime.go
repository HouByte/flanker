package portal

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/agent/prompt"
	"github.com/HouByte/flanker/internal/explore"
)

// HistoryMessage is one prior turn included in a new portal run snapshot.
type HistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// RunSnapshot is the immutable execution input stored on one portal agent run.
type RunSnapshot struct {
	Message               string           `json:"message"`
	History               []HistoryMessage `json:"history,omitempty"`
	UserPrompt            string           `json:"user_prompt"`
	UserPromptSHA256      string           `json:"user_prompt_sha256"`
	SystemPrompt          string           `json:"system_prompt"`
	SystemPromptSHA256    string           `json:"system_prompt_sha256"`
	PromptTemplateVersion int              `json:"prompt_template_version"`
	ReasoningEffort       string           `json:"reasoning_effort"`
	KnowledgeDirs         []string         `json:"knowledge_dirs,omitempty"`
}

// RuntimeDefinition returns the registry placeholder for portal runs. The
// worker replaces it with the publication snapshot stored on each run.
func RuntimeDefinition(bundle prompt.Bundle) (agent.Definition, error) {
	if bundle.AgentKey != RuntimeAgentKey {
		return agent.Definition{}, fmt.Errorf("prompt bundle %s is not the portal agent", bundle.AgentKey)
	}
	if bundle.Version <= 0 {
		return agent.Definition{}, errors.New("portal prompt bundle requires a positive version")
	}
	if strings.TrimSpace(bundle.SystemPrompt) == "" {
		return agent.Definition{}, errors.New("portal prompt bundle requires a system prompt template")
	}
	if len(bundle.OutputSchema) == 0 {
		return agent.Definition{}, errors.New("portal prompt bundle requires an output schema")
	}
	slot := strings.TrimSpace(bundle.Model.Slot)
	if slot == "" {
		slot = "assistant"
	}
	return agent.Definition{
		Key:             RuntimeAgentKey,
		Version:         bundle.Version,
		Kind:            agent.KindCustom,
		Description:     bundle.Description,
		SystemPrompt:    bundle.SystemPrompt,
		OutputSchema:    append(json.RawMessage(nil), bundle.OutputSchema...),
		PromptDigest:    bundle.Digest,
		ModelPolicy:     agent.ModelPolicy{Slot: slot},
		MaxIterations:   bundle.MaxIterations,
		Timeout:         bundle.Timeout,
		InputMapper:     mapRunInput,
		FinalTextOutput: portalAnswerFromText,
		Validators:      []agent.Validator{validatePortalOutput},
	}, nil
}

// portalAnswerFromText adapts a free-text answer into the portal output schema.
func portalAnswerFromText(_ context.Context, text string) (json.RawMessage, error) {
	answer := strings.TrimSpace(text)
	if answer == "" {
		return nil, errors.New("portal answer is empty")
	}
	return json.Marshal(struct {
		Answer string `json:"answer"`
	}{Answer: answer})
}

func decodeRunSnapshot(raw json.RawMessage) (RunSnapshot, error) {
	var snapshot RunSnapshot
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&snapshot); err != nil {
		return RunSnapshot{}, fmt.Errorf("decode portal run snapshot: %w", err)
	}
	if strings.TrimSpace(snapshot.Message) == "" {
		return RunSnapshot{}, fmt.Errorf("portal run snapshot message is required")
	}
	if snapshot.PromptTemplateVersion <= 0 {
		return RunSnapshot{}, fmt.Errorf("portal run snapshot prompt template version is required")
	}
	if strings.TrimSpace(snapshot.SystemPrompt) == "" || strings.TrimSpace(snapshot.SystemPromptSHA256) == "" {
		return RunSnapshot{}, fmt.Errorf("portal run snapshot system prompt is required")
	}
	userPrompt, userDigest, err := NormalizePrompt(snapshot.UserPrompt)
	if err != nil {
		return RunSnapshot{}, fmt.Errorf("validate portal run user prompt: %w", err)
	}
	if userDigest != snapshot.UserPromptSHA256 {
		return RunSnapshot{}, fmt.Errorf("portal run user prompt digest does not match its snapshot")
	}
	snapshot.UserPrompt = userPrompt
	if len(snapshot.KnowledgeDirs) > 0 {
		knowledgeDirs, err := NormalizeKnowledgeDirs(snapshot.KnowledgeDirs)
		if err != nil {
			return RunSnapshot{}, fmt.Errorf("validate portal run knowledge dirs: %w", err)
		}
		snapshot.KnowledgeDirs = knowledgeDirs
	}
	return snapshot, nil
}

// DefinitionForRun rebuilds a portal run definition from its immutable snapshot.
func DefinitionForRun(run agent.Run, bundle prompt.Bundle) (agent.Definition, error) {
	if bundle.AgentKey != RuntimeAgentKey {
		return agent.Definition{}, fmt.Errorf("prompt bundle %s is not the portal agent", bundle.AgentKey)
	}
	snapshot, err := decodeRunSnapshot(run.Input)
	if err != nil {
		return agent.Definition{}, err
	}
	if snapshot.PromptTemplateVersion != bundle.Version || run.AgentVersion != bundle.Version {
		return agent.Definition{}, fmt.Errorf("portal run prompt template version does not match its bundle")
	}
	sum := sha256.Sum256([]byte(snapshot.SystemPrompt))
	systemDigest := hex.EncodeToString(sum[:])
	if systemDigest != snapshot.SystemPromptSHA256 || systemDigest != run.PromptDigest {
		return agent.Definition{}, fmt.Errorf("portal run system prompt digest does not match its snapshot")
	}
	effort, err := ValidateReasoningEffort(snapshot.ReasoningEffort)
	if err != nil {
		return agent.Definition{}, fmt.Errorf("validate portal run reasoning effort: %w", err)
	}
	if run.ModelBindingID == nil || !run.ModelBindingID.Valid() {
		return agent.Definition{}, fmt.Errorf("portal run model binding is required")
	}
	bindingID := *run.ModelBindingID
	definition := agent.Definition{
		Key:             RuntimeAgentKey,
		Version:         bundle.Version,
		Kind:            agent.KindCustom,
		Description:     bundle.Description,
		SystemPrompt:    snapshot.SystemPrompt,
		OutputSchema:    append(json.RawMessage(nil), bundle.OutputSchema...),
		PromptDigest:    systemDigest,
		ModelPolicy:     agent.ModelPolicy{BindingID: &bindingID, ReasoningEffort: string(effort)},
		MaxIterations:   bundle.MaxIterations,
		Timeout:         bundle.Timeout,
		InputMapper:     mapRunInput,
		FinalTextOutput: portalAnswerFromText,
		Validators:      []agent.Validator{validatePortalOutput},
	}
	if len(snapshot.KnowledgeDirs) > 0 {
		definition.ResourceRoots = []string{snapshot.KnowledgeDirs[0]}
		definition.ToolAllowlist = []string{explore.CapabilityExplore}
	}
	return definition, nil
}

func mapRunInput(_ context.Context, raw json.RawMessage) ([]agent.Message, error) {
	snapshot, err := decodeRunSnapshot(raw)
	if err != nil {
		return nil, err
	}
	messages := make([]agent.Message, 0, len(snapshot.History)+1)
	for _, item := range snapshot.History {
		switch item.Role {
		case agent.RoleUser, agent.RoleAssistant:
			if strings.TrimSpace(item.Content) != "" {
				messages = append(messages, agent.Message{Role: item.Role, Content: item.Content})
			}
		}
	}
	messages = append(messages, agent.Message{Role: agent.RoleUser, Content: snapshot.Message})
	return messages, nil
}

func validatePortalOutput(_ context.Context, output json.RawMessage) error {
	var payload struct {
		Answer string `json:"answer"`
	}
	if err := json.Unmarshal(output, &payload); err != nil {
		return fmt.Errorf("portal output must be a JSON object")
	}
	if strings.TrimSpace(payload.Answer) == "" {
		return fmt.Errorf("portal answer must not be empty")
	}
	return nil
}

func answerFromOutput(output json.RawMessage) string {
	var payload struct {
		Answer string `json:"answer"`
	}
	if json.Unmarshal(output, &payload) != nil {
		return ""
	}
	return strings.TrimSpace(payload.Answer)
}

func encodeRunSnapshot(snapshot RunSnapshot) (json.RawMessage, error) {
	encoded, err := json.Marshal(snapshot)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}
