package identity

import (
	"errors"
	"testing"
	"time"

	"github.com/HouByte/flanker/internal/platform"
)

func validPrincipal() Principal {
	userID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAW")
	now := platform.NormalizeTime(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
	return Principal{
		User: User{
			ID: userID, DisplayName: "Local User", Locale: "zh-CN", Status: UserActive,
			Revision: platform.InitialRevision, CreatedAt: now, UpdatedAt: now,
		},
		Actor: Actor{Type: ActorUser, ID: userID.String()},
	}
}

func TestPrincipalValidation(t *testing.T) {
	principal := validPrincipal()
	if err := principal.Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	principal.User.Status = UserDisabled
	if err := principal.Validate(); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Validate() error = %v, want validation error", err)
	}
}

func TestActorValidation(t *testing.T) {
	if err := (Actor{Type: ActorUser, ID: "user-1"}).Validate(); err != nil {
		t.Fatalf("Validate() error = %v", err)
	}
	if err := (Actor{Type: ActorType("reviewer"), ID: "user-1"}).Validate(); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Validate() error = %v, want validation error", err)
	}
	if err := (Actor{Type: ActorUser, ID: "  "}).Validate(); !errors.Is(err, platform.ErrValidation) {
		t.Fatalf("Validate() error = %v, want validation error", err)
	}
}
