package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/gateway"
	"github.com/HouByte/flanker/internal/platform"
)

// GatewayStore persists idempotency results and audit metadata in SQLite.
type GatewayStore struct {
	db *DB
}

// NewGatewayStore creates a gateway persistence adapter over db.
func NewGatewayStore(db *DB) *GatewayStore {
	return &GatewayStore{db: db}
}

// WithinTx runs fn in the shared SQLite write transaction.
func (s *GatewayStore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("gateway_store", "unconfigured", "database is required")
	}
	return s.db.WithinTx(ctx, fn)
}

// FindIdempotency loads one unexpired-aware idempotency record when present.
func (s *GatewayStore) FindIdempotency(ctx context.Context, key gateway.IdempotencyKey) (gateway.IdempotencyRecord, bool, error) {
	if s == nil || s.db == nil {
		return gateway.IdempotencyRecord{}, false, platform.NewValidation("gateway_store", "unconfigured", "database is required")
	}
	if !key.WorkspaceID.Valid() || key.PrincipalHash == "" || key.Capability == "" || key.KeyHash == "" {
		return gateway.IdempotencyRecord{}, false, platform.NewValidation("idempotency", "invalid", "idempotency key fields are required")
	}
	var (
		requestHash string
		resultJSON  string
		createdAt   int64
		updatedAt   int64
		expiresAt   int64
	)
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		return tx.QueryRowContext(
			ctx,
			`SELECT request_hash, result_json, created_at_ms, updated_at_ms, expires_at_ms
			 FROM capability_idempotency
			 WHERE workspace_id = ? AND principal_hash = ? AND capability = ? AND key_hash = ?`,
			key.WorkspaceID.String(),
			key.PrincipalHash,
			key.Capability,
			key.KeyHash,
		).Scan(&requestHash, &resultJSON, &createdAt, &updatedAt, &expiresAt)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return gateway.IdempotencyRecord{}, false, nil
	}
	if err != nil {
		return gateway.IdempotencyRecord{}, false, fault.Wrap(err, "load idempotency record")
	}
	return gateway.IdempotencyRecord{
		IdempotencyKey: key,
		RequestHash:    requestHash,
		ResultJSON:     []byte(resultJSON),
		CreatedAtMs:    createdAt,
		UpdatedAtMs:    updatedAt,
		ExpiresAtMs:    expiresAt,
	}, true, nil
}

// SaveIdempotency inserts or replaces one stored idempotency result.
func (s *GatewayStore) SaveIdempotency(ctx context.Context, record gateway.IdempotencyRecord) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("gateway_store", "unconfigured", "database is required")
	}
	if record.WorkspaceID == "" || record.PrincipalHash == "" || record.Capability == "" || record.KeyHash == "" {
		return platform.NewValidation("idempotency", "invalid", "idempotency record key fields are required")
	}
	if record.RequestHash == "" || len(record.ResultJSON) == 0 {
		return platform.NewValidation("idempotency", "invalid", "idempotency result is required")
	}
	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO capability_idempotency
			 (workspace_id, principal_hash, capability, key_hash, request_hash, result_json,
			  created_at_ms, updated_at_ms, expires_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT (workspace_id, principal_hash, capability, key_hash) DO UPDATE SET
			   request_hash = excluded.request_hash,
			   result_json = excluded.result_json,
			   updated_at_ms = excluded.updated_at_ms,
			   expires_at_ms = excluded.expires_at_ms`,
			record.WorkspaceID.String(),
			record.PrincipalHash,
			record.Capability,
			record.KeyHash,
			record.RequestHash,
			string(record.ResultJSON),
			record.CreatedAtMs,
			record.UpdatedAtMs,
			record.ExpiresAtMs,
		)
		if err != nil {
			return fault.Wrap(err, "save idempotency record")
		}
		return nil
	})
}

// DeleteIdempotency removes one idempotency record, typically after expiry.
func (s *GatewayStore) DeleteIdempotency(ctx context.Context, key gateway.IdempotencyKey) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("gateway_store", "unconfigured", "database is required")
	}
	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`DELETE FROM capability_idempotency
			 WHERE workspace_id = ? AND principal_hash = ? AND capability = ? AND key_hash = ?`,
			key.WorkspaceID.String(),
			key.PrincipalHash,
			key.Capability,
			key.KeyHash,
		)
		if err != nil {
			return fault.Wrap(err, "delete idempotency record")
		}
		return nil
	})
}

// DeleteExpiredIdempotency removes idempotency records whose retention has elapsed.
func (s *GatewayStore) DeleteExpiredIdempotency(ctx context.Context, now time.Time) (int64, error) {
	if s == nil || s.db == nil {
		return 0, platform.NewValidation("gateway_store", "unconfigured", "database is required")
	}
	if now.IsZero() {
		return 0, platform.NewValidation("now", "required", "cleanup time is required")
	}
	nowMs := platform.UnixMillis(platform.NormalizeTime(now))
	var deleted int64
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(
			ctx,
			`DELETE FROM capability_idempotency WHERE expires_at_ms <= ?`,
			nowMs,
		)
		if err != nil {
			return fault.Wrap(err, "delete expired idempotency records")
		}
		deleted, err = result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "read expired idempotency delete count")
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return deleted, nil
}

// RecordAudit stores one metadata-only capability audit entry.
func (s *GatewayStore) RecordAudit(ctx context.Context, entry gateway.AuditEntry) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("gateway_store", "unconfigured", "database is required")
	}
	if !entry.ID.Valid() {
		return platform.NewValidation("audit_id", "invalid", "audit ID must be a canonical ULID")
	}
	if entry.RequestID == "" {
		return platform.NewValidation("audit", "invalid", "audit request ID is required")
	}
	if !entry.Outcome.Valid() {
		return platform.NewValidation("outcome", "invalid", "audit outcome is not supported")
	}
	replayed := 0
	if entry.Replayed {
		replayed = 1
	}
	return s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO capability_audit_logs
			 (id, workspace_id, request_id, capability, target_type, target_id, actor_type, actor_id,
			  outcome, error_code, replayed, duration_ms, created_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			entry.ID.String(),
			idArg(entry.WorkspaceID),
			entry.RequestID,
			entry.Capability,
			entry.TargetType,
			entry.TargetID,
			entry.ActorType,
			entry.ActorID,
			string(entry.Outcome),
			entry.ErrorCode,
			replayed,
			entry.DurationMS,
			platform.UnixMillis(entry.CreatedAt),
		)
		if err != nil {
			return fault.Wrap(err, "insert capability audit log")
		}
		return nil
	})
}
