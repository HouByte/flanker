package eventstream

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

func TestCursorV2UsesWorkspaceAndSequence(t *testing.T) {
	workspaceID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	otherWorkspace := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAW")
	cursor := Cursor{WorkspaceID: workspaceID, Sequence: 42}
	encoded, err := EncodeCursor(cursor)
	if err != nil {
		t.Fatalf("EncodeCursor() error = %v", err)
	}
	decoded, err := DecodeCursor(encoded, workspaceID)
	if err != nil {
		t.Fatalf("DecodeCursor() error = %v", err)
	}
	if decoded != cursor {
		t.Fatalf("decoded cursor = %+v, want %+v", decoded, cursor)
	}
	if _, err := DecodeCursor(encoded, otherWorkspace); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("cross-workspace cursor error = %v, want invalid cursor", err)
	}

	event := outbox.Event{
		ID:          platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAX"),
		WorkspaceID: &workspaceID,
		Sequence:    7,
	}
	eventCursor, err := CursorForEvent(event)
	if err != nil || eventCursor.Sequence != 7 || eventCursor.WorkspaceID != workspaceID {
		t.Fatalf("CursorForEvent() = %+v, err = %v", eventCursor, err)
	}

	legacyPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"w":"01ARZ3NDEKTSV4RRFFQ69G5FAV","t":1,"e":"01ARZ3NDEKTSV4RRFFQ69G5FAX"}`))
	if _, err := DecodeCursorUnscoped(legacyPayload); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("legacy cursor error = %v, want invalid cursor", err)
	}
}

func TestMaxBatchCursorUsesHighestSequence(t *testing.T) {
	workspaceID := platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
	low, _ := EncodeCursor(Cursor{WorkspaceID: workspaceID, Sequence: 3})
	high, _ := EncodeCursor(Cursor{WorkspaceID: workspaceID, Sequence: 9})
	if got := MaxBatchCursor([]Batch{{Cursor: low}, {Cursor: high}}); got != high {
		t.Fatalf("MaxBatchCursor() = %q, want %q", got, high)
	}
}
