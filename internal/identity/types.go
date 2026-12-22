package identity

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/platform"
)

// WorkspaceStatus is the lifecycle state of a Workspace.
type WorkspaceStatus string

const (
	// WorkspaceActive allows normal workspace access.
	WorkspaceActive WorkspaceStatus = "active"
	// WorkspaceDisabled blocks new workspace commands while retaining data.
	WorkspaceDisabled WorkspaceStatus = "disabled"
)

// UserStatus is the lifecycle state of a User.
type UserStatus string

const (
	// UserActive allows normal user access where membership permits it.
	UserActive UserStatus = "active"
	// UserDisabled blocks sign-in and new commands.
	UserDisabled UserStatus = "disabled"
	// UserDeleted marks a soft-deleted user.
	UserDeleted UserStatus = "deleted"
)

// Role describes a User's workspace-level role.
type Role string

const (
	// RoleOwner has full workspace authority.
	RoleOwner Role = "owner"
	// RoleAdmin manages workspace resources.
	RoleAdmin Role = "admin"
	// RolePublisher publishes agents.
	RolePublisher Role = "publisher"
	// RoleMember uses published workspace capabilities.
	RoleMember Role = "member"
	// RoleGuest has limited workspace access.
	RoleGuest Role = "guest"
)

// MemberStatus is the membership state within a Workspace.
type MemberStatus string

const (
	// MemberActive allows workspace access.
	MemberActive MemberStatus = "active"
	// MemberSuspended temporarily blocks workspace access.
	MemberSuspended MemberStatus = "suspended"
	// MemberRemoved ends membership without deleting historical references.
	MemberRemoved MemberStatus = "removed"
)

// ActorType identifies the immediate caller recorded in domain history.
type ActorType string

const (
	// ActorUser is a human user.
	ActorUser ActorType = "user"
	// ActorAgent is an Agent acting inside a workspace.
	ActorAgent ActorType = "agent"
	// ActorRoutine is a scheduled routine.
	ActorRoutine ActorType = "routine"
	// ActorMCPClient is an external MCP client.
	ActorMCPClient ActorType = "mcp_client"
	// ActorSystem is an explicit platform system action.
	ActorSystem ActorType = "system"
)

// Workspace is the deployment-preset tenant boundary.
type Workspace struct {
	ID              platform.ID
	Name            string
	Slug            string
	Status          WorkspaceStatus
	DefaultTimezone string
	Settings        json.RawMessage
	Revision        platform.Revision
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// User is a human identity shared across Workspaces.
type User struct {
	ID           platform.ID
	DisplayName  string
	PrimaryEmail *string
	EmailKey     *string
	Timezone     *string
	Locale       string
	Status       UserStatus
	Revision     platform.Revision
	CreatedAt    time.Time
	UpdatedAt    time.Time
	DeletedAt    *time.Time
}

// WorkspaceMember links a User to a Workspace with a role and status.
type WorkspaceMember struct {
	WorkspaceID platform.ID
	UserID      platform.ID
	Role        Role
	Status      MemberStatus
	JoinedAt    time.Time
	UpdatedAt   time.Time
}

// Actor identifies the immediate caller for activities and outbox events.
type Actor struct {
	Type ActorType
	ID   string
}

// Principal is an authenticated workspace actor used by domain operations.
type Principal struct {
	Workspace  Workspace
	User       User
	Membership WorkspaceMember
	Actor      Actor
}

// Valid reports whether the Workspace status is recognized.
func (s WorkspaceStatus) Valid() bool {
	return s == WorkspaceActive || s == WorkspaceDisabled
}

// Valid reports whether the User status is recognized.
func (s UserStatus) Valid() bool {
	return s == UserActive || s == UserDisabled || s == UserDeleted
}

// Valid reports whether the Role is recognized.
func (r Role) Valid() bool {
	switch r {
	case RoleOwner, RoleAdmin, RolePublisher, RoleMember, RoleGuest:
		return true
	default:
		return false
	}
}

// Valid reports whether the membership status is recognized.
func (s MemberStatus) Valid() bool {
	return s == MemberActive || s == MemberSuspended || s == MemberRemoved
}

// Valid reports whether the actor type is recognized.
func (t ActorType) Valid() bool {
	switch t {
	case ActorUser, ActorAgent, ActorRoutine, ActorMCPClient, ActorSystem:
		return true
	default:
		return false
	}
}

// Validate checks actor identity invariants.
func (a Actor) Validate() error {
	if !a.Type.Valid() {
		return platform.NewValidation("actor_type", "invalid", "actor type is not supported")
	}
	if strings.TrimSpace(a.ID) == "" {
		return platform.NewValidation("actor_id", "required", "actor ID is required")
	}
	if !utf8.ValidString(a.ID) || strings.ContainsRune(a.ID, 0) {
		return platform.NewValidation("actor_id", "invalid_text", "actor ID must be valid UTF-8 without NUL")
	}
	if utf8.RuneCountInString(a.ID) > 128 {
		return platform.NewValidation("actor_id", "too_long", "actor ID must be at most 128 characters")
	}
	return nil
}

// Validate checks that a principal represents an active workspace member.
func (p Principal) Validate() error {
	if !p.Workspace.ID.Valid() {
		return platform.NewValidation("workspace_id", "invalid", "workspace ID must be a canonical ULID")
	}
	if !p.Workspace.Status.Valid() || p.Workspace.Status != WorkspaceActive {
		return platform.NewValidation("workspace_id", "inactive", "workspace is not active")
	}
	if !p.User.ID.Valid() {
		return platform.NewValidation("user_id", "invalid", "user ID must be a canonical ULID")
	}
	if p.User.Status != UserActive || p.User.DeletedAt != nil {
		return platform.NewValidation("user_id", "inactive", "user is not active")
	}
	if p.Membership.WorkspaceID != p.Workspace.ID || p.Membership.UserID != p.User.ID {
		return platform.NewValidation("membership", "mismatch", "membership does not match principal workspace and user")
	}
	if p.Membership.Status != MemberActive {
		return platform.NewValidation("membership", "inactive", "workspace membership is not active")
	}
	if !p.Membership.Role.Valid() {
		return platform.NewValidation("membership", "invalid_role", "workspace membership role is not supported")
	}
	return p.Actor.Validate()
}

// WorkspaceID returns the principal's workspace identifier.
func (p Principal) WorkspaceID() platform.ID {
	return p.Workspace.ID
}
