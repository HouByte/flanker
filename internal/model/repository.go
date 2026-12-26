package model

import (
	"context"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Repository is the persistence contract for model connections and bindings.
type Repository interface {
	ListConnections(ctx context.Context, workspaceID platform.ID) ([]Connection, error)
	GetConnection(ctx context.Context, workspaceID, connectionID platform.ID) (Connection, error)
	CreateConnection(ctx context.Context, params CreateConnectionParams) (Connection, error)
	UpdateConnection(ctx context.Context, params UpdateConnectionParams) (Connection, error)
	DeleteConnection(ctx context.Context, params DeleteConnectionParams) error
	ListBindings(ctx context.Context, workspaceID platform.ID) ([]Binding, error)
	ReplaceBindings(ctx context.Context, params ReplaceBindingsParams) ([]Binding, error)
	ListSlots(ctx context.Context, workspaceID platform.ID) ([]SlotAssignment, error)
	SetSlot(ctx context.Context, params SetSlotParams) (SlotAssignment, error)
}

// CreateConnectionParams persists one new provider connection.
type CreateConnectionParams struct {
	Connection Connection
}

// UpdateConnectionParams persists one connection revision with optimistic locking.
type UpdateConnectionParams struct {
	WorkspaceID      platform.ID
	ConnectionID     platform.ID
	ExpectedRevision platform.Revision
	Connection       Connection
}

// DeleteConnectionParams tombstones one connection and its model bindings.
type DeleteConnectionParams struct {
	WorkspaceID      platform.ID
	ConnectionID     platform.ID
	ExpectedRevision platform.Revision
	Now              time.Time
}

// ReplaceBindingsParams replaces the model bindings of one connection.
type ReplaceBindingsParams struct {
	WorkspaceID  platform.ID
	ConnectionID platform.ID
	Bindings     []Binding
	Now          time.Time
}

// SetSlotParams persists the model bound to one usage slot.
type SetSlotParams struct {
	WorkspaceID    platform.ID
	SlotKey        SlotKey
	ConnectionID   *platform.ID
	ModelBindingID *platform.ID
	Now            time.Time
}
