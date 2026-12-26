package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

func TestModelReadinessMigrationAndPersistence(t *testing.T) {
	env := newTestEnv(t)
	store := NewModelStore(env.db, env.ids)
	service := model.NewService(store, secret.NewMemoryStore(), env.ids, env.clock)
	ctx := context.Background()
	workspaceID := env.principal.WorkspaceID()

	for table, columns := range map[string][]string{
		"model_connections":            {"auth_type", "extra_headers_json", "last_verified_at_ms", "last_error_code"},
		"model_bindings":               {"supports_tools", "supports_stream", "supports_vision", "context_window", "max_output_tokens", "last_verified_at_ms"},
		"model_verification_runs":      {"checks_json", "latency_ms", "checked_at_ms", "revision"},
		"model_provider_catalog_cache": {"payload_json", "synced_at_ms", "revision"},
		"model_usage_records":          {"prompt_tokens", "completion_tokens", "total_tokens", "recorded_at_ms"},
	} {
		if got := queryInt(t, env, `SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = ?`, table); got != 1 {
			t.Fatalf("table %s count = %d, want 1", table, got)
		}
		for _, column := range columns {
			if got := queryInt(t, env, `SELECT count(*) FROM pragma_table_info(?) WHERE name = ?`, table, column); got != 1 {
				t.Fatalf("column %s.%s count = %d, want 1", table, column, got)
			}
		}
	}

	connection, err := service.CreateConnection(ctx, workspaceID, model.CreateConnectionInput{
		ProviderKey:  "minimax",
		VariantKey:   "cn",
		APIKey:       "test-key",
		ExtraHeaders: map[string]string{"x-opencode-session": "session-1"},
	})
	if err != nil {
		t.Fatalf("CreateConnection() error = %v", err)
	}
	bindings, err := service.UpdateModels(ctx, workspaceID, model.UpdateModelsInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
		Models:           []model.BindingInput{{RemoteModelID: "MiniMax-M3"}},
	})
	if err != nil || len(bindings) != 1 {
		t.Fatalf("UpdateModels() = %+v, %v", bindings, err)
	}
	binding := bindings[0]
	checkedAt := time.UnixMilli(1_800_000_000_000).UTC()
	connection.VerifyStatus = model.VerifyStatusVerifying
	connection.UpdatedAt = checkedAt
	connection.Revision = connection.Revision.Next()
	binding.VerifyStatus = model.VerifyStatusVerifying
	binding.UpdatedAt = checkedAt
	binding.Revision = binding.Revision.Next()
	connection, binding, err = store.UpdateVerificationState(ctx, model.UpdateVerificationStateParams{
		WorkspaceID:                workspaceID,
		ConnectionID:               connection.ID,
		BindingID:                  binding.ID,
		ExpectedConnectionRevision: connection.Revision - 1,
		ExpectedBindingRevision:    binding.Revision - 1,
		Connection:                 connection,
		Binding:                    binding,
	})
	if err != nil {
		t.Fatalf("UpdateVerificationState() error = %v", err)
	}

	errorCode := "rate_limited"
	connection.VerifyStatus = model.VerifyStatusFailed
	connection.LastVerifiedAt = &checkedAt
	connection.LastErrorCode = &errorCode
	connection.UpdatedAt = checkedAt
	connection.Revision = connection.Revision.Next()
	binding.VerifyStatus = model.VerifyStatusFailed
	binding.LastVerifiedAt = &checkedAt
	binding.SupportsTools = false
	binding.SupportsStream = true
	binding.UpdatedAt = checkedAt
	binding.Revision = binding.Revision.Next()
	runID, err := env.ids.NewID()
	if err != nil {
		t.Fatalf("generate run ID: %v", err)
	}
	bindingID := binding.ID
	run := model.VerificationRun{
		ID:             runID,
		WorkspaceID:    workspaceID,
		ConnectionID:   connection.ID,
		BindingID:      &bindingID,
		UpstreamFormat: "chat",
		Status:         model.VerifyStatusFailed,
		ErrorCode:      &errorCode,
		LatencyMs:      42,
		Checks: []model.VerificationCheck{{
			Stage:     "connectivity",
			Status:    model.VerifyStatusFailed,
			ErrorCode: &errorCode,
			LatencyMs: 42,
		}},
		CheckedAt: checkedAt,
		Revision:  platform.InitialRevision,
	}
	recorded, err := store.CompleteVerification(ctx, model.CompleteVerificationParams{
		WorkspaceID:                workspaceID,
		ConnectionID:               connection.ID,
		BindingID:                  binding.ID,
		ExpectedConnectionRevision: connection.Revision - 1,
		ExpectedBindingRevision:    binding.Revision - 1,
		Connection:                 connection,
		Binding:                    binding,
		Run:                        run,
	})
	if err != nil {
		t.Fatalf("CompleteVerification() error = %v", err)
	}
	if recorded.ID != runID || recorded.Status != model.VerifyStatusFailed || len(recorded.Checks) != 1 {
		t.Fatalf("recorded run = %+v", recorded)
	}

	loadedConnection, err := store.GetConnection(ctx, workspaceID, connection.ID)
	if err != nil {
		t.Fatalf("GetConnection() error = %v", err)
	}
	if loadedConnection.AuthType != model.AuthTypeAuto || loadedConnection.ExtraHeaders["X-Opencode-Session"] != "session-1" {
		t.Fatalf("loaded connection auth/headers = %+v", loadedConnection)
	}
	if loadedConnection.LastErrorCode == nil || *loadedConnection.LastErrorCode != errorCode {
		t.Fatalf("loaded connection last error = %+v", loadedConnection.LastErrorCode)
	}
	loadedBinding, err := store.GetBinding(ctx, workspaceID, binding.ID)
	if err != nil {
		t.Fatalf("GetBinding() error = %v", err)
	}
	if !loadedBinding.SupportsStream || loadedBinding.SupportsTools || loadedBinding.VerifyStatus != model.VerifyStatusFailed {
		t.Fatalf("loaded binding = %+v", loadedBinding)
	}
	runs, err := store.ListVerificationRuns(ctx, workspaceID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ListVerificationRuns() = %+v, %v", runs, err)
	}
	if runs[0].Checks[0].Stage != "connectivity" || runs[0].LatencyMs != 42 {
		t.Fatalf("listed run = %+v", runs[0])
	}

	cache, err := store.SaveProviderCatalogCache(ctx, model.SaveProviderCatalogCacheParams{Cache: model.ProviderCatalogCache{
		WorkspaceID:  workspaceID,
		ConnectionID: connection.ID,
		Models:       []model.RemoteModel{{ID: "MiniMax-M3", Name: "MiniMax-M3"}},
		SyncedAt:     checkedAt,
	}})
	if err != nil || cache.Revision != platform.InitialRevision {
		t.Fatalf("SaveProviderCatalogCache() = %+v, %v", cache, err)
	}
	caches, err := store.ListProviderCatalogCaches(ctx, workspaceID)
	if err != nil || len(caches) != 1 || len(caches[0].Models) != 1 {
		t.Fatalf("ListProviderCatalogCaches() = %+v, %v", caches, err)
	}

	usage, err := store.RecordUsage(ctx, model.ModelUsage{
		WorkspaceID:      workspaceID,
		ConnectionID:     connection.ID,
		BindingID:        binding.ID,
		PromptTokens:     3,
		CompletionTokens: 2,
		TotalTokens:      5,
		RecordedAt:       checkedAt,
	})
	if err != nil {
		t.Fatalf("RecordUsage() error = %v", err)
	}
	if usage.ID == "" || usage.Revision != platform.InitialRevision {
		t.Fatalf("usage = %+v", usage)
	}
	if got := queryInt(t, env, `SELECT count(*) FROM model_usage_records WHERE id = ?`, usage.ID.String()); got != 1 {
		t.Fatalf("model_usage_records count = %d, want 1", got)
	}

	if _, err := store.SetSlot(ctx, model.SetSlotParams{
		WorkspaceID:    workspaceID,
		SlotKey:        model.SlotAssistant,
		ConnectionID:   &loadedConnection.ID,
		ModelBindingID: &loadedBinding.ID,
		Now:            checkedAt,
	}); err != nil {
		t.Fatalf("SetSlot() error = %v", err)
	}
	references, err := store.ReferencedBindings(ctx, workspaceID)
	if err != nil {
		t.Fatalf("ReferencedBindings() error = %v", err)
	}
	if refs := references[loadedBinding.ID]; len(refs) != 1 || refs[0].Kind != "slot" || refs[0].Name != "默认助手" {
		t.Fatalf("references = %+v", refs)
	}
}

func TestMigration0009UpgradesExistingModelRows(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "model-upgrade.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if len(migrations) < 9 {
		t.Fatalf("embedded migrations = %d, want at least 9", len(migrations))
	}
	if err := migrateSet(ctx, db, migrations[:8], time.Now); err != nil {
		t.Fatalf("migrateSet(version 8) error = %v", err)
	}
	workspaceID := "01J0000000000000000000000A"
	connectionID := "01J0000000000000000000000B"
	bindingID := "01J0000000000000000000000C"
	if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO workspaces (id, name, slug, status, default_timezone, revision, created_at_ms, updated_at_ms)
			 VALUES (?, 'Flanker', 'default', 'active', 'UTC', 1, 1000, 1000)`,
			workspaceID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT INTO model_connections
			 (id, workspace_id, provider_key, variant_key, name, name_key, name_locked,
			  endpoint_url, enabled, verify_status, revision, created_at_ms, updated_at_ms)
			 VALUES (?, ?, 'minimax', 'cn', 'MiniMax', 'minimax', 0,
			         'https://api.minimaxi.com/v1', 1, 'unverified', 1, 1000, 1000)`,
			connectionID,
			workspaceID,
		); err != nil {
			return err
		}
		_, err := tx.Exec(
			`INSERT INTO model_bindings
			 (id, workspace_id, connection_id, remote_model_id, display_name,
			  native_formats_json, capabilities_json, verify_status, revision, created_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, 'MiniMax-M3', 'MiniMax M3', '["chat"]', '["text"]', 'unverified', 1, 1000, 1000)`,
			bindingID,
			workspaceID,
			connectionID,
		)
		return err
	}); err != nil {
		t.Fatalf("seed version 8 rows: %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}

	var authType, headers, verifyStatus string
	var contextWindow, maxOutput int
	if err := db.Reader().QueryRowContext(
		ctx,
		`SELECT c.auth_type, c.extra_headers_json, b.verify_status, b.context_window, b.max_output_tokens
		 FROM model_connections c JOIN model_bindings b ON b.connection_id = c.id
		 WHERE c.id = ? AND b.id = ?`,
		connectionID,
		bindingID,
	).Scan(&authType, &headers, &verifyStatus, &contextWindow, &maxOutput); err != nil {
		t.Fatalf("query upgraded rows: %v", err)
	}
	if authType != string(model.AuthTypeAuto) || headers != "{}" || verifyStatus != string(model.VerifyStatusUnverified) || contextWindow != 0 || maxOutput != 0 {
		t.Fatalf("upgraded defaults = auth=%q headers=%q status=%q context=%d max_output=%d", authType, headers, verifyStatus, contextWindow, maxOutput)
	}
}

func TestMigration0010RemovesEmbeddingBindings(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "remove-embedding.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer db.Close()
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatalf("loadMigrations() error = %v", err)
	}
	if err := migrateSet(ctx, db, migrations[:9], time.Now); err != nil {
		t.Fatalf("migrateSet(version 9) error = %v", err)
	}
	workspaceID := "01J0000000000000000000000A"
	connectionID := "01J0000000000000000000000B"
	bindingID := "01J0000000000000000000000C"
	if err := db.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`INSERT INTO workspaces (id, name, slug, status, default_timezone, revision, created_at_ms, updated_at_ms)
			 VALUES (?, 'Flanker', 'default', 'active', 'UTC', 1, 1000, 1000)`,
			workspaceID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT INTO model_connections
			 (id, workspace_id, provider_key, variant_key, name, name_key, name_locked,
			  endpoint_url, enabled, verify_status, revision, created_at_ms, updated_at_ms)
			 VALUES (?, ?, 'minimax', 'cn', 'MiniMax', 'minimax', 0,
			         'https://api.minimaxi.com/v1', 1, 'unsupported', 1, 1000, 1000)`,
			connectionID,
			workspaceID,
		); err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT INTO model_bindings
			 (id, workspace_id, connection_id, remote_model_id, display_name,
			  native_formats_json, recommended_format, capabilities_json, verify_status,
			  revision, created_at_ms, updated_at_ms)
			 VALUES (?, ?, ?, 'minimax-embedding-2', 'MiniMax Embedding 2',
			         '["embedding"]', 'embedding', '["embedding"]', 'unsupported', 1, 1000, 1000)`,
			bindingID,
			workspaceID,
			connectionID,
		); err != nil {
			return err
		}
		_, err := tx.Exec(
			`INSERT INTO model_slot_assignments
			 (workspace_id, slot_key, connection_id, model_binding_id, revision, updated_at_ms)
			 VALUES (?, 'assistant', ?, ?, 1, 1000)`,
			workspaceID,
			connectionID,
			bindingID,
		)
		return err
	}); err != nil {
		t.Fatalf("seed version 9 rows: %v", err)
	}
	if err := Migrate(ctx, db); err != nil {
		t.Fatalf("Migrate() error = %v", err)
	}
	var deletedAt sql.NullInt64
	if err := db.Reader().QueryRowContext(ctx, `SELECT deleted_at_ms FROM model_bindings WHERE id = ?`, bindingID).Scan(&deletedAt); err != nil {
		t.Fatalf("query embedding binding: %v", err)
	}
	if !deletedAt.Valid {
		t.Fatal("embedding binding was not tombstoned by migration 0010")
	}
	if got := queryInt(t, &testEnv{db: db}, `SELECT count(*) FROM model_slot_assignments WHERE model_binding_id = ?`, bindingID); got != 0 {
		t.Fatalf("embedding slot assignments = %d, want 0", got)
	}
}
