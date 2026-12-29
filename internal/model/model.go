// Package model owns the local model connection, binding, verification, and slot state.
//
// This package stores configuration and delegates upstream access to injected
// provider services. It never embeds Eino types in transport or storage models.
package model

import (
	"strings"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// SlotKey identifies one model usage slot.
type SlotKey string

const (
	// SlotAssistant is the default assistant slot.
	SlotAssistant SlotKey = "assistant"
	// SlotQuick is the slot for short background tasks.
	SlotQuick SlotKey = "quick"
	// SlotComplex is the slot for long reasoning tasks.
	SlotComplex SlotKey = "complex"
	// SlotTranslation is the slot for the built-in translation agent.
	SlotTranslation SlotKey = "translation"
)

// SlotKeys returns every usage slot in display order.
func SlotKeys() []SlotKey {
	return []SlotKey{SlotAssistant, SlotQuick, SlotComplex, SlotTranslation}
}

// Valid reports whether s is a supported usage slot.
func (s SlotKey) Valid() bool {
	switch s {
	case SlotAssistant, SlotQuick, SlotComplex, SlotTranslation:
		return true
	default:
		return false
	}
}

// Label returns the localized display name of the slot.
func (s SlotKey) Label() string {
	switch s {
	case SlotAssistant:
		return "默认助手"
	case SlotQuick:
		return "快速任务"
	case SlotComplex:
		return "复杂任务"
	case SlotTranslation:
		return "翻译"
	default:
		return string(s)
	}
}

// FollowsAssistant reports whether the slot falls back to the assistant slot.
func (s SlotKey) FollowsAssistant() bool {
	return s == SlotQuick || s == SlotComplex || s == SlotTranslation
}

// ReasoningEffort controls how much model-side reasoning a caller requests.
type ReasoningEffort string

const (
	// ReasoningEffortLow requests shallow model reasoning.
	ReasoningEffortLow ReasoningEffort = "low"
	// ReasoningEffortMedium requests balanced model reasoning.
	ReasoningEffortMedium ReasoningEffort = "medium"
	// ReasoningEffortHigh requests deeper model reasoning.
	ReasoningEffortHigh ReasoningEffort = "high"
)

// ReasoningEfforts returns every supported reasoning effort in display order.
func ReasoningEfforts() []ReasoningEffort {
	return []ReasoningEffort{ReasoningEffortLow, ReasoningEffortMedium, ReasoningEffortHigh}
}

// Valid reports whether e is a supported reasoning effort.
func (e ReasoningEffort) Valid() bool {
	return e == ReasoningEffortLow || e == ReasoningEffortMedium || e == ReasoningEffortHigh
}

// ParseReasoningEffort parses one non-empty reasoning effort value.
func ParseReasoningEffort(raw string) (ReasoningEffort, error) {
	effort := ReasoningEffort(strings.TrimSpace(strings.ToLower(raw)))
	if !effort.Valid() {
		return "", platform.NewValidation("reasoning_effort", "invalid", "reasoning effort must be low, medium, or high")
	}
	return effort, nil
}

// VerifyStatus records whether a connection or binding was checked upstream.
type VerifyStatus string

const (
	// VerifyStatusUnverified means the record was never validated against a provider.
	VerifyStatusUnverified VerifyStatus = "unverified"
	// VerifyStatusVerifying means an upstream verification is currently running.
	VerifyStatusVerifying VerifyStatus = "verifying"
	// VerifyStatusVerified means connectivity, streaming, and tool calling passed.
	VerifyStatusVerified VerifyStatus = "verified"
	// VerifyStatusFailed means the provider rejected or failed a verification request.
	VerifyStatusFailed VerifyStatus = "failed"
	// VerifyStatusUnreachable means the endpoint could not be reached.
	VerifyStatusUnreachable VerifyStatus = "unreachable"
	// VerifyStatusUnauthorized means the credential was missing, rejected, or forbidden.
	VerifyStatusUnauthorized VerifyStatus = "unauthorized"
	// VerifyStatusUnsupported means the selected protocol or capability is unsupported.
	VerifyStatusUnsupported VerifyStatus = "unsupported"
)

// Valid reports whether s is a supported verification status.
func (s VerifyStatus) Valid() bool {
	switch s {
	case VerifyStatusUnverified, VerifyStatusVerifying, VerifyStatusVerified, VerifyStatusFailed,
		VerifyStatusUnreachable, VerifyStatusUnauthorized, VerifyStatusUnsupported:
		return true
	default:
		return false
	}
}

// AuthType selects the credential transport used for a provider connection.
type AuthType string

const (
	// AuthTypeAuto derives authentication from the binding's upstream format.
	AuthTypeAuto AuthType = "auto"
	// AuthTypeBearer sends the credential as an Authorization Bearer token.
	AuthTypeBearer AuthType = "bearer"
	// AuthTypeXAPIKey sends the credential in x-api-key.
	AuthTypeXAPIKey AuthType = "x-api-key"
	// AuthTypeAPIKey sends the credential in the provider's native API-key mechanism.
	AuthTypeAPIKey AuthType = "api-key"
	// AuthTypeNone sends no credential.
	AuthTypeNone AuthType = "none"
)

// Valid reports whether a is a supported authentication type.
func (a AuthType) Valid() bool {
	switch a {
	case AuthTypeAuto, AuthTypeBearer, AuthTypeXAPIKey, AuthTypeAPIKey, AuthTypeNone:
		return true
	default:
		return false
	}
}

// Connection is one configured provider connection.
type Connection struct {
	ID             platform.ID
	ProviderKey    string
	VariantKey     string
	Name           string
	NameKey        string
	NameLocked     bool
	EndpointURL    string
	CredentialRef  *string
	AuthType       AuthType
	ExtraHeaders   map[string]string
	Enabled        bool
	VerifyStatus   VerifyStatus
	LastVerifiedAt *time.Time
	LastErrorCode  *string
	Revision       platform.Revision
	CreatedAt      time.Time
	UpdatedAt      time.Time
	DeletedAt      *time.Time
}

// Binding is one model selected under a connection.
type Binding struct {
	ID                platform.ID
	ConnectionID      platform.ID
	RemoteModelID     string
	DisplayName       string
	Alias             *string
	NativeFormats     []string
	RecommendedFormat *string
	UpstreamFormat    *string
	ResolvedBaseURL   *string
	Capabilities      []string
	SupportsTools     bool
	SupportsStream    bool
	SupportsVision    bool
	ContextWindow     int
	MaxOutputTokens   int
	VerifyStatus      VerifyStatus
	LastVerifiedAt    *time.Time
	Revision          platform.Revision
	CreatedAt         time.Time
	UpdatedAt         time.Time
	DeletedAt         *time.Time
}

// VerificationCheck records one stage of a binding verification run.
type VerificationCheck struct {
	Stage     string       `json:"stage"`
	Status    VerifyStatus `json:"status"`
	ErrorCode *string      `json:"error_code,omitempty"`
	LatencyMs int64        `json:"latency_ms"`
}

// VerificationResult is the credential-free outcome of runtime adapter checks.
type VerificationResult struct {
	Status          VerifyStatus
	ErrorCode       *string
	LatencyMs       int64
	Checks          []VerificationCheck
	SupportsTools   bool
	SupportsStream  bool
	ResolvedBaseURL string
}

// VerificationRun records one explicit upstream verification attempt.
type VerificationRun struct {
	ID             platform.ID
	ConnectionID   platform.ID
	BindingID      *platform.ID
	UpstreamFormat string
	Status         VerifyStatus
	ErrorCode      *string
	LatencyMs      int64
	Checks         []VerificationCheck
	CheckedAt      time.Time
	Revision       platform.Revision
}

// RemoteModel is one model returned by an upstream catalog endpoint.
type RemoteModel struct {
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	OwnedBy         string   `json:"owned_by,omitempty"`
	Family          string   `json:"family,omitempty"`
	Capabilities    []string `json:"capabilities"`
	Available       bool     `json:"available"`
	SupportsTools   bool     `json:"supports_tools"`
	SupportsStream  bool     `json:"supports_stream"`
	SupportsVision  bool     `json:"supports_vision"`
	ContextWindow   int      `json:"context_window"`
	MaxOutputTokens int      `json:"max_output_tokens"`
}

// ProviderCatalogCache stores the last remote catalog snapshot for one connection.
type ProviderCatalogCache struct {
	ConnectionID platform.ID
	Models       []RemoteModel
	SyncedAt     time.Time
	Revision     platform.Revision
}

// ModelUsage is one token-usage observation captured from Eino ResponseMeta.
type ModelUsage struct {
	ID               platform.ID
	ConnectionID     platform.ID
	BindingID        platform.ID
	AgentRunID       *platform.ID
	PromptTokens     int
	CompletionTokens int
	TotalTokens      int
	RecordedAt       time.Time
	Revision         platform.Revision
}

// Reference describes a domain object that depends on a binding.
type Reference struct {
	Kind string
	ID   string
	Name string
}

// SlotAssignment records the model bound to one usage slot.
type SlotAssignment struct {
	SlotKey        SlotKey
	ConnectionID   *platform.ID
	ModelBindingID *platform.ID
	Revision       platform.Revision
	UpdatedAt      time.Time
}

// Settings is the complete local model configuration for this deployment.
type Settings struct {
	Connections      []Connection
	Bindings         []Binding
	Slots            []SlotAssignment
	VerificationRuns []VerificationRun
	CatalogCaches    []ProviderCatalogCache
}

// ResolvedSlot reports direct assignment of one usage slot without fallback.
func (s Settings) ResolvedSlot(key SlotKey) (SlotAssignment, bool) {
	for _, slot := range s.Slots {
		if slot.SlotKey == key {
			return slot, true
		}
	}
	return SlotAssignment{}, false
}

// EffectiveSlot returns the binding that a usage slot actually resolves to.
//
// A quick, complex, or translation slot without its own assignment follows the assistant slot.
func (s Settings) EffectiveSlot(key SlotKey) (SlotAssignment, bool) {
	slot, ok := s.ResolvedSlot(key)
	if ok && slot.ModelBindingID != nil {
		return slot, true
	}
	if key.FollowsAssistant() {
		assistant, ok := s.ResolvedSlot(SlotAssistant)
		if !ok || assistant.ModelBindingID == nil {
			return SlotAssignment{}, false
		}
		return SlotAssignment{
			SlotKey:        key,
			ConnectionID:   assistant.ConnectionID,
			ModelBindingID: assistant.ModelBindingID,
			Revision:       assistant.Revision,
			UpdatedAt:      assistant.UpdatedAt,
		}, true
	}
	if ok {
		return slot, true
	}
	return SlotAssignment{}, false
}

// FindBinding returns one active model binding.
func (s Settings) FindBinding(id platform.ID) (Binding, bool) {
	for _, binding := range s.Bindings {
		if binding.ID == id {
			return binding, true
		}
	}
	return Binding{}, false
}

// FindConnection returns one active model connection.
func (s Settings) FindConnection(id platform.ID) (Connection, bool) {
	for _, connection := range s.Connections {
		if connection.ID == id {
			return connection, true
		}
	}
	return Connection{}, false
}

// BindingsForConnection returns the model bindings of one connection.
func (s Settings) BindingsForConnection(connectionID platform.ID) []Binding {
	items := make([]Binding, 0, len(s.Bindings))
	for _, binding := range s.Bindings {
		if binding.ConnectionID == connectionID {
			items = append(items, binding)
		}
	}
	return items
}

// NormalizeNameKey returns the comparison key of a connection name.
func NormalizeNameKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}
