package capability

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/HouByte/flanker/internal/identity"
)

// IdempotencyRequirement describes whether a mutating capability accepts or requires a key.
type IdempotencyRequirement string

const (
	// IdempotencyNone means the capability does not mutate state and does not use idempotency keys.
	IdempotencyNone IdempotencyRequirement = "none"
	// IdempotencyOptional means a mutation accepts an idempotency key but does not require one.
	IdempotencyOptional IdempotencyRequirement = "optional"
	// IdempotencyRequired means a mutation must carry an idempotency key.
	IdempotencyRequired IdempotencyRequirement = "required"
)

// Valid reports whether r is a supported idempotency requirement.
func (r IdempotencyRequirement) Valid() bool {
	return r == IdempotencyNone || r == IdempotencyOptional || r == IdempotencyRequired
}

// Descriptor is the immutable, transport-neutral metadata for one capability.
type Descriptor struct {
	Name             string
	Title            string
	Description      string
	TargetType       string
	InputSchema      json.RawMessage
	OutputSchema     json.RawMessage
	RequiredScope    Scope
	ApprovalRequired bool
	Idempotency      IdempotencyRequirement
	EmittedEvents    []string
	Mutating         bool
	WorkspaceScoped  bool
	AllowedActors    []identity.ActorType
}

// Clone returns an independent copy of d.
func (d Descriptor) Clone() Descriptor {
	return Descriptor{
		Name:             d.Name,
		Title:            d.Title,
		Description:      d.Description,
		TargetType:       d.TargetType,
		InputSchema:      cloneBytes(d.InputSchema),
		OutputSchema:     cloneBytes(d.OutputSchema),
		RequiredScope:    d.RequiredScope,
		ApprovalRequired: d.ApprovalRequired,
		Idempotency:      d.Idempotency,
		EmittedEvents:    append([]string(nil), d.EmittedEvents...),
		Mutating:         d.Mutating,
		WorkspaceScoped:  d.WorkspaceScoped,
		AllowedActors:    append([]identity.ActorType(nil), d.AllowedActors...),
	}
}

// AllowsActor reports whether the descriptor permits the supplied actor type.
func (d Descriptor) AllowsActor(actorType identity.ActorType) bool {
	if len(d.AllowedActors) == 0 {
		return actorType.Valid()
	}
	for _, allowed := range d.AllowedActors {
		if allowed == actorType {
			return true
		}
	}
	return false
}

// Validate checks descriptor invariants before it enters a registry.
func (d Descriptor) Validate() error {
	if !validName(d.Name) {
		return validationError("capability name is invalid")
	}
	if strings.TrimSpace(d.Title) == "" || strings.TrimSpace(d.Description) == "" {
		return validationError("capability title and description are required")
	}
	if !validJSONObject(d.InputSchema) || !validJSONObject(d.OutputSchema) {
		return validationError("capability input and output schemas must be JSON objects")
	}
	if d.RequiredScope != "" && !d.RequiredScope.Valid() {
		return validationError("capability required scope is not supported")
	}
	if !d.Idempotency.Valid() {
		return validationError("capability idempotency requirement is invalid")
	}
	if d.Idempotency != IdempotencyNone && !d.Mutating {
		return validationError("read-only capabilities cannot declare idempotency")
	}
	if d.Idempotency == IdempotencyNone && d.Mutating {
		return validationError("mutating capabilities must support idempotency")
	}
	if d.WorkspaceScoped && d.RequiredScope == "" {
		return validationError("workspace-scoped capabilities require a workspace scope")
	}
	for _, event := range d.EmittedEvents {
		if strings.TrimSpace(event) == "" {
			return validationError("emitted events cannot contain empty names")
		}
	}
	for _, actor := range d.AllowedActors {
		if !actor.Valid() {
			return validationError("allowed actor types must be recognized")
		}
	}
	return nil
}

// Call carries the authenticated invocation context supplied to a capability handler.
type Call struct {
	RequestID string
	Principal identity.Principal
	Scopes    []Scope
	Input     json.RawMessage
}

// HasScope reports whether the call's effective scopes include scope.
func (c Call) HasScope(scope Scope) bool {
	for _, candidate := range c.Scopes {
		if candidate == scope {
			return true
		}
	}
	return false
}

// Handler executes one validated capability invocation.
type Handler func(context.Context, Call) (any, error)

// Definition binds a descriptor to its handler.
type Definition struct {
	Descriptor Descriptor
	Handler    Handler
}

type validationError string

func (e validationError) Error() string { return string(e) }
