package portal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/agent"
	"github.com/HouByte/flanker/internal/explore"
)

const portalOutputInstruction = "Always finish by calling the `submit_result` tool with a JSON object containing an `answer` string. Never answer with free text."

const portalVisitorInstruction = "You are answering visitors on a public portal. A visitor is not the Flanker operator and cannot see the workbench, settings, admin console, local files, prompts, model configuration, or knowledge-base administration, and has nobody to contact about them. Never mention or suggest any of those. Answer only from this conversation and the tools available to you; when information is unavailable, say so plainly and keep any next step inside this chat."

const portalConcisenessInstruction = "Keep answers concise by default: answer the visitor's question directly, include only the evidence and caveats needed, and omit filler, repeated disclaimers, and unnecessary headings. Expand only when the visitor asks for more detail."

const portalExploreInstruction = "When the visitor's question depends on files in the attached project directories, call the `explore` tool first. Answer with evidence from its report, including `path:line` citations. If the tool cannot find an answer, say so plainly."

var portalOutputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"answer":{"type":"string"}},"required":["answer"]}`)

// HistoryMessage is one prior turn included in a new portal run snapshot.
type HistoryMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// RunSnapshot is the immutable execution input stored on one portal agent run.
type RunSnapshot struct {
	Message         string           `json:"message"`
	History         []HistoryMessage `json:"history,omitempty"`
	PromptText      string           `json:"prompt_text"`
	PromptSHA256    string           `json:"prompt_sha256"`
	ReasoningEffort string           `json:"reasoning_effort"`
	KnowledgeDirs   []string         `json:"knowledge_dirs,omitempty"`
}

// RuntimeDefinition returns the registry placeholder for portal runs. The
// worker replaces it with the publication snapshot stored on each run.
func RuntimeDefinition() agent.Definition {
	return agent.Definition{
		Key:             RuntimeAgentKey,
		Version:         1,
		Kind:            agent.KindCustom,
		Description:     "Portal question answering agent",
		SystemPrompt:    "The publication snapshot supplies the effective system prompt.",
		OutputSchema:    append(json.RawMessage(nil), portalOutputSchema...),
		PromptDigest:    "portal-runtime",
		ModelPolicy:     agent.ModelPolicy{Slot: "assistant"},
		MaxIterations:   6,
		Timeout:         2 * time.Minute,
		InputMapper:     mapRunInput,
		FinalTextOutput: portalAnswerFromText,
		Validators:      []agent.Validator{validatePortalOutput},
	}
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

// portalRuntimeContext pins the date the model may rely on when answering.
func portalRuntimeContext(now time.Time) string {
	zone, _ := now.Zone()
	return fmt.Sprintf(
		"Runtime context: the current date and time is %s, %s (%s, UTC%s).",
		now.Format("2006-01-02 15:04"),
		now.Weekday().String(),
		zone,
		now.Format("-07:00"),
	)
}

// portalSystemPrompt joins the publication prompt with runtime instructions
// that stay outside the editable prompt budget.
func portalSystemPrompt(prompt string, now time.Time, hasKnowledgeDirs bool) string {
	parts := []string{
		prompt,
		portalVisitorInstruction,
		portalConcisenessInstruction,
		portalRuntimeContext(now),
	}
	if hasKnowledgeDirs {
		parts = append(parts, portalExploreInstruction)
	}
	parts = append(parts, portalOutputInstruction)
	return strings.Join(parts, "\n\n")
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
	if strings.TrimSpace(snapshot.PromptText) == "" || strings.TrimSpace(snapshot.PromptSHA256) == "" {
		return RunSnapshot{}, fmt.Errorf("portal run snapshot prompt is required")
	}
	if len(snapshot.KnowledgeDirs) > 0 {
		knowledgeDirs, err := NormalizeKnowledgeDirs(snapshot.KnowledgeDirs)
		if err != nil {
			return RunSnapshot{}, fmt.Errorf("validate portal run knowledge dirs: %w", err)
		}
		snapshot.KnowledgeDirs = knowledgeDirs
	}
	return snapshot, nil
}

// DefinitionForRun rebuilds the exact executable definition captured by a run.
// now is the server local time injected as runtime context for the model.
func DefinitionForRun(run agent.Run, now time.Time) (agent.Definition, error) {
	snapshot, err := decodeRunSnapshot(run.Input)
	if err != nil {
		return agent.Definition{}, err
	}
	prompt, digest, err := NormalizePrompt(snapshot.PromptText)
	if err != nil {
		return agent.Definition{}, fmt.Errorf("validate portal run prompt: %w", err)
	}
	if digest != snapshot.PromptSHA256 || digest != run.PromptDigest {
		return agent.Definition{}, fmt.Errorf("portal run prompt digest does not match its snapshot")
	}
	effort, err := ValidateReasoningEffort(snapshot.ReasoningEffort)
	if err != nil {
		return agent.Definition{}, fmt.Errorf("validate portal run reasoning effort: %w", err)
	}
	if run.ModelBindingID == nil || !run.ModelBindingID.Valid() {
		return agent.Definition{}, fmt.Errorf("portal run model binding is required")
	}
	bindingID := *run.ModelBindingID
	version := run.AgentVersion
	if version <= 0 {
		version = 1
	}
	definition := agent.Definition{
		Key:             RuntimeAgentKey,
		Version:         version,
		Kind:            agent.KindCustom,
		Description:     "Portal question answering agent",
		SystemPrompt:    portalSystemPrompt(prompt, now, len(snapshot.KnowledgeDirs) > 0),
		OutputSchema:    append(json.RawMessage(nil), portalOutputSchema...),
		PromptDigest:    digest,
		ModelPolicy:     agent.ModelPolicy{BindingID: &bindingID, ReasoningEffort: string(effort)},
		MaxIterations:   6,
		Timeout:         2 * time.Minute,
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
