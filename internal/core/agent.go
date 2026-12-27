package core

import (
	"context"
	"errors"

	"github.com/HouByte/flanker/internal/identity"
)

// localPrincipalResolver returns the bootstrapped local principal for the runs
// it started. Runs of other actors are rejected instead of being executed with
// the permissions of the local owner.
type localPrincipalResolver struct {
	principal identity.Principal
}

// Principal returns the local principal when it started the run.
func (r localPrincipalResolver) Principal(
	_ context.Context,
	initiator identity.Actor,
) (identity.Principal, error) {
	if r.principal.Actor.Type != initiator.Type || r.principal.Actor.ID != initiator.ID {
		return identity.Principal{}, errors.New("run initiator is not the local principal")
	}
	return r.principal, nil
}
