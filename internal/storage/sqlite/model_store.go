package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
)

const modelConnectionColumns = `
	id, provider_key, variant_key, name, name_key, name_locked,
	endpoint_url, credential_ref, auth_type, extra_headers_json, enabled, verify_status,
	last_verified_at_ms, last_error_code, revision, created_at_ms, updated_at_ms, deleted_at_ms`

const modelBindingColumns = `
	id, connection_id, remote_model_id, display_name, alias,
	native_formats_json, recommended_format, upstream_format, resolved_base_url,
	capabilities_json, supports_tools, supports_stream, supports_vision, context_window,
	max_output_tokens, verify_status, last_verified_at_ms, revision, created_at_ms,
	updated_at_ms, deleted_at_ms`

const modelVerificationColumns = `
	id, connection_id, binding_id, upstream_format, status, error_code,
	latency_ms, checks_json, checked_at_ms, revision`

// ModelStore persists model connections, bindings, verification state, and usage slots.
type ModelStore struct {
	db  *DB
	ids platform.Generator
}

// NewModelStore returns a model repository backed by the local database.
func NewModelStore(db *DB, ids platform.Generator) *ModelStore {
	return &ModelStore{db: db, ids: ids}
}

// ListConnections returns all active model connections.
func (s *ModelStore) ListConnections(ctx context.Context) ([]model.Connection, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	var result []model.Connection
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+modelConnectionColumns+`
			 FROM model_connections
			 WHERE deleted_at_ms IS NULL
			 ORDER BY created_at_ms, id`,
		)
		if err != nil {
			return fault.Wrap(err, "query model connections")
		}
		defer rows.Close()
		items := []model.Connection{}
		for rows.Next() {
			item, err := scanModelConnection(rows)
			if err != nil {
				return fault.Wrap(err, "scan model connection")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate model connections")
		}
		result = items
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetConnection loads one active model connection.
func (s *ModelStore) GetConnection(ctx context.Context, connectionID platform.ID) (model.Connection, error) {
	if s == nil || s.db == nil {
		return model.Connection{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !connectionID.Valid() {
		return model.Connection{}, platform.NewValidation("connection_id", "invalid", "connection ID must be a canonical ULID")
	}
	var result model.Connection
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		item, err := loadModelConnection(ctx, tx, connectionID)
		if err != nil {
			return err
		}
		result = item
		return nil
	})
	if err != nil {
		return model.Connection{}, err
	}
	return result, nil
}

// CreateConnection inserts one provider connection.
func (s *ModelStore) CreateConnection(ctx context.Context, params model.CreateConnectionParams) (model.Connection, error) {
	if s == nil || s.db == nil {
		return model.Connection{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	connection := params.Connection
	if !connection.ID.Valid() {
		return model.Connection{}, platform.NewValidation("connection_id", "invalid", "connection ID must be a canonical ULID")
	}
	extraHeaders, err := encodeHeaders(connection.ExtraHeaders)
	if err != nil {
		return model.Connection{}, fault.Wrap(err, "encode model connection headers")
	}
	err = s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		var conflict int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM model_connections
			 WHERE name_key = ? AND deleted_at_ms IS NULL`,
			connection.NameKey,
		).Scan(&conflict); err != nil {
			return fault.Wrap(err, "check model connection name conflict")
		}
		if conflict > 0 {
			return platform.NewConflict("connection_name_conflict", "another connection already uses that name")
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO model_connections
			 (id, provider_key, variant_key, name, name_key, name_locked,
			  endpoint_url, credential_ref, auth_type, extra_headers_json, enabled, verify_status,
			  last_verified_at_ms, last_error_code, revision, created_at_ms, updated_at_ms, deleted_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			connection.ID.String(),
			connection.ProviderKey,
			connection.VariantKey,
			connection.Name,
			connection.NameKey,
			boolToInt(connection.NameLocked),
			connection.EndpointURL,
			connection.CredentialRef,
			string(connection.AuthType),
			extraHeaders,
			boolToInt(connection.Enabled),
			string(connection.VerifyStatus),
			nullableUnixMillis(connection.LastVerifiedAt),
			connection.LastErrorCode,
			connection.Revision,
			platform.UnixMillis(connection.CreatedAt),
			platform.UnixMillis(connection.UpdatedAt),
		); err != nil {
			return fault.Wrap(err, "insert model connection")
		}
		return nil
	})
	if err != nil {
		return model.Connection{}, err
	}
	return connection, nil
}

// UpdateConnection stores one connection revision with optimistic locking.
func (s *ModelStore) UpdateConnection(ctx context.Context, params model.UpdateConnectionParams) (model.Connection, error) {
	if s == nil || s.db == nil {
		return model.Connection{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !params.ConnectionID.Valid() {
		return model.Connection{}, platform.NewValidation("connection_id", "invalid", "connection ID must be a canonical ULID")
	}
	if !params.ExpectedRevision.Valid() {
		return model.Connection{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	connection := params.Connection
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if err := updateConnectionTx(ctx, tx, params.ConnectionID, params.ExpectedRevision, connection); err != nil {
			return err
		}
		if params.ResetBindingVerification {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE model_bindings
				 SET verify_status = 'unverified', supports_tools = 0, supports_stream = 0,
				     last_verified_at_ms = NULL, revision = revision + 1, updated_at_ms = ?
				 WHERE connection_id = ? AND deleted_at_ms IS NULL`,
				platform.UnixMillis(connection.UpdatedAt),
				params.ConnectionID.String(),
			); err != nil {
				return fault.Wrap(err, "reset model binding verification")
			}
		}
		return nil
	})
	if err != nil {
		return model.Connection{}, err
	}
	return connection, nil
}

// DeleteConnection tombstones one connection and its model bindings.
func (s *ModelStore) DeleteConnection(ctx context.Context, params model.DeleteConnectionParams) error {
	if s == nil || s.db == nil {
		return platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !params.ConnectionID.Valid() {
		return platform.NewValidation("connection_id", "invalid", "connection ID must be a canonical ULID")
	}
	if !params.ExpectedRevision.Valid() {
		return platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	now := platform.UnixMillis(params.Now)
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(
			ctx,
			`UPDATE model_connections
			 SET deleted_at_ms = ?, revision = revision + 1
			 WHERE id = ? AND revision = ? AND deleted_at_ms IS NULL`,
			now,
			params.ConnectionID.String(),
			params.ExpectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "delete model connection")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "read deleted model connection count")
		}
		if affected == 0 {
			current, err := loadModelConnection(ctx, tx, params.ConnectionID)
			if err != nil {
				return err
			}
			return platform.NewRevisionConflict(params.ExpectedRevision, current.Revision)
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE model_bindings
			 SET deleted_at_ms = ?, revision = revision + 1
			 WHERE connection_id = ? AND deleted_at_ms IS NULL`,
			now,
			params.ConnectionID.String(),
		); err != nil {
			return fault.Wrap(err, "delete model bindings")
		}
		return nil
	})
	if err != nil {
		return err
	}
	return nil
}

// ListBindings returns all active model bindings.
func (s *ModelStore) ListBindings(ctx context.Context) ([]model.Binding, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	var result []model.Binding
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+modelBindingColumns+`
			 FROM model_bindings
			 WHERE deleted_at_ms IS NULL
			 ORDER BY connection_id, created_at_ms, id`,
		)
		if err != nil {
			return fault.Wrap(err, "query model bindings")
		}
		defer rows.Close()
		items := []model.Binding{}
		for rows.Next() {
			item, err := scanModelBinding(rows)
			if err != nil {
				return fault.Wrap(err, "scan model binding")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate model bindings")
		}
		result = items
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// GetBinding loads one active model binding.
func (s *ModelStore) GetBinding(ctx context.Context, bindingID platform.ID) (model.Binding, error) {
	if s == nil || s.db == nil {
		return model.Binding{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !bindingID.Valid() {
		return model.Binding{}, platform.NewValidation("model_binding_id", "invalid", "binding ID must be a canonical ULID")
	}
	var result model.Binding
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		item, err := loadModelBinding(ctx, tx, bindingID)
		if err != nil {
			return err
		}
		result = item
		return nil
	})
	if err != nil {
		return model.Binding{}, err
	}
	return result, nil
}

// ReplaceBindings replaces the model bindings of one connection.
func (s *ModelStore) ReplaceBindings(ctx context.Context, params model.ReplaceBindingsParams) ([]model.Binding, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !params.ConnectionID.Valid() {
		return nil, platform.NewValidation("connection_id", "invalid", "connection ID must be a canonical ULID")
	}
	now := platform.UnixMillis(params.Now)
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT id, remote_model_id FROM model_bindings
			 WHERE connection_id = ? AND deleted_at_ms IS NULL`,
			params.ConnectionID.String(),
		)
		if err != nil {
			return fault.Wrap(err, "query existing model bindings")
		}
		existing := map[string]string{}
		for rows.Next() {
			var id string
			var remoteID string
			if err := rows.Scan(&id, &remoteID); err != nil {
				_ = rows.Close()
				return fault.Wrap(err, "scan existing model binding")
			}
			existing[remoteID] = id
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fault.Wrap(err, "iterate existing model bindings")
		}
		if err := rows.Close(); err != nil {
			return fault.Wrap(err, "close existing model binding rows")
		}

		kept := make(map[string]bool, len(params.Bindings))
		for _, binding := range params.Bindings {
			kept[binding.RemoteModelID] = true
			formats, err := json.Marshal(stringList(binding.NativeFormats))
			if err != nil {
				return fault.Wrap(err, "encode model binding formats")
			}
			capabilities, err := json.Marshal(stringList(binding.Capabilities))
			if err != nil {
				return fault.Wrap(err, "encode model binding capabilities")
			}
			if _, ok := existing[binding.RemoteModelID]; ok {
				expectedRevision := binding.Revision - 1
				result, err := tx.ExecContext(
					ctx,
					`UPDATE model_bindings
					 SET display_name = ?, alias = ?, native_formats_json = ?, recommended_format = ?,
					     upstream_format = ?, resolved_base_url = ?, capabilities_json = ?,
					     supports_tools = ?, supports_stream = ?, supports_vision = ?, context_window = ?,
					     max_output_tokens = ?, verify_status = ?, last_verified_at_ms = ?, revision = ?,
					     updated_at_ms = ?
					 WHERE id = ? AND revision = ? AND deleted_at_ms IS NULL`,
					binding.DisplayName,
					binding.Alias,
					string(formats),
					binding.RecommendedFormat,
					binding.UpstreamFormat,
					binding.ResolvedBaseURL,
					string(capabilities),
					boolToInt(binding.SupportsTools),
					boolToInt(binding.SupportsStream),
					boolToInt(binding.SupportsVision),
					binding.ContextWindow,
					binding.MaxOutputTokens,
					string(binding.VerifyStatus),
					nullableUnixMillis(binding.LastVerifiedAt),
					binding.Revision,
					platform.UnixMillis(binding.UpdatedAt),
					existing[binding.RemoteModelID],
					expectedRevision,
				)
				if err != nil {
					return fault.Wrap(err, "update model binding")
				}
				affected, err := result.RowsAffected()
				if err != nil {
					return fault.Wrap(err, "read updated model binding count")
				}
				if affected == 0 {
					return platform.NewRevisionConflict(expectedRevision, binding.Revision)
				}
				continue
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO model_bindings
				 (id, connection_id, remote_model_id, display_name, alias,
				  native_formats_json, recommended_format, upstream_format, resolved_base_url,
				  capabilities_json, supports_tools, supports_stream, supports_vision, context_window,
				  max_output_tokens, verify_status, last_verified_at_ms, revision, created_at_ms,
				  updated_at_ms, deleted_at_ms)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
				binding.ID.String(),
				params.ConnectionID.String(),
				binding.RemoteModelID,
				binding.DisplayName,
				binding.Alias,
				string(formats),
				binding.RecommendedFormat,
				binding.UpstreamFormat,
				binding.ResolvedBaseURL,
				string(capabilities),
				boolToInt(binding.SupportsTools),
				boolToInt(binding.SupportsStream),
				boolToInt(binding.SupportsVision),
				binding.ContextWindow,
				binding.MaxOutputTokens,
				string(binding.VerifyStatus),
				nullableUnixMillis(binding.LastVerifiedAt),
				binding.Revision,
				platform.UnixMillis(binding.CreatedAt),
				platform.UnixMillis(binding.UpdatedAt),
			); err != nil {
				return fault.Wrap(err, "insert model binding")
			}
		}

		for remoteID, id := range existing {
			if kept[remoteID] {
				continue
			}
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE model_bindings
				 SET deleted_at_ms = ?, revision = revision + 1
				 WHERE id = ? AND deleted_at_ms IS NULL`,
				now,
				id,
			); err != nil {
				return fault.Wrap(err, "delete model binding")
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return params.Bindings, nil
}

// ListSlots returns all usage slot assignments.
func (s *ModelStore) ListSlots(ctx context.Context) ([]model.SlotAssignment, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	var result []model.SlotAssignment
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT slot_key, connection_id, model_binding_id, revision, updated_at_ms
			 FROM model_slot_assignments
			 ORDER BY slot_key`,
		)
		if err != nil {
			return fault.Wrap(err, "query model slot assignments")
		}
		defer rows.Close()
		items := []model.SlotAssignment{}
		for rows.Next() {
			item, err := scanModelSlot(rows)
			if err != nil {
				return fault.Wrap(err, "scan model slot assignment")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate model slot assignments")
		}
		result = items
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SetSlot stores the model bound to one usage slot.
func (s *ModelStore) SetSlot(ctx context.Context, params model.SetSlotParams) (model.SlotAssignment, error) {
	if s == nil || s.db == nil {
		return model.SlotAssignment{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !params.SlotKey.Valid() {
		return model.SlotAssignment{}, platform.NewValidation("slot_key", "unsupported", "slot_key is not supported")
	}
	now := platform.UnixMillis(params.Now)
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if params.ModelBindingID == nil {
			if _, err := tx.ExecContext(
				ctx,
				`DELETE FROM model_slot_assignments WHERE slot_key = ?`,
				string(params.SlotKey),
			); err != nil {
				return fault.Wrap(err, "clear model slot assignment")
			}
			return nil
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO model_slot_assignments
			 (slot_key, connection_id, model_binding_id, revision, updated_at_ms)
			 VALUES (?, ?, ?, 1, ?)
			 ON CONFLICT (slot_key) DO UPDATE
			 SET connection_id = excluded.connection_id,
			     model_binding_id = excluded.model_binding_id,
			     revision = model_slot_assignments.revision + 1,
			     updated_at_ms = excluded.updated_at_ms`,
			string(params.SlotKey),
			params.ConnectionID,
			params.ModelBindingID,
			now,
		); err != nil {
			return fault.Wrap(err, "store model slot assignment")
		}
		return nil
	})
	if err != nil {
		return model.SlotAssignment{}, err
	}
	assignment := model.SlotAssignment{
		SlotKey:   params.SlotKey,
		Revision:  platform.InitialRevision,
		UpdatedAt: params.Now,
	}
	if params.ConnectionID != nil {
		assignment.ConnectionID = params.ConnectionID
	}
	if params.ModelBindingID != nil {
		assignment.ModelBindingID = params.ModelBindingID
	}
	return assignment, nil
}

// UpdateVerificationState stores the transient verifying state for one binding.
func (s *ModelStore) UpdateVerificationState(ctx context.Context, params model.UpdateVerificationStateParams) (model.Connection, model.Binding, error) {
	if s == nil || s.db == nil {
		return model.Connection{}, model.Binding{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if err := validateVerificationTarget(params.ConnectionID, params.BindingID); err != nil {
		return model.Connection{}, model.Binding{}, err
	}
	if !params.ExpectedConnectionRevision.Valid() || !params.ExpectedBindingRevision.Valid() {
		return model.Connection{}, model.Binding{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if err := updateConnectionTx(ctx, tx, params.ConnectionID, params.ExpectedConnectionRevision, params.Connection); err != nil {
			return err
		}
		return updateBindingTx(ctx, tx, params.BindingID, params.ExpectedBindingRevision, params.Binding)
	})
	if err != nil {
		return model.Connection{}, model.Binding{}, err
	}
	return params.Connection, params.Binding, nil
}

// CompleteVerification stores final statuses and appends one verification run.
func (s *ModelStore) CompleteVerification(ctx context.Context, params model.CompleteVerificationParams) (model.VerificationRun, error) {
	if s == nil || s.db == nil {
		return model.VerificationRun{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if err := validateVerificationTarget(params.ConnectionID, params.BindingID); err != nil {
		return model.VerificationRun{}, err
	}
	if !params.ExpectedConnectionRevision.Valid() || !params.ExpectedBindingRevision.Valid() {
		return model.VerificationRun{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	run := params.Run
	if !run.ID.Valid() || run.ConnectionID != params.ConnectionID {
		return model.VerificationRun{}, platform.NewValidation("verification_run", "invalid", "verification run identity is invalid")
	}
	if run.BindingID == nil || *run.BindingID != params.BindingID {
		return model.VerificationRun{}, platform.NewValidation("verification_run", "invalid", "verification run binding is invalid")
	}
	checks, err := json.Marshal(nonNilVerificationChecks(run.Checks))
	if err != nil {
		return model.VerificationRun{}, fault.Wrap(err, "encode verification checks")
	}
	if run.Revision == 0 {
		run.Revision = platform.InitialRevision
	}
	err = s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if err := updateConnectionTx(ctx, tx, params.ConnectionID, params.ExpectedConnectionRevision, params.Connection); err != nil {
			return err
		}
		if err := updateBindingTx(ctx, tx, params.BindingID, params.ExpectedBindingRevision, params.Binding); err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO model_verification_runs
			 (id, connection_id, binding_id, upstream_format, status, error_code,
			  latency_ms, checks_json, checked_at_ms, revision)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			run.ID.String(),
			run.ConnectionID.String(),
			params.BindingID.String(),
			run.UpstreamFormat,
			string(run.Status),
			run.ErrorCode,
			run.LatencyMs,
			string(checks),
			platform.UnixMillis(run.CheckedAt),
			run.Revision,
		); err != nil {
			return fault.Wrap(err, "insert verification run")
		}
		return nil
	})
	if err != nil {
		return model.VerificationRun{}, err
	}
	return run, nil
}

// ListVerificationRuns returns recent verification runs in reverse chronological order.
func (s *ModelStore) ListVerificationRuns(ctx context.Context) ([]model.VerificationRun, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	var result []model.VerificationRun
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+modelVerificationColumns+`
			 FROM model_verification_runs
			 ORDER BY checked_at_ms DESC, id DESC
			 LIMIT 200`,
		)
		if err != nil {
			return fault.Wrap(err, "query verification runs")
		}
		defer rows.Close()
		items := make([]model.VerificationRun, 0)
		for rows.Next() {
			item, err := scanVerificationRun(rows)
			if err != nil {
				return fault.Wrap(err, "scan verification run")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate verification runs")
		}
		result = items
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// SaveProviderCatalogCache upserts one remote catalog snapshot.
func (s *ModelStore) SaveProviderCatalogCache(ctx context.Context, params model.SaveProviderCatalogCacheParams) (model.ProviderCatalogCache, error) {
	if s == nil || s.db == nil {
		return model.ProviderCatalogCache{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	cache := params.Cache
	if !cache.ConnectionID.Valid() {
		return model.ProviderCatalogCache{}, platform.NewValidation("connection_id", "invalid", "connection ID must be a canonical ULID")
	}
	payload, err := json.Marshal(nonNilRemoteModels(cache.Models))
	if err != nil {
		return model.ProviderCatalogCache{}, fault.Wrap(err, "encode provider catalog")
	}
	if cache.Revision == 0 {
		cache.Revision = platform.InitialRevision
	}
	err = s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO model_provider_catalog_cache
			 (connection_id, payload_json, synced_at_ms, revision)
			 VALUES (?, ?, ?, ?)
			 ON CONFLICT (connection_id) DO UPDATE
			 SET payload_json = excluded.payload_json,
			     synced_at_ms = excluded.synced_at_ms,
			     revision = model_provider_catalog_cache.revision + 1`,
			cache.ConnectionID.String(),
			string(payload),
			platform.UnixMillis(cache.SyncedAt),
			cache.Revision,
		); err != nil {
			return fault.Wrap(err, "save provider catalog cache")
		}
		return nil
	})
	if err != nil {
		return model.ProviderCatalogCache{}, err
	}
	return cache, nil
}

// ListProviderCatalogCaches returns all catalog snapshots.
func (s *ModelStore) ListProviderCatalogCaches(ctx context.Context) ([]model.ProviderCatalogCache, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	var result []model.ProviderCatalogCache
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT connection_id, payload_json, synced_at_ms, revision
			 FROM model_provider_catalog_cache
			 ORDER BY connection_id`,
		)
		if err != nil {
			return fault.Wrap(err, "query provider catalog caches")
		}
		defer rows.Close()
		items := make([]model.ProviderCatalogCache, 0)
		for rows.Next() {
			item, err := scanProviderCatalogCache(rows)
			if err != nil {
				return fault.Wrap(err, "scan provider catalog cache")
			}
			items = append(items, item)
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate provider catalog caches")
		}
		result = items
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// RecordUsage persists one token-usage observation.
func (s *ModelStore) RecordUsage(ctx context.Context, usage model.ModelUsage) (model.ModelUsage, error) {
	if s == nil || s.db == nil {
		return model.ModelUsage{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !usage.ConnectionID.Valid() || !usage.BindingID.Valid() {
		return model.ModelUsage{}, platform.NewValidation("model_usage", "invalid", "connection and binding IDs are required")
	}
	if !usage.ID.Valid() {
		if s.ids == nil {
			return model.ModelUsage{}, platform.NewValidation("model_usage", "unavailable", "ID generator is required")
		}
		id, err := s.ids.NewID()
		if err != nil {
			return model.ModelUsage{}, fault.Wrap(err, "generate model usage ID")
		}
		usage.ID = id
	}
	if usage.RecordedAt.IsZero() {
		usage.RecordedAt = time.Now()
	}
	if usage.Revision == 0 {
		usage.Revision = platform.InitialRevision
	}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(
			ctx,
			`INSERT INTO model_usage_records
			 (id, connection_id, binding_id, agent_run_id, prompt_tokens, completion_tokens,
			  total_tokens, recorded_at_ms, revision)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			usage.ID.String(),
			usage.ConnectionID.String(),
			usage.BindingID.String(),
			idArg(usage.AgentRunID),
			usage.PromptTokens,
			usage.CompletionTokens,
			usage.TotalTokens,
			platform.UnixMillis(usage.RecordedAt),
			usage.Revision,
		)
		if err != nil {
			return fault.Wrap(err, "insert model usage record")
		}
		return nil
	})
	if err != nil {
		return model.ModelUsage{}, err
	}
	return usage, nil
}

// ReferencedBindings returns every binding currently used by another domain object.
func (s *ModelStore) ReferencedBindings(ctx context.Context) (map[platform.ID][]model.Reference, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	result := map[platform.ID][]model.Reference{}
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT model_binding_id, slot_key
			 FROM model_slot_assignments
			 WHERE model_binding_id IS NOT NULL`,
		)
		if err != nil {
			return fault.Wrap(err, "query binding slot references")
		}
		defer rows.Close()
		for rows.Next() {
			var rawBindingID sql.NullString
			var rawSlotKey sql.NullString
			if err := rows.Scan(&rawBindingID, &rawSlotKey); err != nil {
				return fault.Wrap(err, "scan binding slot reference")
			}
			bindingID, err := platform.ParseID(rawBindingID.String)
			if err != nil {
				return fault.Wrap(err, "parse binding slot reference")
			}
			slotKey := model.SlotKey(rawSlotKey.String)
			result[bindingID] = append(result[bindingID], model.Reference{
				Kind: "slot",
				ID:   string(slotKey),
				Name: slotKey.Label(),
			})
		}
		if err := rows.Err(); err != nil {
			return fault.Wrap(err, "iterate binding slot references")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func updateConnectionTx(
	ctx context.Context,
	tx *sql.Tx,
	connectionID platform.ID,
	expected platform.Revision,
	connection model.Connection,
) error {
	extraHeaders, err := encodeHeaders(connection.ExtraHeaders)
	if err != nil {
		return fault.Wrap(err, "encode model connection headers")
	}
	result, err := tx.ExecContext(
		ctx,
		`UPDATE model_connections
		 SET name = ?, name_key = ?, name_locked = ?, endpoint_url = ?, credential_ref = ?,
		     auth_type = ?, extra_headers_json = ?, enabled = ?, verify_status = ?,
		     last_verified_at_ms = ?, last_error_code = ?, revision = ?, updated_at_ms = ?
		 WHERE id = ? AND revision = ? AND deleted_at_ms IS NULL`,
		connection.Name,
		connection.NameKey,
		boolToInt(connection.NameLocked),
		connection.EndpointURL,
		connection.CredentialRef,
		string(connection.AuthType),
		extraHeaders,
		boolToInt(connection.Enabled),
		string(connection.VerifyStatus),
		nullableUnixMillis(connection.LastVerifiedAt),
		connection.LastErrorCode,
		connection.Revision,
		platform.UnixMillis(connection.UpdatedAt),
		connectionID.String(),
		expected,
	)
	if err != nil {
		return fault.Wrap(err, "update model connection")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fault.Wrap(err, "read updated model connection count")
	}
	if affected == 0 {
		current, err := loadModelConnection(ctx, tx, connectionID)
		if err != nil {
			return err
		}
		return platform.NewRevisionConflict(expected, current.Revision)
	}
	return nil
}

func updateBindingTx(
	ctx context.Context,
	tx *sql.Tx,
	bindingID platform.ID,
	expected platform.Revision,
	binding model.Binding,
) error {
	formats, err := json.Marshal(stringList(binding.NativeFormats))
	if err != nil {
		return fault.Wrap(err, "encode model binding formats")
	}
	capabilities, err := json.Marshal(stringList(binding.Capabilities))
	if err != nil {
		return fault.Wrap(err, "encode model binding capabilities")
	}
	result, err := tx.ExecContext(
		ctx,
		`UPDATE model_bindings
		 SET display_name = ?, alias = ?, native_formats_json = ?, recommended_format = ?,
		     upstream_format = ?, resolved_base_url = ?, capabilities_json = ?, supports_tools = ?,
		     supports_stream = ?, supports_vision = ?, context_window = ?, max_output_tokens = ?,
		     verify_status = ?, last_verified_at_ms = ?, revision = ?, updated_at_ms = ?
		 WHERE id = ? AND revision = ? AND deleted_at_ms IS NULL`,
		binding.DisplayName,
		binding.Alias,
		string(formats),
		binding.RecommendedFormat,
		binding.UpstreamFormat,
		binding.ResolvedBaseURL,
		string(capabilities),
		boolToInt(binding.SupportsTools),
		boolToInt(binding.SupportsStream),
		boolToInt(binding.SupportsVision),
		binding.ContextWindow,
		binding.MaxOutputTokens,
		string(binding.VerifyStatus),
		nullableUnixMillis(binding.LastVerifiedAt),
		binding.Revision,
		platform.UnixMillis(binding.UpdatedAt),
		bindingID.String(),
		expected,
	)
	if err != nil {
		return fault.Wrap(err, "update model binding")
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fault.Wrap(err, "read updated model binding count")
	}
	if affected == 0 {
		current, err := loadModelBinding(ctx, tx, bindingID)
		if err != nil {
			return err
		}
		return platform.NewRevisionConflict(expected, current.Revision)
	}
	return nil
}

func loadModelConnection(ctx context.Context, tx *sql.Tx, connectionID platform.ID) (model.Connection, error) {
	row := tx.QueryRowContext(
		ctx,
		`SELECT `+modelConnectionColumns+`
		 FROM model_connections
		 WHERE id = ? AND deleted_at_ms IS NULL`,
		connectionID.String(),
	)
	connection, err := scanModelConnection(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return model.Connection{}, fmt.Errorf("model connection: %w", platform.ErrNotFound)
		}
		return model.Connection{}, fault.Wrap(err, "read model connection")
	}
	return connection, nil
}

func loadModelBinding(ctx context.Context, tx *sql.Tx, bindingID platform.ID) (model.Binding, error) {
	row := tx.QueryRowContext(
		ctx,
		`SELECT `+modelBindingColumns+`
		 FROM model_bindings
		 WHERE id = ? AND deleted_at_ms IS NULL`,
		bindingID.String(),
	)
	binding, err := scanModelBinding(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return model.Binding{}, fmt.Errorf("model binding: %w", platform.ErrNotFound)
		}
		return model.Binding{}, fault.Wrap(err, "read model binding")
	}
	return binding, nil
}

func scanModelConnection(row rowScanner) (model.Connection, error) {
	var (
		id, providerKey, variantKey, name, nameKey, endpointURL            sql.NullString
		credentialRef, authType, extraHeaders, verifyStatus, lastErrorCode sql.NullString
		nameLocked, enabled, revision, createdAt, updatedAt                sql.NullInt64
		lastVerifiedAt, deletedAt                                          sql.NullInt64
	)
	if err := row.Scan(
		&id, &providerKey, &variantKey, &name, &nameKey, &nameLocked,
		&endpointURL, &credentialRef, &authType, &extraHeaders, &enabled, &verifyStatus,
		&lastVerifiedAt, &lastErrorCode, &revision, &createdAt, &updatedAt, &deletedAt,
	); err != nil {
		return model.Connection{}, err
	}
	parsedID, err := parseStoredID("model connection", id)
	if err != nil {
		return model.Connection{}, err
	}
	headers, err := decodeHeaders(extraHeaders)
	if err != nil {
		return model.Connection{}, fault.Wrap(err, "read stored model connection headers")
	}
	return model.Connection{
		ID:             parsedID,
		ProviderKey:    providerKey.String,
		VariantKey:     variantKey.String,
		Name:           name.String,
		NameKey:        nameKey.String,
		NameLocked:     nameLocked.Int64 == 1,
		EndpointURL:    endpointURL.String,
		CredentialRef:  nullableString(credentialRef),
		AuthType:       model.AuthType(authType.String),
		ExtraHeaders:   headers,
		Enabled:        enabled.Int64 == 1,
		VerifyStatus:   model.VerifyStatus(verifyStatus.String),
		LastVerifiedAt: nullableTime(lastVerifiedAt),
		LastErrorCode:  nullableString(lastErrorCode),
		Revision:       platform.Revision(revision.Int64),
		CreatedAt:      platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:      platform.TimeFromMillis(updatedAt.Int64),
		DeletedAt:      nullableTime(deletedAt),
	}, nil
}

func scanModelBinding(row rowScanner) (model.Binding, error) {
	var (
		id, connectionID, remoteModelID, displayName              sql.NullString
		alias, recommendedFormat, upstreamFormat, resolvedBaseURL sql.NullString
		nativeFormats, capabilities, verifyStatus                 sql.NullString
		supportsTools, supportsStream, supportsVision             sql.NullInt64
		contextWindow, maxOutputTokens, revision                  sql.NullInt64
		lastVerifiedAt, createdAt, updatedAt, deletedAt           sql.NullInt64
	)
	if err := row.Scan(
		&id, &connectionID, &remoteModelID, &displayName, &alias,
		&nativeFormats, &recommendedFormat, &upstreamFormat, &resolvedBaseURL,
		&capabilities, &supportsTools, &supportsStream, &supportsVision, &contextWindow,
		&maxOutputTokens, &verifyStatus, &lastVerifiedAt, &revision, &createdAt,
		&updatedAt, &deletedAt,
	); err != nil {
		return model.Binding{}, err
	}
	parsedID, err := parseStoredID("model binding", id)
	if err != nil {
		return model.Binding{}, err
	}
	parsedConnection, err := parseStoredID("model connection", connectionID)
	if err != nil {
		return model.Binding{}, err
	}
	formats, err := decodeStringList(nativeFormats)
	if err != nil {
		return model.Binding{}, fault.Wrap(err, "read stored model binding formats")
	}
	caps, err := decodeStringList(capabilities)
	if err != nil {
		return model.Binding{}, fault.Wrap(err, "read stored model binding capabilities")
	}
	return model.Binding{
		ID:                parsedID,
		ConnectionID:      parsedConnection,
		RemoteModelID:     remoteModelID.String,
		DisplayName:       displayName.String,
		Alias:             nullableString(alias),
		NativeFormats:     formats,
		RecommendedFormat: nullableString(recommendedFormat),
		UpstreamFormat:    nullableString(upstreamFormat),
		ResolvedBaseURL:   nullableString(resolvedBaseURL),
		Capabilities:      caps,
		SupportsTools:     supportsTools.Int64 == 1,
		SupportsStream:    supportsStream.Int64 == 1,
		SupportsVision:    supportsVision.Int64 == 1,
		ContextWindow:     int(contextWindow.Int64),
		MaxOutputTokens:   int(maxOutputTokens.Int64),
		VerifyStatus:      model.VerifyStatus(verifyStatus.String),
		LastVerifiedAt:    nullableTime(lastVerifiedAt),
		Revision:          platform.Revision(revision.Int64),
		CreatedAt:         platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:         platform.TimeFromMillis(updatedAt.Int64),
		DeletedAt:         nullableTime(deletedAt),
	}, nil
}

func scanModelSlot(row rowScanner) (model.SlotAssignment, error) {
	var (
		slotKey, connectionID, bindingID sql.NullString
		revision, updatedAt              sql.NullInt64
	)
	if err := row.Scan(
		&slotKey, &connectionID, &bindingID, &revision, &updatedAt,
	); err != nil {
		return model.SlotAssignment{}, err
	}
	assignment := model.SlotAssignment{
		SlotKey:   model.SlotKey(slotKey.String),
		Revision:  platform.Revision(revision.Int64),
		UpdatedAt: platform.TimeFromMillis(updatedAt.Int64),
	}
	if connectionID.Valid {
		parsed, err := platform.ParseID(connectionID.String)
		if err != nil {
			return model.SlotAssignment{}, fault.Wrap(err, "read stored model slot connection")
		}
		assignment.ConnectionID = &parsed
	}
	if bindingID.Valid {
		parsed, err := platform.ParseID(bindingID.String)
		if err != nil {
			return model.SlotAssignment{}, fault.Wrap(err, "read stored model slot binding")
		}
		assignment.ModelBindingID = &parsed
	}
	return assignment, nil
}

func scanVerificationRun(row rowScanner) (model.VerificationRun, error) {
	var (
		id, connectionID, bindingID, upstreamFormat, status, errorCode, checks sql.NullString
		latencyMs, checkedAt, revision                                         sql.NullInt64
	)
	if err := row.Scan(
		&id, &connectionID, &bindingID, &upstreamFormat, &status, &errorCode,
		&latencyMs, &checks, &checkedAt, &revision,
	); err != nil {
		return model.VerificationRun{}, err
	}
	parsedID, err := parseStoredID("verification run", id)
	if err != nil {
		return model.VerificationRun{}, err
	}
	parsedConnection, err := parseStoredID("model connection", connectionID)
	if err != nil {
		return model.VerificationRun{}, err
	}
	var parsedBinding *platform.ID
	if bindingID.Valid {
		parsed, err := platform.ParseID(bindingID.String)
		if err != nil {
			return model.VerificationRun{}, fault.Wrap(err, "read stored verification binding")
		}
		parsedBinding = &parsed
	}
	decodedChecks, err := decodeVerificationChecks(checks)
	if err != nil {
		return model.VerificationRun{}, fault.Wrap(err, "read stored verification checks")
	}
	return model.VerificationRun{
		ID:             parsedID,
		ConnectionID:   parsedConnection,
		BindingID:      parsedBinding,
		UpstreamFormat: upstreamFormat.String,
		Status:         model.VerifyStatus(status.String),
		ErrorCode:      nullableString(errorCode),
		LatencyMs:      latencyMs.Int64,
		Checks:         decodedChecks,
		CheckedAt:      platform.TimeFromMillis(checkedAt.Int64),
		Revision:       platform.Revision(revision.Int64),
	}, nil
}

func scanProviderCatalogCache(row rowScanner) (model.ProviderCatalogCache, error) {
	var (
		connectionID, payload sql.NullString
		syncedAt, revision    sql.NullInt64
	)
	if err := row.Scan(&connectionID, &payload, &syncedAt, &revision); err != nil {
		return model.ProviderCatalogCache{}, err
	}
	parsedConnection, err := parseStoredID("model connection", connectionID)
	if err != nil {
		return model.ProviderCatalogCache{}, err
	}
	models := []model.RemoteModel{}
	if payload.Valid && payload.String != "" {
		if err := json.Unmarshal([]byte(payload.String), &models); err != nil {
			return model.ProviderCatalogCache{}, fault.Wrap(err, "read stored provider catalog")
		}
	}
	if models == nil {
		models = []model.RemoteModel{}
	}
	return model.ProviderCatalogCache{
		ConnectionID: parsedConnection,
		Models:       models,
		SyncedAt:     platform.TimeFromMillis(syncedAt.Int64),
		Revision:     platform.Revision(revision.Int64),
	}, nil
}

func validateVerificationTarget(connectionID, bindingID platform.ID) error {
	if !connectionID.Valid() || !bindingID.Valid() {
		return platform.NewValidation("model_binding_id", "invalid", "connection and binding IDs must be canonical ULIDs")
	}
	return nil
}

func encodeHeaders(headers map[string]string) (string, error) {
	if len(headers) == 0 {
		return "{}", nil
	}
	encoded, err := json.Marshal(headers)
	if err != nil {
		return "", err
	}
	return string(encoded), nil
}

func decodeHeaders(value sql.NullString) (map[string]string, error) {
	if !value.Valid || value.String == "" {
		return map[string]string{}, nil
	}
	headers := map[string]string{}
	if err := json.Unmarshal([]byte(value.String), &headers); err != nil {
		return nil, err
	}
	return headers, nil
}

func decodeVerificationChecks(value sql.NullString) ([]model.VerificationCheck, error) {
	checks := []model.VerificationCheck{}
	if !value.Valid || value.String == "" {
		return checks, nil
	}
	if err := json.Unmarshal([]byte(value.String), &checks); err != nil {
		return nil, err
	}
	if checks == nil {
		checks = []model.VerificationCheck{}
	}
	return checks, nil
}

func nonNilVerificationChecks(values []model.VerificationCheck) []model.VerificationCheck {
	if values == nil {
		return []model.VerificationCheck{}
	}
	return values
}

func nonNilRemoteModels(values []model.RemoteModel) []model.RemoteModel {
	if values == nil {
		return []model.RemoteModel{}
	}
	return values
}

func nullableUnixMillis(value *time.Time) any {
	if value == nil {
		return nil
	}
	return platform.UnixMillis(*value)
}

func stringList(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func decodeStringList(value sql.NullString) ([]string, error) {
	if !value.Valid || value.String == "" {
		return []string{}, nil
	}
	var items []string
	if err := json.Unmarshal([]byte(value.String), &items); err != nil {
		return nil, err
	}
	if items == nil {
		items = []string{}
	}
	return items, nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}
