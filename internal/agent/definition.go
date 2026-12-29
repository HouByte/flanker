package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Definition kinds.
const (
	// KindBuiltin marks definitions shipped with the binary.
	KindBuiltin = "builtin"
	// KindCustom marks definitions owned by the local instance.
	KindCustom = "custom"
)

// Message roles used by agent input mappers.
const (
	// RoleUser marks a message supplied to the model as user input.
	RoleUser = "user"
	// RoleAssistant marks a message supplied to the model as assistant input.
	RoleAssistant = "assistant"
)

// Message is one transport-neutral message of an agent input.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Validator checks a structured agent output against domain invariants.
// A validator failure is reported back to the model so the same run can fix
// the result before the iteration budget is exhausted.
type Validator func(ctx context.Context, output json.RawMessage) error

// InputMapper turns a stored run input into the messages sent to the model.
type InputMapper func(ctx context.Context, input json.RawMessage) ([]Message, error)

// TextOutputBuilder turns the final assistant text into structured output. It
// is consulted when the model ends its turn without calling submit_result.
type TextOutputBuilder func(ctx context.Context, text string) (json.RawMessage, error)

// ModelPolicy selects the model of one agent definition.
type ModelPolicy struct {
	// Slot names a model slot, for example quick.
	Slot string
	// BindingID pins one verified model binding.
	BindingID *platform.ID
	// ReasoningEffort optionally selects low, medium, or high reasoning.
	ReasoningEffort string
}

// Definition is the immutable, executable description of one agent version.
type Definition struct {
	Key             string
	Version         int
	Kind            string
	Description     string
	SystemPrompt    string
	OutputSchema    json.RawMessage
	PromptDigest    string
	ModelPolicy     ModelPolicy
	ToolAllowlist   []string
	ResourceRoots   []string
	MaxIterations   int
	Timeout         time.Duration
	InputMapper     InputMapper
	FinalTextOutput TextOutputBuilder
	Validators      []Validator
}

// Validate checks the invariants required before a definition is registered.
func (d Definition) Validate() error {
	if strings.TrimSpace(d.Key) == "" {
		return errors.New("agent definition key is required")
	}
	if d.Version <= 0 {
		return errors.New("agent definition version must be positive")
	}
	if d.Kind != KindBuiltin && d.Kind != KindCustom {
		return errors.New("agent definition kind is not supported")
	}
	if strings.TrimSpace(d.SystemPrompt) == "" {
		return errors.New("agent definition requires a system prompt")
	}
	if strings.TrimSpace(d.PromptDigest) == "" {
		return errors.New("agent definition requires a prompt digest")
	}
	if len(d.OutputSchema) > 0 && !json.Valid(d.OutputSchema) {
		return errors.New("agent definition output schema must be valid JSON")
	}
	if d.MaxIterations < 0 {
		return errors.New("agent definition max iterations cannot be negative")
	}
	if d.Timeout < 0 {
		return errors.New("agent definition timeout cannot be negative")
	}
	if d.ModelPolicy.Slot == "" && d.ModelPolicy.BindingID == nil {
		return errors.New("agent definition requires a model slot or a model binding")
	}
	return nil
}

// Clone returns an independent copy of d.
func (d Definition) Clone() Definition {
	copied := d
	copied.OutputSchema = append(json.RawMessage(nil), d.OutputSchema...)
	copied.ToolAllowlist = append([]string(nil), d.ToolAllowlist...)
	copied.ResourceRoots = append([]string(nil), d.ResourceRoots...)
	copied.Validators = append([]Validator(nil), d.Validators...)
	if d.ModelPolicy.BindingID != nil {
		binding := *d.ModelPolicy.BindingID
		copied.ModelPolicy.BindingID = &binding
	}
	return copied
}

// Registry is an immutable lookup of agent definitions.
type Registry struct {
	definitions map[string]Definition
	keys        []string
}

// NewRegistry validates definitions and creates an immutable registry.
func NewRegistry(definitions ...Definition) (*Registry, error) {
	registry := &Registry{definitions: make(map[string]Definition, len(definitions))}
	for _, definition := range definitions {
		if err := definition.Validate(); err != nil {
			return nil, fmt.Errorf("agent definition %s: %w", definition.Key, err)
		}
		if _, exists := registry.definitions[definition.Key]; exists {
			return nil, fmt.Errorf("duplicate agent definition %s", definition.Key)
		}
		registry.definitions[definition.Key] = definition.Clone()
		registry.keys = append(registry.keys, definition.Key)
	}
	return registry, nil
}

// Get returns a copy of the named definition.
func (r *Registry) Get(key string) (Definition, bool) {
	if r == nil {
		return Definition{}, false
	}
	definition, ok := r.definitions[key]
	if !ok {
		return Definition{}, false
	}
	return definition.Clone(), true
}

// Keys returns every registered agent key in lexical order.
func (r *Registry) Keys() []string {
	if r == nil {
		return nil
	}
	keys := append([]string(nil), r.keys...)
	sort.Strings(keys)
	return keys
}
