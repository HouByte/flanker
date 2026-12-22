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

const cursorVersion = 2

// Cursor identifies a position in one workspace's outbox commit sequence.
type Cursor struct {
	WorkspaceID platform.ID
	Sequence    int64
}

type cursorPayload struct {
	Version     int    `json:"v"`
	WorkspaceID string `json:"w"`
	Sequence    int64  `json:"s"`
}

// Valid reports whether c references a positive outbox row sequence in a workspace.
func (c Cursor) Valid() bool {
	return c.WorkspaceID.Valid() && c.Sequence > 0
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
	if event.WorkspaceID == nil {
		return Cursor{}, platform.NewValidation("cursor", "workspace_required", "cursor requires a workspace event")
	}
	if event.Sequence <= 0 {
		return Cursor{}, platform.NewValidation("sequence", "invalid", "event sequence must be positive")
	}
	return Cursor{WorkspaceID: *event.WorkspaceID, Sequence: event.Sequence}, nil
}

// EncodeCursor returns an opaque base64url cursor token.
func EncodeCursor(cursor Cursor) (string, error) {
	if !cursor.Valid() {
		return "", platform.NewValidation("cursor", "invalid", "cursor is invalid")
	}
	payload := cursorPayload{
		Version:     cursorVersion,
		WorkspaceID: cursor.WorkspaceID.String(),
		Sequence:    cursor.Sequence,
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		return "", platform.NewValidation("cursor", "invalid", "cursor could not be encoded")
	}
	return base64.RawURLEncoding.EncodeToString(encoded), nil
}

// DecodeCursor decodes an opaque v2 cursor and validates its workspace.
func DecodeCursor(raw string, expectedWorkspace platform.ID) (Cursor, error) {
	cursor, err := DecodeCursorUnscoped(raw)
	if err != nil {
		return Cursor{}, err
	}
	if !expectedWorkspace.Valid() || cursor.WorkspaceID != expectedWorkspace {
		return Cursor{}, platform.NewInvalidCursor("cursor does not belong to the current workspace")
	}
	return cursor, nil
}

// DecodeCursorUnscoped decodes a cursor without checking the expected workspace.
func DecodeCursorUnscoped(raw string) (Cursor, error) {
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
	workspaceID, err := platform.ParseID(payload.WorkspaceID)
	if err != nil {
		return Cursor{}, platform.NewInvalidCursor("cursor workspace ID is invalid")
	}
	return Cursor{WorkspaceID: workspaceID, Sequence: payload.Sequence}, nil
}

// MaxBatchCursor returns the highest batch cursor in a dispatcher or sync batch set.
func MaxBatchCursor(batches []Batch) string {
	var maximum Cursor
	found := false
	for _, batch := range batches {
		if batch.Cursor == "" {
			continue
		}
		cursor, err := DecodeCursorUnscoped(batch.Cursor)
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
