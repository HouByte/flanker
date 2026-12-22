package fault

import (
	"errors"
	"fmt"
	"testing"
)

func TestWrapNil(t *testing.T) {
	if err := Wrap(nil, "load"); err != nil {
		t.Fatalf("Wrap(nil) = %v, want nil", err)
	}
}

func TestWrapPreservesCause(t *testing.T) {
	cause := errors.New("missing file")
	err := Wrap(cause, "load config")

	if got, want := err.Error(), "load config: missing file"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
	if !errors.Is(err, cause) {
		t.Fatal("wrapped error does not match its cause")
	}

	var wrapped *Error
	if !errors.As(err, &wrapped) {
		t.Fatal("wrapped error is not *Error")
	}
	if wrapped.Op != "load config" {
		t.Fatalf("Op = %q, want %q", wrapped.Op, "load config")
	}
}

func TestErrorWithoutOperation(t *testing.T) {
	err := &Error{Err: fmt.Errorf("boom")}
	if got, want := err.Error(), "boom"; got != want {
		t.Fatalf("Error() = %q, want %q", got, want)
	}
}
