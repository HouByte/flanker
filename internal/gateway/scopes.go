package gateway

import (
	"context"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
)

// LocalScopeResolver grants all scopes to the validated local user.
type LocalScopeResolver struct{}

// Scopes returns all scopes for the active local user.
func (LocalScopeResolver) Scopes(ctx context.Context, principal identity.Principal) ([]capability.Scope, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := principal.Validate(); err != nil {
		return nil, err
	}
	return capability.AllScopes(), nil
}

// StaticScopeResolver is a test and adapter helper that returns a fixed scope set.
type StaticScopeResolver struct {
	ScopesFor func(identity.Principal) []capability.Scope
}

// Scopes returns the configured scope list after checking context cancellation.
func (r StaticScopeResolver) Scopes(ctx context.Context, principal identity.Principal) ([]capability.Scope, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if r.ScopesFor == nil {
		return []capability.Scope{}, nil
	}
	return append([]capability.Scope(nil), r.ScopesFor(principal)...), nil
}
