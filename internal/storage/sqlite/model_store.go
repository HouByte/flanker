package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/HouByte/flanker/internal/fault"
	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
)

const modelConnectionColumns = `
	id, workspace_id, provider_key, variant_key, name, name_key, name_locked,
	endpoint_url, credential_ref, enabled, verify_status, revision,
	created_at_ms, updated_at_ms, deleted_at_ms`

const modelBindingColumns = `
	id, workspace_id, connection_id, remote_model_id, display_name, alias,
	native_formats_json, recommended_format, upstream_format, resolved_base_url,
	capabilities_json, verify_status, revision, created_at_ms, updated_at_ms, deleted_at_ms`

// ModelStore persists model connections, bindings, and usage slots.
type ModelStore struct {
	db  *DB
	ids platform.Generator
}

// NewModelStore returns a model repository backed by the local database.
func NewModelStore(db *DB, ids platform.Generator) *ModelStore {
	return &ModelStore{db: db, ids: ids}
}

// ListConnections returns the active connections of one workspace.
func (s *ModelStore) ListConnections(ctx context.Context, workspaceID platform.ID) ([]model.Connection, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	var result []model.Connection
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+modelConnectionColumns+`
			 FROM model_connections
			 WHERE workspace_id = ? AND deleted_at_ms IS NULL
			 ORDER BY created_at_ms, id`,
			workspaceID.String(),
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

// GetConnection loads one active connection of a workspace.
func (s *ModelStore) GetConnection(ctx context.Context, workspaceID, connectionID platform.ID) (model.Connection, error) {
	if s == nil || s.db == nil {
		return model.Connection{}, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() || !connectionID.Valid() {
		return model.Connection{}, platform.NewValidation("connection_id", "invalid", "workspace and connection IDs must be canonical ULIDs")
	}
	var result model.Connection
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		item, err := loadModelConnection(ctx, tx, workspaceID, connectionID)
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
	if !connection.ID.Valid() || !connection.WorkspaceID.Valid() {
		return model.Connection{}, platform.NewValidation("connection_id", "invalid", "workspace and connection IDs must be canonical ULIDs")
	}
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		var conflict int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT count(*) FROM model_connections
			 WHERE workspace_id = ? AND name_key = ? AND deleted_at_ms IS NULL`,
			connection.WorkspaceID.String(),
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
			 (id, workspace_id, provider_key, variant_key, name, name_key, name_locked,
			  endpoint_url, credential_ref, enabled, verify_status, revision,
			  created_at_ms, updated_at_ms, deleted_at_ms)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
			connection.ID.String(),
			connection.WorkspaceID.String(),
			connection.ProviderKey,
			connection.VariantKey,
			connection.Name,
			connection.NameKey,
			boolToInt(connection.NameLocked),
			connection.EndpointURL,
			connection.CredentialRef,
			boolToInt(connection.Enabled),
			string(connection.VerifyStatus),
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
	if !params.WorkspaceID.Valid() || !params.ConnectionID.Valid() {
		return model.Connection{}, platform.NewValidation("connection_id", "invalid", "workspace and connection IDs must be canonical ULIDs")
	}
	if !params.ExpectedRevision.Valid() {
		return model.Connection{}, platform.NewValidation("expected_revision", "invalid", "expected revision must be at least 1")
	}
	connection := params.Connection
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(
			ctx,
			`UPDATE model_connections
			 SET name = ?, name_key = ?, name_locked = ?, endpoint_url = ?, credential_ref = ?,
			     enabled = ?, verify_status = ?, revision = ?, updated_at_ms = ?
			 WHERE workspace_id = ? AND id = ? AND revision = ? AND deleted_at_ms IS NULL`,
			connection.Name,
			connection.NameKey,
			boolToInt(connection.NameLocked),
			connection.EndpointURL,
			connection.CredentialRef,
			boolToInt(connection.Enabled),
			string(connection.VerifyStatus),
			connection.Revision,
			platform.UnixMillis(connection.UpdatedAt),
			params.WorkspaceID.String(),
			params.ConnectionID.String(),
			params.ExpectedRevision,
		)
		if err != nil {
			return fault.Wrap(err, "update model connection")
		}
		affected, err := result.RowsAffected()
		if err != nil {
			return fault.Wrap(err, "read updated model connection count")
		}
		if affected == 0 {
			current, err := loadModelConnection(ctx, tx, params.WorkspaceID, params.ConnectionID)
			if err != nil {
				return err
			}
			return platform.NewRevisionConflict(params.ExpectedRevision, current.Revision)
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
	if !params.WorkspaceID.Valid() || !params.ConnectionID.Valid() {
		return platform.NewValidation("connection_id", "invalid", "workspace and connection IDs must be canonical ULIDs")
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
			 WHERE workspace_id = ? AND id = ? AND revision = ? AND deleted_at_ms IS NULL`,
			now,
			params.WorkspaceID.String(),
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
			current, err := loadModelConnection(ctx, tx, params.WorkspaceID, params.ConnectionID)
			if err != nil {
				return err
			}
			return platform.NewRevisionConflict(params.ExpectedRevision, current.Revision)
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE model_bindings
			 SET deleted_at_ms = ?, revision = revision + 1
			 WHERE workspace_id = ? AND connection_id = ? AND deleted_at_ms IS NULL`,
			now,
			params.WorkspaceID.String(),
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

// ListBindings returns the active model bindings of one workspace.
func (s *ModelStore) ListBindings(ctx context.Context, workspaceID platform.ID) ([]model.Binding, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	var result []model.Binding
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT `+modelBindingColumns+`
			 FROM model_bindings
			 WHERE workspace_id = ? AND deleted_at_ms IS NULL
			 ORDER BY connection_id, created_at_ms, id`,
			workspaceID.String(),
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

// ReplaceBindings replaces the model bindings of one connection.
func (s *ModelStore) ReplaceBindings(ctx context.Context, params model.ReplaceBindingsParams) ([]model.Binding, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !params.WorkspaceID.Valid() || !params.ConnectionID.Valid() {
		return nil, platform.NewValidation("connection_id", "invalid", "workspace and connection IDs must be canonical ULIDs")
	}
	now := platform.UnixMillis(params.Now)
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT id, remote_model_id FROM model_bindings
			 WHERE workspace_id = ? AND connection_id = ? AND deleted_at_ms IS NULL`,
			params.WorkspaceID.String(),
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
			if existingID, ok := existing[binding.RemoteModelID]; ok {
				if _, err := tx.ExecContext(
					ctx,
					`UPDATE model_bindings
					 SET display_name = ?, alias = ?, native_formats_json = ?, recommended_format = ?,
					     upstream_format = ?, resolved_base_url = ?, capabilities_json = ?,
					     verify_status = ?, revision = ?, updated_at_ms = ?
					 WHERE workspace_id = ? AND id = ?`,
					binding.DisplayName,
					binding.Alias,
					string(formats),
					binding.RecommendedFormat,
					binding.UpstreamFormat,
					binding.ResolvedBaseURL,
					string(capabilities),
					string(binding.VerifyStatus),
					binding.Revision,
					platform.UnixMillis(binding.UpdatedAt),
					params.WorkspaceID.String(),
					existingID,
				); err != nil {
					return fault.Wrap(err, "update model binding")
				}
				continue
			}
			if _, err := tx.ExecContext(
				ctx,
				`INSERT INTO model_bindings
				 (id, workspace_id, connection_id, remote_model_id, display_name, alias,
				  native_formats_json, recommended_format, upstream_format, resolved_base_url,
				  capabilities_json, verify_status, revision, created_at_ms, updated_at_ms, deleted_at_ms)
				 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)`,
				binding.ID.String(),
				params.WorkspaceID.String(),
				params.ConnectionID.String(),
				binding.RemoteModelID,
				binding.DisplayName,
				binding.Alias,
				string(formats),
				binding.RecommendedFormat,
				binding.UpstreamFormat,
				binding.ResolvedBaseURL,
				string(capabilities),
				string(binding.VerifyStatus),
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
				 WHERE workspace_id = ? AND id = ? AND deleted_at_ms IS NULL`,
				now,
				params.WorkspaceID.String(),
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

// ListSlots returns the usage slot assignments of one workspace.
func (s *ModelStore) ListSlots(ctx context.Context, workspaceID platform.ID) ([]model.SlotAssignment, error) {
	if s == nil || s.db == nil {
		return nil, platform.NewValidation("model_store", "unconfigured", "database is required")
	}
	if !workspaceID.Valid() {
		return nil, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	var result []model.SlotAssignment
	err := s.db.ReadTx(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(
			ctx,
			`SELECT workspace_id, slot_key, connection_id, model_binding_id, revision, updated_at_ms
			 FROM model_slot_assignments
			 WHERE workspace_id = ?
			 ORDER BY slot_key`,
			workspaceID.String(),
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
	if !params.WorkspaceID.Valid() {
		return model.SlotAssignment{}, platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if !params.SlotKey.Valid() {
		return model.SlotAssignment{}, platform.NewValidation("slot_key", "unsupported", "slot_key is not supported")
	}
	now := platform.UnixMillis(params.Now)
	err := s.db.WriteTx(ctx, func(tx *sql.Tx) error {
		if params.ModelBindingID == nil {
			if _, err := tx.ExecContext(
				ctx,
				`DELETE FROM model_slot_assignments WHERE workspace_id = ? AND slot_key = ?`,
				params.WorkspaceID.String(),
				string(params.SlotKey),
			); err != nil {
				return fault.Wrap(err, "clear model slot assignment")
			}
			return nil
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO model_slot_assignments
			 (workspace_id, slot_key, connection_id, model_binding_id, revision, updated_at_ms)
			 VALUES (?, ?, ?, ?, 1, ?)
			 ON CONFLICT (workspace_id, slot_key) DO UPDATE
			 SET connection_id = excluded.connection_id,
			     model_binding_id = excluded.model_binding_id,
			     revision = model_slot_assignments.revision + 1,
			     updated_at_ms = excluded.updated_at_ms`,
			params.WorkspaceID.String(),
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
		WorkspaceID: params.WorkspaceID,
		SlotKey:     params.SlotKey,
		Revision:    platform.InitialRevision,
		UpdatedAt:   params.Now,
	}
	if params.ConnectionID != nil {
		assignment.ConnectionID = params.ConnectionID
	}
	if params.ModelBindingID != nil {
		assignment.ModelBindingID = params.ModelBindingID
	}
	return assignment, nil
}

func loadModelConnection(ctx context.Context, tx *sql.Tx, workspaceID, connectionID platform.ID) (model.Connection, error) {
	row := tx.QueryRowContext(
		ctx,
		`SELECT `+modelConnectionColumns+`
		 FROM model_connections
		 WHERE workspace_id = ? AND id = ? AND deleted_at_ms IS NULL`,
		workspaceID.String(),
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

func scanModelConnection(row rowScanner) (model.Connection, error) {
	var (
		id, workspaceID, providerKey, variantKey, name, nameKey, endpointURL sql.NullString
		credentialRef, verifyStatus                                          sql.NullString
		nameLocked, enabled, revision, createdAt, updatedAt, deletedAt       sql.NullInt64
	)
	if err := row.Scan(
		&id, &workspaceID, &providerKey, &variantKey, &name, &nameKey, &nameLocked,
		&endpointURL, &credentialRef, &enabled, &verifyStatus, &revision,
		&createdAt, &updatedAt, &deletedAt,
	); err != nil {
		return model.Connection{}, err
	}
	parsedID, err := parseStoredID("model connection", id)
	if err != nil {
		return model.Connection{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
	if err != nil {
		return model.Connection{}, err
	}
	return model.Connection{
		ID:            parsedID,
		WorkspaceID:   parsedWorkspace,
		ProviderKey:   providerKey.String,
		VariantKey:    variantKey.String,
		Name:          name.String,
		NameKey:       nameKey.String,
		NameLocked:    nameLocked.Int64 == 1,
		EndpointURL:   endpointURL.String,
		CredentialRef: nullableString(credentialRef),
		Enabled:       enabled.Int64 == 1,
		VerifyStatus:  model.VerifyStatus(verifyStatus.String),
		Revision:      platform.Revision(revision.Int64),
		CreatedAt:     platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:     platform.TimeFromMillis(updatedAt.Int64),
		DeletedAt:     nullableTime(deletedAt),
	}, nil
}

func scanModelBinding(row rowScanner) (model.Binding, error) {
	var (
		id, workspaceID, connectionID, remoteModelID, displayName sql.NullString
		alias, recommendedFormat, upstreamFormat, resolvedBaseURL sql.NullString
		nativeFormats, capabilities, verifyStatus                 sql.NullString
		revision, createdAt, updatedAt, deletedAt                 sql.NullInt64
	)
	if err := row.Scan(
		&id, &workspaceID, &connectionID, &remoteModelID, &displayName, &alias,
		&nativeFormats, &recommendedFormat, &upstreamFormat, &resolvedBaseURL,
		&capabilities, &verifyStatus, &revision, &createdAt, &updatedAt, &deletedAt,
	); err != nil {
		return model.Binding{}, err
	}
	parsedID, err := parseStoredID("model binding", id)
	if err != nil {
		return model.Binding{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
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
		WorkspaceID:       parsedWorkspace,
		ConnectionID:      parsedConnection,
		RemoteModelID:     remoteModelID.String,
		DisplayName:       displayName.String,
		Alias:             nullableString(alias),
		NativeFormats:     formats,
		RecommendedFormat: nullableString(recommendedFormat),
		UpstreamFormat:    nullableString(upstreamFormat),
		ResolvedBaseURL:   nullableString(resolvedBaseURL),
		Capabilities:      caps,
		VerifyStatus:      model.VerifyStatus(verifyStatus.String),
		Revision:          platform.Revision(revision.Int64),
		CreatedAt:         platform.TimeFromMillis(createdAt.Int64),
		UpdatedAt:         platform.TimeFromMillis(updatedAt.Int64),
		DeletedAt:         nullableTime(deletedAt),
	}, nil
}

func scanModelSlot(row rowScanner) (model.SlotAssignment, error) {
	var (
		workspaceID, slotKey, connectionID, bindingID sql.NullString
		revision, updatedAt                           sql.NullInt64
	)
	if err := row.Scan(
		&workspaceID, &slotKey, &connectionID, &bindingID, &revision, &updatedAt,
	); err != nil {
		return model.SlotAssignment{}, err
	}
	parsedWorkspace, err := parseStoredID("workspace", workspaceID)
	if err != nil {
		return model.SlotAssignment{}, err
	}
	assignment := model.SlotAssignment{
		WorkspaceID: parsedWorkspace,
		SlotKey:     model.SlotKey(slotKey.String),
		Revision:    platform.Revision(revision.Int64),
		UpdatedAt:   platform.TimeFromMillis(updatedAt.Int64),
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
