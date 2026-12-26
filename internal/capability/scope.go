package capability

// Scope identifies a workspace capability boundary checked by the gateway.
type Scope string

const (
	// ScopeWorkspaceRead permits reading workspace-level streams and metadata.
	ScopeWorkspaceRead Scope = "workspace.read"
	// ScopeTodoRead permits reading Todos and Todo links.
	ScopeTodoRead Scope = "workspace.todo.read"
	// ScopeTodoWrite permits creating and mutating Todos and their links.
	ScopeTodoWrite Scope = "workspace.todo.write"
	// ScopeTodoComplete permits completing and reopening Todos.
	ScopeTodoComplete Scope = "workspace.todo.complete"
	// ScopeTagRead permits reading and searching tags.
	ScopeTagRead Scope = "workspace.tag.read"
	// ScopeTagWrite permits creating and mutating tags.
	ScopeTagWrite Scope = "workspace.tag.write"
	// ScopeModelRead permits reading model connections, bindings, and slot assignments.
	ScopeModelRead Scope = "workspace.model.read"
	// ScopeModelWrite permits creating and mutating model connections, bindings, and slots.
	ScopeModelWrite Scope = "workspace.model.write"
)

// AllScopes returns every workspace scope defined for the first release.
func AllScopes() []Scope {
	return []Scope{
		ScopeWorkspaceRead,
		ScopeTodoRead,
		ScopeTodoWrite,
		ScopeTodoComplete,
		ScopeTagRead,
		ScopeTagWrite,
		ScopeModelRead,
		ScopeModelWrite,
	}
}

// Valid reports whether s is a defined workspace scope.
func (s Scope) Valid() bool {
	switch s {
	case ScopeWorkspaceRead, ScopeTodoRead, ScopeTodoWrite, ScopeTodoComplete, ScopeTagRead, ScopeTagWrite,
		ScopeModelRead, ScopeModelWrite:
		return true
	default:
		return false
	}
}
