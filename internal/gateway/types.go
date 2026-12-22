package gateway

import (
	"context"
	"encoding/json"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

// Outcome records the terminal audit outcome of one gateway invocation.
type Outcome string

const (
	// OutcomeAllowed means the invocation passed authorization and completed, including idempotent replays.
	OutcomeAllowed Outcome = "allowed"
	// OutcomeDenied means an identity, workspace, scope, actor, or approval check rejected the invocation.
	OutcomeDenied Outcome = "denied"
	// OutcomeFailed means the invocation was accepted but failed validation or execution.
	OutcomeFailed Outcome = "failed"
)

// Valid reports whether o is a supported audit outcome.
func (o Outcome) Valid() bool {
	return o == OutcomeAllowed || o == OutcomeDenied || o == OutcomeFailed
}

// Request is the transport-neutral capability invocation envelope.
type Request struct {
	RequestID      string          `json:"request_id,omitempty"`
	WorkspaceID    string          `json:"workspace_id,omitempty"`
	Capability     string          `json:"capability"`
	Input          json.RawMessage `json:"input,omitempty"`
	IdempotencyKey string          `json:"idempotency_key,omitempty"`
}

// FieldError carries one stable field-level failure.
type FieldError struct {
	Field   string `json:"field"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Error is the stable machine-readable error returned by the gateway.
type Error struct {
	Code            string             `json:"code"`
	Message         string             `json:"message"`
	Field           string             `json:"field,omitempty"`
	CurrentRevision *platform.Revision `json:"current_revision,omitempty"`
	Errors          []FieldError       `json:"errors,omitempty"`
	Retryable       bool               `json:"retryable,omitempty"`
}

// Error implements the Go error contract.
func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

// Envelope is returned by every invocation, including invalid requests and failures.
type Envelope struct {
	RequestID string          `json:"request_id"`
	Data      json.RawMessage `json:"data,omitempty"`
	Error     *Error          `json:"error,omitempty"`
}

// IdempotencyKey identifies one stored idempotency record without exposing the raw key.
type IdempotencyKey struct {
	WorkspaceID   platform.ID
	PrincipalHash string
	Capability    string
	KeyHash       string
}

// IdempotencyRecord is the persisted result for one idempotency key.
type IdempotencyRecord struct {
	IdempotencyKey
	RequestHash string
	ResultJSON  json.RawMessage
	CreatedAtMs int64
	UpdatedAtMs int64
	ExpiresAtMs int64
}

// AuditEntry is the metadata persisted for every invocation outcome.
type AuditEntry struct {
	ID          platform.ID
	WorkspaceID *platform.ID
	RequestID   string
	Capability  string
	TargetType  string
	TargetID    string
	ActorType   string
	ActorID     string
	Outcome     Outcome
	ErrorCode   string
	Replayed    bool
	DurationMS  int64
	CreatedAt   time.Time
}

// Store supplies transactional coordination, idempotency results, and audit persistence.
type Store interface {
	WithinTx(ctx context.Context, fn func(context.Context) error) error
	FindIdempotency(ctx context.Context, key IdempotencyKey) (IdempotencyRecord, bool, error)
	SaveIdempotency(ctx context.Context, record IdempotencyRecord) error
	DeleteIdempotency(ctx context.Context, key IdempotencyKey) error
	DeleteExpiredIdempotency(ctx context.Context, now time.Time) (int64, error)
	RecordAudit(ctx context.Context, entry AuditEntry) error
}

// ScopeResolver derives the effective workspace scopes for an authenticated principal.
type ScopeResolver interface {
	Scopes(ctx context.Context, principal identity.Principal) ([]capability.Scope, error)
}
