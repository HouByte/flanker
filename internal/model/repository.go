package model

import (
	"context"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Repository is the persistence contract for model configuration and verification state.
type Repository interface {
	ListConnections(ctx context.Context, workspaceID platform.ID) ([]Connection, error)
	GetConnection(ctx context.Context, workspaceID, connectionID platform.ID) (Connection, error)
	CreateConnection(ctx context.Context, params CreateConnectionParams) (Connection, error)
	UpdateConnection(ctx context.Context, params UpdateConnectionParams) (Connection, error)
	DeleteConnection(ctx context.Context, params DeleteConnectionParams) error
	ListBindings(ctx context.Context, workspaceID platform.ID) ([]Binding, error)
	GetBinding(ctx context.Context, workspaceID, bindingID platform.ID) (Binding, error)
	ReplaceBindings(ctx context.Context, params ReplaceBindingsParams) ([]Binding, error)
	ListSlots(ctx context.Context, workspaceID platform.ID) ([]SlotAssignment, error)
	SetSlot(ctx context.Context, params SetSlotParams) (SlotAssignment, error)
	UpdateVerificationState(ctx context.Context, params UpdateVerificationStateParams) (Connection, Binding, error)
	CompleteVerification(ctx context.Context, params CompleteVerificationParams) (VerificationRun, error)
	ListVerificationRuns(ctx context.Context, workspaceID platform.ID) ([]VerificationRun, error)
	SaveProviderCatalogCache(ctx context.Context, params SaveProviderCatalogCacheParams) (ProviderCatalogCache, error)
	ListProviderCatalogCaches(ctx context.Context, workspaceID platform.ID) ([]ProviderCatalogCache, error)
	RecordUsage(ctx context.Context, usage ModelUsage) (ModelUsage, error)
	ReferencedBindings(ctx context.Context, workspaceID platform.ID) (map[platform.ID][]Reference, error)
}

// CreateConnectionParams persists one new provider connection.
type CreateConnectionParams struct {
	Connection Connection
}

// UpdateConnectionParams persists one connection revision with optimistic locking.
type UpdateConnectionParams struct {
	WorkspaceID              platform.ID
	ConnectionID             platform.ID
	ExpectedRevision         platform.Revision
	Connection               Connection
	ResetBindingVerification bool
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

// UpdateVerificationStateParams persists a transient verifying state.
type UpdateVerificationStateParams struct {
	WorkspaceID                platform.ID
	ConnectionID               platform.ID
	BindingID                  platform.ID
	ExpectedConnectionRevision platform.Revision
	ExpectedBindingRevision    platform.Revision
	Connection                 Connection
	Binding                    Binding
}

// CompleteVerificationParams stores final statuses and appends one verification run.
type CompleteVerificationParams struct {
	WorkspaceID                platform.ID
	ConnectionID               platform.ID
	BindingID                  platform.ID
	ExpectedConnectionRevision platform.Revision
	ExpectedBindingRevision    platform.Revision
	Connection                 Connection
	Binding                    Binding
	Run                        VerificationRun
}

// SaveProviderCatalogCacheParams upserts one provider catalog snapshot.
type SaveProviderCatalogCacheParams struct {
	Cache ProviderCatalogCache
}

// RecordUsageParams persists one token usage observation.
type RecordUsageParams struct {
	Usage ModelUsage
}
