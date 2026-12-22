package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/capability"
	"github.com/HouByte/flanker/internal/identity"
	"github.com/HouByte/flanker/internal/platform"
)

func testGrant(t *testing.T, scopes ...capability.Scope) Grant {
	t.Helper()
	workspaceID, err := platform.NewULIDGeneratorWith(func() time.Time { return time.Unix(1700000000, 0) }, nil).NewID()
	if err != nil {
		t.Fatalf("workspace ID: %v", err)
	}
	userID, err := platform.NewULIDGeneratorWith(func() time.Time { return time.Unix(1700000001, 0) }, nil).NewID()
	if err != nil {
		t.Fatalf("user ID: %v", err)
	}
	now := time.Unix(1700000000, 0).UTC()
	return Grant{
		Principal: identity.Principal{
			Workspace: identity.Workspace{
				ID: workspaceID, Name: "FLANKER", Slug: "default", Status: identity.WorkspaceActive,
				DefaultTimezone: "UTC", Revision: 1, CreatedAt: now, UpdatedAt: now,
			},
			User: identity.User{
				ID: userID, DisplayName: "Local User", Locale: "zh-CN", Status: identity.UserActive,
				Revision: 1, CreatedAt: now, UpdatedAt: now,
			},
			Membership: identity.WorkspaceMember{
				WorkspaceID: workspaceID, UserID: userID, Role: identity.RoleOwner,
				Status: identity.MemberActive, JoinedAt: now, UpdatedAt: now,
			},
			Actor: identity.Actor{Type: identity.ActorUser, ID: userID.String()},
		},
		Scopes: scopes,
	}
}

func TestStoreResolvesStrictBearerTokens(t *testing.T) {
	t.Parallel()
	store := NewStore()
	grant := testGrant(t, capability.ScopeTodoRead, capability.ScopeTodoWrite)
	if err := store.AddToken("flanker-secret-token", grant); err != nil {
		t.Fatalf("AddToken(): %v", err)
	}

	resolved, err := store.ResolveAuthorization([]string{"Bearer flanker-secret-token"})
	if err != nil {
		t.Fatalf("ResolveAuthorization(): %v", err)
	}
	if resolved.Principal.WorkspaceID() != grant.Principal.WorkspaceID() || !resolved.HasScope(capability.ScopeTodoRead) {
		t.Fatalf("resolved grant = %+v", resolved)
	}

	cases := [][]string{
		nil,
		{""},
		{"Basic flanker-secret-token"},
		{"Bearer"},
		{"Bearer "},
		{"Bearer  flanker-secret-token"},
		{"Bearer flanker-secret-token extra"},
		{"Bearer\tflanker-secret-token"},
		{"Bearer wrong-token"},
		{"Bearer flanker-secret-token", "Bearer flanker-secret-token"},
	}
	for _, values := range cases {
		if _, err := store.ResolveAuthorization(values); !errors.Is(err, ErrUnauthenticated) {
			t.Errorf("ResolveAuthorization(%q) error = %v, want unauthenticated", values, err)
		}
	}
}

func TestStoreRejectsTokenRebinding(t *testing.T) {
	t.Parallel()
	store := NewStore()
	first := testGrant(t, capability.ScopeTodoRead)
	second := first.Clone()
	second.Scopes = []capability.Scope{capability.ScopeTodoRead, capability.ScopeTodoWrite}
	if err := store.AddToken("same-token", first); err != nil {
		t.Fatalf("AddToken(first): %v", err)
	}
	if err := store.AddToken("same-token", second); err == nil {
		t.Fatal("AddToken(second) succeeded for token rebound to a different grant")
	}
}

func TestParseScopesValidatesAndDeduplicates(t *testing.T) {
	t.Parallel()
	scopes, err := ParseScopes("workspace.todo.write, workspace.todo.read workspace.todo.write")
	if err != nil {
		t.Fatalf("ParseScopes(): %v", err)
	}
	if len(scopes) != 2 || scopes[0] != capability.ScopeTodoRead || scopes[1] != capability.ScopeTodoWrite {
		t.Fatalf("scopes = %v", scopes)
	}
	if _, err := ParseScopes("workspace.unknown"); err == nil {
		t.Fatal("ParseScopes() accepted an unsupported scope")
	}
}

func TestGrantContextRequiresServerGrant(t *testing.T) {
	t.Parallel()
	if _, ok := GrantFromContext(t.Context()); ok {
		t.Fatal("GrantFromContext() found a grant before it was attached")
	}
	grant := testGrant(t, capability.ScopeWorkspaceRead)
	ctx := WithGrant(t.Context(), grant)
	resolved, ok := GrantFromContext(ctx)
	if !ok || !resolved.HasScope(capability.ScopeWorkspaceRead) {
		t.Fatalf("GrantFromContext() = %+v, %v", resolved, ok)
	}
}
