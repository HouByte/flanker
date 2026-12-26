// Package model owns the local model connection, binding, and slot state.
//
// This package never contacts a provider. Connections, bindings, and usage
// slots are local records only; reachability and credential checks belong to
// the later integration phase.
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
)

// SlotKeys returns every usage slot in display order.
func SlotKeys() []SlotKey {
	return []SlotKey{SlotAssistant, SlotQuick, SlotComplex}
}

// Valid reports whether s is a supported usage slot.
func (s SlotKey) Valid() bool {
	switch s {
	case SlotAssistant, SlotQuick, SlotComplex:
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
	default:
		return string(s)
	}
}

// FollowsAssistant reports whether the slot falls back to the assistant slot.
func (s SlotKey) FollowsAssistant() bool {
	return s == SlotQuick || s == SlotComplex
}

// VerifyStatus records whether a connection or binding was checked upstream.
type VerifyStatus string

const (
	// VerifyStatusUnverified means the record was never validated against a provider.
	VerifyStatusUnverified VerifyStatus = "unverified"
)

// Valid reports whether s is a supported verification status.
func (s VerifyStatus) Valid() bool {
	return s == VerifyStatusUnverified
}

// Connection is one configured provider connection.
type Connection struct {
	ID            platform.ID
	WorkspaceID   platform.ID
	ProviderKey   string
	VariantKey    string
	Name          string
	NameKey       string
	NameLocked    bool
	EndpointURL   string
	CredentialRef *string
	Enabled       bool
	VerifyStatus  VerifyStatus
	Revision      platform.Revision
	CreatedAt     time.Time
	UpdatedAt     time.Time
	DeletedAt     *time.Time
}

// Binding is one model selected under a connection.
type Binding struct {
	ID                platform.ID
	WorkspaceID       platform.ID
	ConnectionID      platform.ID
	RemoteModelID     string
	DisplayName       string
	Alias             *string
	NativeFormats     []string
	RecommendedFormat *string
	UpstreamFormat    *string
	ResolvedBaseURL   *string
	Capabilities      []string
	VerifyStatus      VerifyStatus
	Revision          platform.Revision
	CreatedAt         time.Time
	UpdatedAt         time.Time
	DeletedAt         *time.Time
}

// SlotAssignment records the model bound to one usage slot.
type SlotAssignment struct {
	WorkspaceID    platform.ID
	SlotKey        SlotKey
	ConnectionID   *platform.ID
	ModelBindingID *platform.ID
	Revision       platform.Revision
	UpdatedAt      time.Time
}

// Settings is the complete local model configuration of one workspace.
type Settings struct {
	Connections []Connection
	Bindings    []Binding
	Slots       []SlotAssignment
}

// ResolvedSlot reports the effective binding of one usage slot.
//
// A quick or complex slot without its own assignment follows the assistant slot.
func (s Settings) ResolvedSlot(key SlotKey) (SlotAssignment, bool) {
	for _, slot := range s.Slots {
		if slot.SlotKey == key {
			return slot, true
		}
	}
	return SlotAssignment{}, false
}

// EffectiveSlot returns the binding that a usage slot actually resolves to.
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
			WorkspaceID:    assistant.WorkspaceID,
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

// FindBinding returns one active model binding of the workspace.
func (s Settings) FindBinding(id platform.ID) (Binding, bool) {
	for _, binding := range s.Bindings {
		if binding.ID == id {
			return binding, true
		}
	}
	return Binding{}, false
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
