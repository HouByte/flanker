package gateway

import (
	"context"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
)

// OwnerScopeResolver grants all first-release workspace scopes to active workspace owners.
type OwnerScopeResolver struct{}

// Scopes returns all scopes for an active owner and no scopes for other members.
func (OwnerScopeResolver) Scopes(ctx context.Context, principal identity.Principal) ([]capability.Scope, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := principal.Validate(); err != nil {
		return nil, err
	}
	if principal.Membership.Role != identity.RoleOwner {
		return []capability.Scope{}, nil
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
