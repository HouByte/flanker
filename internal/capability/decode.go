package capability

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"

	"github.com/HouByte/flanker/internal/platform"
)

// DecodeObject strictly decodes an object-shaped capability input, rejecting unknown fields and trailing data.
func DecodeObject(raw json.RawMessage, dst any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = json.RawMessage(`{}`)
	}
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return platform.NewValidation("input", "invalid", "input must be a JSON object")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		if field, ok := unknownField(err.Error()); ok {
			return platform.NewValidation(field, "unknown_field", "input contains an unknown field")
		}
		return platform.NewValidation("input", "invalid_json", "input must be a valid JSON object")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return platform.NewValidation("input", "invalid_json", "input must contain one JSON object")
	}
	return nil
}

func unknownField(message string) (string, bool) {
	const prefix = "json: unknown field "
	if !strings.HasPrefix(message, prefix) {
		return "", false
	}
	field := strings.Trim(strings.TrimPrefix(message, prefix), `"`)
	if field == "" {
		return "input", true
	}
	return field, true
}
