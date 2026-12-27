package identity

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/HouByte/flanker/internal/platform"
)

// UserStatus is the lifecycle state of a User.
type UserStatus string

const (
	// UserActive allows normal user access.
	UserActive UserStatus = "active"
	// UserDisabled blocks sign-in and new commands.
	UserDisabled UserStatus = "disabled"
	// UserDeleted marks a soft-deleted user.
	UserDeleted UserStatus = "deleted"
)

// ActorType identifies the immediate caller recorded in domain history.
type ActorType string

const (
	// ActorUser is a human user.
	ActorUser ActorType = "user"
	// ActorAgent is an Agent acting through the platform.
	ActorAgent ActorType = "agent"
	// ActorRoutine is a scheduled routine.
	ActorRoutine ActorType = "routine"
	// ActorMCPClient is an external MCP client.
	ActorMCPClient ActorType = "mcp_client"
	// ActorSystem is an explicit platform system action.
	ActorSystem ActorType = "system"
)

// User is the local human identity in this deployment.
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

// Actor identifies the immediate caller for activities and outbox events.
type Actor struct {
	Type ActorType
	ID   string
}

// Principal is an authenticated actor used by domain operations.
type Principal struct {
	User  User
	Actor Actor
}

// Valid reports whether the User status is recognized.
func (s UserStatus) Valid() bool {
	return s == UserActive || s == UserDisabled || s == UserDeleted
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

// Validate checks that a principal represents an active user.
func (p Principal) Validate() error {
	if !p.User.ID.Valid() {
		return platform.NewValidation("user_id", "invalid", "user ID must be a canonical ULID")
	}
	if p.User.Status != UserActive || p.User.DeletedAt != nil {
		return platform.NewValidation("user_id", "inactive", "user is not active")
	}
	return p.Actor.Validate()
}
