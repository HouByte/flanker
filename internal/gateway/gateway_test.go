package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

type memoryStore struct {
	mu          sync.Mutex
	idempotency map[string]IdempotencyRecord
	audits      []AuditEntry
}

func newMemoryStore() *memoryStore {
	return &memoryStore{idempotency: make(map[string]IdempotencyRecord)}
}

func (s *memoryStore) WithinTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}

func memoryKey(key IdempotencyKey) string {
	return key.WorkspaceID.String() + "|" + key.PrincipalHash + "|" + key.Capability + "|" + key.KeyHash
}

func (s *memoryStore) FindIdempotency(_ context.Context, key IdempotencyKey) (IdempotencyRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.idempotency[memoryKey(key)]
	return record, ok, nil
}

func (s *memoryStore) SaveIdempotency(_ context.Context, record IdempotencyRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idempotency[memoryKey(record.IdempotencyKey)] = record
	return nil
}

func (s *memoryStore) DeleteIdempotency(_ context.Context, key IdempotencyKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.idempotency, memoryKey(key))
	return nil
}

func (s *memoryStore) DeleteExpiredIdempotency(_ context.Context, now time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	nowMs := platform.UnixMillis(platform.NormalizeTime(now))
	var deleted int64
	for key, record := range s.idempotency {
		if record.ExpiresAtMs <= nowMs {
			delete(s.idempotency, key)
			deleted++
		}
	}
	return deleted, nil
}

func (s *memoryStore) RecordAudit(_ context.Context, entry AuditEntry) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audits = append(s.audits, entry)
	return nil
}

func (s *memoryStore) auditSnapshot() []AuditEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]AuditEntry(nil), s.audits...)
}

type fixedClock struct{ now time.Time }

func (c fixedClock) Now() time.Time { return c.now }

func testPrincipal() identity.Principal {
	workspaceID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	userID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAW")
	now := time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)
	return identity.Principal{
		Workspace: identity.Workspace{
			ID: workspaceID, Name: "FLANKER", Slug: "default",
			Status: identity.WorkspaceActive, DefaultTimezone: "UTC",
			Revision: 1, CreatedAt: now, UpdatedAt: now,
		},
		User: identity.User{
			ID: userID, DisplayName: "Local User", Locale: "zh-CN",
			Status: identity.UserActive, Revision: 1, CreatedAt: now, UpdatedAt: now,
		},
		Membership: identity.WorkspaceMember{
			WorkspaceID: workspaceID, UserID: userID, Role: identity.RoleOwner,
			Status: identity.MemberActive, JoinedAt: now, UpdatedAt: now,
		},
		Actor: identity.Actor{Type: identity.ActorUser, ID: userID.String()},
	}
}

func testDefinition(name string, scope capability.Scope, mutating bool, idem capability.IdempotencyRequirement, handler capability.Handler) capability.Definition {
	return capability.Definition{
		Descriptor: capability.Descriptor{
			Name: name, Title: "Test capability", Description: "Test descriptor",
			InputSchema:   capability.ObjectSchema(map[string]any{"message": capability.StringSchema()}),
			OutputSchema:  capability.ObjectSchema(map[string]any{"ok": capability.BooleanSchema()}),
			RequiredScope: scope, Idempotency: idem, EmittedEvents: []string{},
			TargetType: "todo", Mutating: mutating, WorkspaceScoped: true,
		},
		Handler: handler,
	}
}

func TestBuiltinsExposeDescriptorsAndSession(t *testing.T) {
	store := newMemoryStore()
	principal := testPrincipal()
	gateway, err := New(nil, store, Options{
		Clock:  fixedClock{now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC)},
		Scopes: OwnerScopeResolver{},
	})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	response := gateway.Invoke(context.Background(), principal, Request{
		Capability: capabilitySystemCapabilities, WorkspaceID: principal.WorkspaceID().String(),
		Input: json.RawMessage(`{}`),
	})
	if response.Error != nil {
		t.Fatalf("system.capabilities error = %+v", response.Error)
	}
	var caps CapabilitiesData
	if err := json.Unmarshal(response.Data, &caps); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	names := map[string]bool{}
	for _, descriptor := range caps.Capabilities {
		names[descriptor.Name] = true
		if descriptor.InputSchema == nil || descriptor.OutputSchema == nil {
			t.Fatalf("descriptor %s lacks schema metadata", descriptor.Name)
		}
	}
	if !names[capabilitySessionGet] || !names[capabilitySystemCapabilities] {
		t.Fatalf("capabilities = %v, want builtins", names)
	}

	sessionResponse := gateway.Invoke(context.Background(), principal, Request{
		Capability: capabilitySessionGet, Input: json.RawMessage(`{}`),
	})
	if sessionResponse.Error != nil {
		t.Fatalf("session.get error = %+v", sessionResponse.Error)
	}
	var session SessionData
	if err := json.Unmarshal(sessionResponse.Data, &session); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	if session.Workspace.ID != principal.WorkspaceID().String() || session.Role != string(identity.RoleOwner) {
		t.Fatalf("session = %+v", session)
	}
	if len(session.Scopes) != len(capability.AllScopes()) {
		t.Fatalf("session scopes = %v, want all scopes", session.Scopes)
	}
}

func TestGatewayEnforcesWorkspaceScopeActorApprovalAndAuditsOutcomes(t *testing.T) {
	principal := testPrincipal()
	otherWorkspace := "01ARZ3NDEKTSV4RRFFQ69G5FAX"
	baseDefinition := func() capability.Definition {
		return testDefinition("todo.test", capability.ScopeTodoWrite, true, capability.IdempotencyOptional,
			func(_ context.Context, _ capability.Call) (any, error) { return map[string]bool{"ok": true}, nil })
	}

	t.Run("workspace mismatch is not found", func(t *testing.T) {
		store := newMemoryStore()
		executed := false
		definition := baseDefinition()
		definition.Handler = func(context.Context, capability.Call) (any, error) {
			executed = true
			return map[string]bool{"ok": true}, nil
		}
		gateway, err := New([]capability.Definition{definition}, store, Options{Scopes: OwnerScopeResolver{}})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		response := gateway.Invoke(context.Background(), principal, Request{
			Capability: "todo.test", WorkspaceID: otherWorkspace, Input: json.RawMessage(`{}`),
		})
		if response.Error == nil || response.Error.Code != CodeWorkspaceNotFound {
			t.Fatalf("error = %+v, want workspace_not_found", response.Error)
		}
		if executed {
			t.Fatal("handler executed for a mismatched workspace")
		}
		audits := store.auditSnapshot()
		if len(audits) != 1 || audits[0].Outcome != OutcomeDenied || audits[0].ErrorCode != CodeWorkspaceNotFound {
			t.Fatalf("audits = %+v", audits)
		}
	})

	t.Run("missing scope is denied", func(t *testing.T) {
		store := newMemoryStore()
		gateway, err := New([]capability.Definition{baseDefinition()}, store, Options{
			Scopes: StaticScopeResolver{ScopesFor: func(identity.Principal) []capability.Scope {
				return []capability.Scope{capability.ScopeTodoRead}
			}},
		})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		response := gateway.Invoke(context.Background(), principal, Request{
			Capability: "todo.test", WorkspaceID: principal.WorkspaceID().String(), Input: json.RawMessage(`{}`),
		})
		if response.Error == nil || response.Error.Code != CodePermissionDenied {
			t.Fatalf("error = %+v, want permission_denied", response.Error)
		}
		audits := store.auditSnapshot()
		if len(audits) != 1 || audits[0].Outcome != OutcomeDenied {
			t.Fatalf("audits = %+v", audits)
		}
	})

	t.Run("actor restriction is denied", func(t *testing.T) {
		store := newMemoryStore()
		definition := baseDefinition()
		definition.Descriptor.AllowedActors = []identity.ActorType{identity.ActorUser}
		gateway, err := New([]capability.Definition{definition}, store, Options{Scopes: OwnerScopeResolver{}})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		agent := principal
		agent.Actor = identity.Actor{Type: identity.ActorAgent, ID: "agent-1"}
		response := gateway.Invoke(context.Background(), agent, Request{
			Capability: "todo.test", WorkspaceID: principal.WorkspaceID().String(), Input: json.RawMessage(`{}`),
		})
		if response.Error == nil || response.Error.Code != CodeActorNotAllowed {
			t.Fatalf("error = %+v, want actor_not_allowed", response.Error)
		}
		audits := store.auditSnapshot()
		if len(audits) != 1 || audits[0].Outcome != OutcomeDenied {
			t.Fatalf("audits = %+v", audits)
		}
	})

	t.Run("approval requirement is denied", func(t *testing.T) {
		store := newMemoryStore()
		definition := baseDefinition()
		definition.Descriptor.ApprovalRequired = true
		gateway, err := New([]capability.Definition{definition}, store, Options{Scopes: OwnerScopeResolver{}})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		response := gateway.Invoke(context.Background(), principal, Request{
			Capability: "todo.test", WorkspaceID: principal.WorkspaceID().String(), Input: json.RawMessage(`{}`),
		})
		if response.Error == nil || response.Error.Code != CodeApprovalRequired {
			t.Fatalf("error = %+v, want approval_required", response.Error)
		}
	})

	t.Run("inactive principal is unauthenticated", func(t *testing.T) {
		store := newMemoryStore()
		gateway, err := New([]capability.Definition{baseDefinition()}, store, Options{Scopes: OwnerScopeResolver{}})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		suspended := principal
		suspended.Membership.Status = identity.MemberSuspended
		response := gateway.Invoke(context.Background(), suspended, Request{
			Capability: "todo.test", WorkspaceID: principal.WorkspaceID().String(), Input: json.RawMessage(`{}`),
		})
		if response.Error == nil || response.Error.Code != CodeUnauthenticated {
			t.Fatalf("error = %+v, want unauthenticated", response.Error)
		}
		audits := store.auditSnapshot()
		if len(audits) != 1 || audits[0].Outcome != OutcomeDenied {
			t.Fatalf("audits = %+v", audits)
		}
	})

	t.Run("allowed invocation records allowed audit", func(t *testing.T) {
		store := newMemoryStore()
		gateway, err := New([]capability.Definition{baseDefinition()}, store, Options{Scopes: OwnerScopeResolver{}})
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		response := gateway.Invoke(context.Background(), principal, Request{
			RequestID: "req-ok", Capability: "todo.test", WorkspaceID: principal.WorkspaceID().String(),
			Input: json.RawMessage(`{"message":"hello"}`),
		})
		if response.Error != nil || response.RequestID != "req-ok" {
			t.Fatalf("response = %+v", response)
		}
		audits := store.auditSnapshot()
		if len(audits) != 1 || audits[0].Outcome != OutcomeAllowed || audits[0].ErrorCode != "" {
			t.Fatalf("audits = %+v", audits)
		}
	})
}

func TestGatewayRejectsUnknownFieldsAndSanitizesInternalErrors(t *testing.T) {
	principal := testPrincipal()
	store := newMemoryStore()

	unknownHandler := func(_ context.Context, call capability.Call) (any, error) {
		var input struct {
			Message string `json:"message"`
		}
		if err := capability.DecodeObject(call.Input, &input); err != nil {
			return nil, err
		}
		return map[string]bool{"ok": true}, nil
	}
	internalHandler := func(context.Context, capability.Call) (any, error) {
		return nil, errors.New("SELECT password FROM /private/flanker.db")
	}
	defs := []capability.Definition{
		testDefinition("todo.validated", capability.ScopeTodoWrite, false, capability.IdempotencyNone, unknownHandler),
		testDefinition("todo.internal", capability.ScopeTodoWrite, false, capability.IdempotencyNone, internalHandler),
	}
	gateway, err := New(defs, store, Options{Scopes: OwnerScopeResolver{}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}

	validation := gateway.Invoke(context.Background(), principal, Request{
		Capability: "todo.validated", WorkspaceID: principal.WorkspaceID().String(),
		Input: json.RawMessage(`{"message":"ok","extra":true}`),
	})
	if validation.Error == nil || validation.Error.Code != CodeValidationFailed || validation.Error.Field != "extra" {
		t.Fatalf("validation error = %+v", validation.Error)
	}

	internal := gateway.Invoke(context.Background(), principal, Request{
		Capability: "todo.internal", WorkspaceID: principal.WorkspaceID().String(), Input: json.RawMessage(`{}`),
	})
	if internal.Error == nil || internal.Error.Code != CodeInternal {
		t.Fatalf("internal error = %+v", internal.Error)
	}
	if strings.Contains(internal.Error.Message, "SELECT") || strings.Contains(internal.Error.Message, "/private") {
		t.Fatalf("internal error leaked implementation detail: %q", internal.Error.Message)
	}

	topLevel := gateway.InvokeJSON(context.Background(), principal, []byte(`{"capability":"todo.validated","workspace_id":"`+principal.WorkspaceID().String()+`","input":{},"unexpected":true}`), "req-fallback")
	if topLevel.Error == nil || topLevel.Error.Code != CodeInvalidRequest {
		t.Fatalf("top-level unknown field error = %+v", topLevel.Error)
	}
	if topLevel.RequestID != "req-fallback" {
		t.Fatalf("fallback request ID = %q, want req-fallback", topLevel.RequestID)
	}

	malformed := gateway.InvokeJSON(context.Background(), principal, []byte(`{`), "req-malformed")
	if malformed.Error == nil || malformed.Error.Code != CodeInvalidRequest || malformed.RequestID != "req-malformed" {
		t.Fatalf("malformed request response = %+v", malformed)
	}

	audits := store.auditSnapshot()
	failed := 0
	malformedAudited := false
	for _, entry := range audits {
		if entry.Outcome == OutcomeFailed {
			failed++
		}
		if entry.RequestID == "req-malformed" && entry.ErrorCode == CodeInvalidRequest {
			malformedAudited = true
		}
	}
	if failed < 4 || !malformedAudited {
		t.Fatalf("failed audit entries = %d malformedAudited=%v (%+v)", failed, malformedAudited, audits)
	}
}

func TestGatewayRevisionConflictReturnsCurrentRevision(t *testing.T) {
	principal := testPrincipal()
	store := newMemoryStore()
	handler := func(context.Context, capability.Call) (any, error) {
		return nil, platform.NewRevisionConflict(2, 8)
	}
	definition := testDefinition("todo.conflict", capability.ScopeTodoWrite, true, capability.IdempotencyOptional, handler)
	gateway, err := New([]capability.Definition{definition}, store, Options{Scopes: OwnerScopeResolver{}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	response := gateway.Invoke(context.Background(), principal, Request{
		Capability: "todo.conflict", WorkspaceID: principal.WorkspaceID().String(), Input: json.RawMessage(`{}`),
	})
	if response.Error == nil || response.Error.Code != CodeRevisionConflict {
		t.Fatalf("error = %+v, want revision_conflict", response.Error)
	}
	if response.Error.CurrentRevision == nil || *response.Error.CurrentRevision != 8 {
		t.Fatalf("current revision = %v, want 8", response.Error.CurrentRevision)
	}
}

func TestInvokeAuthorizedUsesSuppliedScopesInsteadOfResolver(t *testing.T) {
	store := newMemoryStore()
	principal := testPrincipal()
	calls := 0
	definition := testDefinition("todo.authorized_test", capability.ScopeTodoWrite, true, capability.IdempotencyOptional,
		func(_ context.Context, call capability.Call) (any, error) {
			calls++
			return map[string]bool{"ok": len(call.Scopes) > 0}, nil
		})
	g, err := New([]capability.Definition{definition}, store, Options{Scopes: OwnerScopeResolver{}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	request := Request{
		RequestID: "req_authorized_scope", WorkspaceID: principal.WorkspaceID().String(),
		Capability: "todo.authorized_test", Input: json.RawMessage(`{}`),
	}
	denied := g.InvokeAuthorized(context.Background(), principal, []capability.Scope{capability.ScopeTodoRead}, request)
	if denied.Error == nil || denied.Error.Code != CodePermissionDenied || calls != 0 {
		t.Fatalf("denied response = %+v, calls = %d", denied, calls)
	}
	allowed := g.InvokeAuthorized(context.Background(), principal, []capability.Scope{capability.ScopeTodoWrite}, request)
	if allowed.Error != nil || calls != 1 {
		t.Fatalf("allowed response = %+v, calls = %d", allowed, calls)
	}
}

func TestSystemCapabilitiesExposesConditionalScopes(t *testing.T) {
	store := newMemoryStore()
	principal := testPrincipal()
	definition := testDefinition("todo.conditional_test", capability.ScopeTodoWrite, true, capability.IdempotencyOptional,
		func(context.Context, capability.Call) (any, error) { return map[string]bool{"ok": true}, nil })
	definition.Descriptor.ConditionalScopes = []capability.ConditionalScope{{
		Field: "status",
		In:    []string{"done", "canceled"},
		Scope: capability.ScopeTodoComplete,
	}}
	g, err := New([]capability.Definition{definition}, store, Options{Scopes: OwnerScopeResolver{}})
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	response := g.Invoke(context.Background(), principal, Request{
		Capability: capabilitySystemCapabilities, WorkspaceID: principal.WorkspaceID().String(),
		Input: json.RawMessage(`{}`),
	})
	if response.Error != nil {
		t.Fatalf("system.capabilities error = %+v", response.Error)
	}
	var caps CapabilitiesData
	if err := json.Unmarshal(response.Data, &caps); err != nil {
		t.Fatalf("decode capabilities: %v", err)
	}
	for _, descriptor := range caps.Capabilities {
		if descriptor.Name != "todo.conditional_test" {
			continue
		}
		if len(descriptor.ConditionalScopes) != 1 || descriptor.ConditionalScopes[0].Field != "status" ||
			descriptor.ConditionalScopes[0].Scope != capability.ScopeTodoComplete {
			t.Fatalf("conditional scopes = %+v", descriptor.ConditionalScopes)
		}
		return
	}
	t.Fatal("todo.conditional_test not found in capability discovery")
}
