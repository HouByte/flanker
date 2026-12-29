package capability

// Scope identifies a capability authorization boundary checked by the gateway.
type Scope string

const (
	// ScopeSystemRead permits reading system-level streams and metadata.
	ScopeSystemRead Scope = "system.read"
	// ScopeTodoRead permits reading Todos and Todo links.
	ScopeTodoRead Scope = "todo.read"
	// ScopeTodoWrite permits creating and mutating Todos and their links.
	ScopeTodoWrite Scope = "todo.write"
	// ScopeTodoComplete permits completing and reopening Todos.
	ScopeTodoComplete Scope = "todo.complete"
	// ScopeTagRead permits reading and searching tags.
	ScopeTagRead Scope = "tag.read"
	// ScopeTagWrite permits creating and mutating tags.
	ScopeTagWrite Scope = "tag.write"
	// ScopeModelRead permits reading model connections, bindings, and slot assignments.
	ScopeModelRead Scope = "model.read"
	// ScopeModelWrite permits creating and mutating model connections, bindings, and slots.
	ScopeModelWrite Scope = "model.write"
	// ScopeAgentRead permits reading agent runs and their results.
	ScopeAgentRead Scope = "agent.read"
	// ScopeAgentRun permits submitting agent runs.
	ScopeAgentRun Scope = "agent.run"
	// ScopePortalRead permits reading Portal publications and visitor-owned sessions.
	ScopePortalRead Scope = "portal.read"
	// ScopePortalWrite permits managing Portal publications and submitting visitor messages.
	ScopePortalWrite Scope = "portal.write"
)

// AllScopes returns every scope defined for the first release.
func AllScopes() []Scope {
	return []Scope{
		ScopeSystemRead,
		ScopeTodoRead,
		ScopeTodoWrite,
		ScopeTodoComplete,
		ScopeTagRead,
		ScopeTagWrite,
		ScopeModelRead,
		ScopeModelWrite,
		ScopeAgentRead,
		ScopeAgentRun,
		ScopePortalRead,
		ScopePortalWrite,
	}
}

// Valid reports whether s is a defined scope.
func (s Scope) Valid() bool {
	switch s {
	case ScopeSystemRead, ScopeTodoRead, ScopeTodoWrite, ScopeTodoComplete, ScopeTagRead, ScopeTagWrite,
		ScopeModelRead, ScopeModelWrite, ScopeAgentRead, ScopeAgentRun, ScopePortalRead, ScopePortalWrite:
		return true
	default:
		return false
	}
}
