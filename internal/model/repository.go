package model

import (
	"context"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

// Repository is the persistence contract for model configuration and verification state.
type Repository interface {
	ListConnections(ctx context.Context) ([]Connection, error)
	GetConnection(ctx context.Context, connectionID platform.ID) (Connection, error)
	CreateConnection(ctx context.Context, params CreateConnectionParams) (Connection, error)
	UpdateConnection(ctx context.Context, params UpdateConnectionParams) (Connection, error)
	DeleteConnection(ctx context.Context, params DeleteConnectionParams) error
	ListBindings(ctx context.Context) ([]Binding, error)
	GetBinding(ctx context.Context, bindingID platform.ID) (Binding, error)
	ReplaceBindings(ctx context.Context, params ReplaceBindingsParams) ([]Binding, error)
	ListSlots(ctx context.Context) ([]SlotAssignment, error)
	SetSlot(ctx context.Context, params SetSlotParams) (SlotAssignment, error)
	UpdateVerificationState(ctx context.Context, params UpdateVerificationStateParams) (Connection, Binding, error)
	CompleteVerification(ctx context.Context, params CompleteVerificationParams) (VerificationRun, error)
	ListVerificationRuns(ctx context.Context) ([]VerificationRun, error)
	SaveProviderCatalogCache(ctx context.Context, params SaveProviderCatalogCacheParams) (ProviderCatalogCache, error)
	ListProviderCatalogCaches(ctx context.Context) ([]ProviderCatalogCache, error)
	RecordUsage(ctx context.Context, usage ModelUsage) (ModelUsage, error)
	ReferencedBindings(ctx context.Context) (map[platform.ID][]Reference, error)
}

// CreateConnectionParams persists one new provider connection.
type CreateConnectionParams struct {
	Connection Connection
}

// UpdateConnectionParams persists one connection revision with optimistic locking.
type UpdateConnectionParams struct {
	ConnectionID             platform.ID
	ExpectedRevision         platform.Revision
	Connection               Connection
	ResetBindingVerification bool
}

// DeleteConnectionParams tombstones one connection and its model bindings.
type DeleteConnectionParams struct {
	ConnectionID     platform.ID
	ExpectedRevision platform.Revision
	Now              time.Time
}

// ReplaceBindingsParams replaces the model bindings of one connection.
type ReplaceBindingsParams struct {
	ConnectionID platform.ID
	Bindings     []Binding
	Now          time.Time
}

// SetSlotParams persists the model bound to one usage slot.
type SetSlotParams struct {
	SlotKey        SlotKey
	ConnectionID   *platform.ID
	ModelBindingID *platform.ID
	Now            time.Time
}

// UpdateVerificationStateParams persists a transient verifying state.
type UpdateVerificationStateParams struct {
	ConnectionID               platform.ID
	BindingID                  platform.ID
	ExpectedConnectionRevision platform.Revision
	ExpectedBindingRevision    platform.Revision
	Connection                 Connection
	Binding                    Binding
}

// CompleteVerificationParams stores final statuses and appends one verification run.
type CompleteVerificationParams struct {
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
