package model

import (
	"errors"
	"testing"

	"github.com/HouByte/flanker/internal/platform"
)

func TestReasoningEffortValidation(t *testing.T) {
	for _, raw := range []string{"low", "medium", "high"} {
		effort, err := ParseReasoningEffort(raw)
		if err != nil || effort != ReasoningEffort(raw) {
			t.Fatalf("ParseReasoningEffort(%q) = %q, %v", raw, effort, err)
		}
	}
	_, err := ParseReasoningEffort("max")
	var validation *platform.ValidationError
	if err == nil || !errors.As(err, &validation) {
		t.Fatalf("ParseReasoningEffort(max) error = %v, want validation error", err)
	}
}
