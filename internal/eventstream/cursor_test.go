package eventstream

import (
	"encoding/base64"
	"errors"
	"testing"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

func TestCursorV3UsesSequence(t *testing.T) {
	cursor := Cursor{Sequence: 42}
	encoded, err := EncodeCursor(cursor)
	if err != nil {
		t.Fatalf("EncodeCursor() error = %v", err)
	}
	decoded, err := DecodeCursor(encoded)
	if err != nil {
		t.Fatalf("DecodeCursor() error = %v", err)
	}
	if decoded != cursor {
		t.Fatalf("decoded cursor = %+v, want %+v", decoded, cursor)
	}

	event := outbox.Event{ID: platform.ID("01ARZ3NDEKTSV4RRFFQ69G5FAX"), Sequence: 7}
	eventCursor, err := CursorForEvent(event)
	if err != nil || eventCursor.Sequence != 7 {
		t.Fatalf("CursorForEvent() = %+v, err = %v", eventCursor, err)
	}

	legacyPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"v":1,"w":"01ARZ3NDEKTSV4RRFFQ69G5FAV","t":1,"e":"01ARZ3NDEKTSV4RRFFQ69G5FAX"}`))
	if _, err := DecodeCursor(legacyPayload); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("legacy cursor error = %v, want invalid cursor", err)
	}
}

func TestMaxBatchCursorUsesHighestSequence(t *testing.T) {
	low, _ := EncodeCursor(Cursor{Sequence: 3})
	high, _ := EncodeCursor(Cursor{Sequence: 9})
	if got := MaxBatchCursor([]Batch{{Cursor: low}, {Cursor: high}}); got != high {
		t.Fatalf("MaxBatchCursor() = %q, want %q", got, high)
	}
}
