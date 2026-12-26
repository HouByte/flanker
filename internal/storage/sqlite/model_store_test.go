package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/HouByte/flanker/internal/model"
	"github.com/HouByte/flanker/internal/platform"
	"github.com/HouByte/flanker/internal/secret"
)

func newModelService(t *testing.T, env *testEnv) *model.Service {
	t.Helper()
	return model.NewService(NewModelStore(env.db, env.ids), secret.NewMemoryStore(), env.ids, env.clock)
}

func TestModelConnectionsAreNamedLocallyAndStayWorkspaceScoped(t *testing.T) {
	env := newTestEnv(t)
	service := newModelService(t, env)
	ctx := context.Background()
	workspaceID := env.principal.WorkspaceID()

	first, err := service.CreateConnection(ctx, workspaceID, model.CreateConnectionInput{
		ProviderKey: "kimi",
		VariantKey:  "cn",
		APIKey:      "sk-test-secret",
	})
	if err != nil {
		t.Fatalf("CreateConnection(first) error = %v", err)
	}
	if first.Name != "Kimi" {
		t.Fatalf("first connection name = %q, want Kimi", first.Name)
	}
	if first.CredentialRef == nil || !strings.HasPrefix(*first.CredentialRef, "secret:") {
		t.Fatalf("credential ref = %+v, want a secret store reference", first.CredentialRef)
	}
	if first.VerifyStatus != model.VerifyStatusUnverified {
		t.Fatalf("verify status = %q, want unverified", first.VerifyStatus)
	}

	var storedRef string
	if err := env.db.Reader().QueryRowContext(
		ctx,
		`SELECT credential_ref FROM model_connections WHERE id = ?`,
		first.ID.String(),
	).Scan(&storedRef); err != nil {
		t.Fatalf("read stored credential ref: %v", err)
	}
	if strings.Contains(storedRef, "sk-test-secret") {
		t.Fatal("credential value must not be stored in the database")
	}

	second, err := service.CreateConnection(ctx, workspaceID, model.CreateConnectionInput{
		ProviderKey: "kimi",
		VariantKey:  "cn",
	})
	if err != nil {
		t.Fatalf("CreateConnection(second) error = %v", err)
	}
	if second.Name != "Kimi · 国内" {
		t.Fatalf("second connection name = %q, want Kimi · 国内", second.Name)
	}

	third, err := service.CreateConnection(ctx, workspaceID, model.CreateConnectionInput{
		ProviderKey: "kimi",
		VariantKey:  "cn",
	})
	if err != nil {
		t.Fatalf("CreateConnection(third) error = %v", err)
	}
	if third.Name != "Kimi · 国内 2" {
		t.Fatalf("third connection name = %q, want Kimi · 国内 2", third.Name)
	}

	renamed := "我的 Kimi"
	updated, err := service.UpdateConnection(ctx, workspaceID, model.UpdateConnectionInput{
		ConnectionID:     first.ID,
		ExpectedRevision: first.Revision,
		Name:             &renamed,
	})
	if err != nil {
		t.Fatalf("UpdateConnection(rename) error = %v", err)
	}
	if updated.Name != renamed || !updated.NameLocked {
		t.Fatalf("renamed connection = %+v, want a locked manual name", updated)
	}

	fourth, err := service.CreateConnection(ctx, workspaceID, model.CreateConnectionInput{
		ProviderKey: "kimi",
		VariantKey:  "cn",
	})
	if err != nil {
		t.Fatalf("CreateConnection(fourth) error = %v", err)
	}
	if fourth.Name != "Kimi" {
		t.Fatalf("fourth connection name = %q, want Kimi", fourth.Name)
	}

	other := env.newOtherPrincipal("other")
	otherSettings, err := service.Settings(ctx, other.WorkspaceID())
	if err != nil {
		t.Fatalf("Settings(other workspace) error = %v", err)
	}
	if len(otherSettings.Connections) != 0 {
		t.Fatalf("other workspace connections = %d, want 0", len(otherSettings.Connections))
	}
}

func TestModelSlotAssignmentProtectsReferencedRecords(t *testing.T) {
	env := newTestEnv(t)
	service := newModelService(t, env)
	ctx := context.Background()
	workspaceID := env.principal.WorkspaceID()

	connection, err := service.CreateConnection(ctx, workspaceID, model.CreateConnectionInput{
		ProviderKey: "openai",
		VariantKey:  "standard",
	})
	if err != nil {
		t.Fatalf("CreateConnection() error = %v", err)
	}
	bindings, err := service.UpdateModels(ctx, workspaceID, model.UpdateModelsInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
		Models: []model.BindingInput{
			{RemoteModelID: "gpt-6.3-astra"},
			{RemoteModelID: "gpt-6.2-sol"},
		},
	})
	if err != nil {
		t.Fatalf("UpdateModels() error = %v", err)
	}
	if len(bindings) != 2 {
		t.Fatalf("binding count = %d, want 2", len(bindings))
	}
	if bindings[0].DisplayName != "GPT-6.3 Astra" {
		t.Fatalf("binding display name = %q, want the catalog name", bindings[0].DisplayName)
	}
	markModelBindingVerified(t, env, connection.ID, bindings[0].ID)

	if _, err := service.SetSlot(ctx, workspaceID, model.SetSlotInput{
		SlotKey:        model.SlotAssistant,
		ConnectionID:   &connection.ID,
		ModelBindingID: &bindings[0].ID,
	}); err != nil {
		t.Fatalf("SetSlot(assistant) error = %v", err)
	}

	if _, err := service.UpdateModels(ctx, workspaceID, model.UpdateModelsInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
		Models: []model.BindingInput{
			{RemoteModelID: "gpt-6.2-sol"},
		},
	}); err == nil {
		t.Fatal("UpdateModels(remove referenced model) error = nil, want a slot protection error")
	} else if !strings.Contains(err.Error(), "默认助手") {
		t.Fatalf("slot protection error = %v, want the slot name", err)
	}

	disabled := false
	if _, err := service.UpdateConnection(ctx, workspaceID, model.UpdateConnectionInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
		Enabled:          &disabled,
	}); err == nil {
		t.Fatal("UpdateConnection(disable referenced connection) error = nil, want a slot protection error")
	} else if !strings.Contains(err.Error(), "默认助手") {
		t.Fatalf("slot protection error = %v, want the slot name", err)
	}

	if err := service.RemoveConnection(ctx, workspaceID, model.RemoveConnectionInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
	}); err == nil {
		t.Fatal("RemoveConnection(referenced) error = nil, want a slot protection error")
	}

	settings, err := service.Settings(ctx, workspaceID)
	if err != nil {
		t.Fatalf("Settings() error = %v", err)
	}
	effective, ok := settings.EffectiveSlot(model.SlotQuick)
	if !ok || effective.ModelBindingID == nil || *effective.ModelBindingID != bindings[0].ID {
		t.Fatalf("quick slot = %+v, want the assistant binding", effective)
	}

	if _, err := service.SetSlot(ctx, workspaceID, model.SetSlotInput{
		SlotKey:        model.SlotAssistant,
		ModelBindingID: nil,
	}); err != nil {
		t.Fatalf("SetSlot(clear) error = %v", err)
	}
	if err := service.RemoveConnection(ctx, workspaceID, model.RemoveConnectionInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
	}); err != nil {
		t.Fatalf("RemoveConnection() error = %v", err)
	}
	settings, err = service.Settings(ctx, workspaceID)
	if err != nil {
		t.Fatalf("Settings(after remove) error = %v", err)
	}
	if len(settings.Connections) != 0 || len(settings.Bindings) != 0 {
		t.Fatalf("settings after removal = %+v, want empty connections and bindings", settings)
	}
}

func TestModelConnectionUpdateRejectsStaleRevision(t *testing.T) {
	env := newTestEnv(t)
	service := newModelService(t, env)
	ctx := context.Background()
	workspaceID := env.principal.WorkspaceID()

	connection, err := service.CreateConnection(ctx, workspaceID, model.CreateConnectionInput{
		ProviderKey: "anthropic",
		VariantKey:  "standard",
	})
	if err != nil {
		t.Fatalf("CreateConnection() error = %v", err)
	}
	name := "Claude"
	if _, err := service.UpdateConnection(ctx, workspaceID, model.UpdateConnectionInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
		Name:             &name,
	}); err != nil {
		t.Fatalf("UpdateConnection() error = %v", err)
	}
	_, err = service.UpdateConnection(ctx, workspaceID, model.UpdateConnectionInput{
		ConnectionID:     connection.ID,
		ExpectedRevision: connection.Revision,
		Name:             &name,
	})
	if !errors.Is(err, platform.ErrRevisionConflict) {
		t.Fatalf("UpdateConnection(stale revision) error = %v, want a revision conflict", err)
	}
}

func markModelBindingVerified(t *testing.T, env *testEnv, connectionID, bindingID platform.ID) {
	t.Helper()
	now := platform.UnixMillis(env.clock.Now())
	err := env.db.WriteTx(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(
			`UPDATE model_connections
			 SET verify_status = 'verified', last_verified_at_ms = ?, last_error_code = NULL, updated_at_ms = ?
			 WHERE workspace_id = ? AND id = ?`,
			now,
			now,
			env.principal.WorkspaceID().String(),
			connectionID.String(),
		); err != nil {
			return err
		}
		_, err := tx.Exec(
			`UPDATE model_bindings
			 SET verify_status = 'verified', last_verified_at_ms = ?, supports_tools = 1,
			     supports_stream = 1, updated_at_ms = ?
			 WHERE workspace_id = ? AND id = ?`,
			now,
			now,
			env.principal.WorkspaceID().String(),
			bindingID.String(),
		)
		return err
	})
	if err != nil {
		t.Fatalf("mark model binding verified: %v", err)
	}
}
