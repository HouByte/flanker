package eventstream

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"strings"

	"github.com/HouByte/flanker/internal/outbox"
	"github.com/HouByte/flanker/internal/platform"
)

const cursorVersion = 3

// Cursor identifies a position in the outbox commit sequence.
type Cursor struct {
	Sequence int64
}

type cursorPayload struct {
	Version  int   `json:"v"`
	Sequence int64 `json:"s"`
}

// Valid reports whether c references a positive outbox row sequence.
func (c Cursor) Valid() bool {
	return c.Sequence > 0
}

// CompareCursors compares two positions by outbox row sequence.
func CompareCursors(left, right Cursor) int {
	if left.Sequence < right.Sequence {
		return -1
	}
	if left.Sequence > right.Sequence {
		return 1
	}
	return 0
}

// CursorForEvent derives the stable cursor position for an outbox event loaded from SQLite.
func CursorForEvent(event outbox.Event) (Cursor, error) {
	if event.Sequence <= 0 {
		return Cursor{}, platform.NewValidation("sequence", "invalid", "event sequence must be positive")
	}
	return Cursor{Sequence: event.Sequence}, nil
}

// EncodeCursor returns an opaque base64url cursor token.
func EncodeCursor(cursor Cursor) (string, error) {
	if !cursor.Valid() {
		return "", platform.NewValidation("cursor", "invalid", "cursor is invalid")
	}
	payload := cursorPayload{
		Version:  cursorVersion,
		Sequence: cursor.Sequence,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", platform.NewValidation("cursor", "invalid", "cursor could not be encoded")
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

// DecodeCursor decodes an opaque v3 cursor.
func DecodeCursor(raw string) (Cursor, error) {
	if strings.TrimSpace(raw) == "" {
		return Cursor{}, platform.NewInvalidCursor("cursor is required")
	}
	decoded, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return Cursor{}, platform.NewInvalidCursor("cursor is not valid base64url")
	}
	var payload cursorPayload
	decoder := json.NewDecoder(bytes.NewReader(decoded))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&payload); err != nil {
		return Cursor{}, platform.NewInvalidCursor("cursor payload is invalid")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return Cursor{}, platform.NewInvalidCursor("cursor payload has trailing data")
	}
	if payload.Version != cursorVersion || payload.Sequence <= 0 {
		return Cursor{}, platform.NewInvalidCursor("cursor version or sequence is invalid")
	}
	return Cursor{Sequence: payload.Sequence}, nil
}

// MaxBatchCursor returns the highest batch cursor in a dispatcher or sync batch set.
func MaxBatchCursor(batches []Batch) string {
	var maximum Cursor
	found := false
	for _, batch := range batches {
		if batch.Cursor == "" {
			continue
		}
		cursor, err := DecodeCursor(batch.Cursor)
		if err != nil {
			continue
		}
		if !found || CompareCursors(cursor, maximum) > 0 {
			maximum = cursor
			found = true
		}
	}
	if !found {
		return ""
	}
	encoded, err := EncodeCursor(maximum)
	if err != nil {
		return ""
	}
	return encoded
}
