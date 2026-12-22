package platform

import (
	"errors"
	"testing"
)

func TestErrorKinds(t *testing.T) {
	if !errors.Is(NewValidation("title", "required", "title is required"), ErrValidation) {
		t.Fatal("validation error does not match ErrValidation")
	}
	if !errors.Is(NewRevisionConflict(1, 2), ErrRevisionConflict) || !errors.Is(NewRevisionConflict(1, 2), ErrConflict) {
		t.Fatal("revision conflict does not match expected sentinels")
	}
	if !errors.Is(NewInvalidCursor("bad"), ErrInvalidCursor) || !errors.Is(NewInvalidCursor("bad"), ErrValidation) {
		t.Fatal("cursor error does not match expected sentinels")
	}
	if !errors.Is(NewInvalidSort("bad"), ErrInvalidSort) || !errors.Is(NewInvalidSort("bad"), ErrValidation) {
		t.Fatal("sort error does not match expected sentinels")
	}
	if !errors.Is(NewInvalidTransition("open", "done", ""), ErrInvalidTransition) {
		t.Fatal("transition error does not match expected sentinel")
	}
	if !errors.Is(NewForbidden("denied"), ErrForbidden) {
		t.Fatal("forbidden error does not match expected sentinel")
	}
}
