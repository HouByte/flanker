package capability

import "encoding/json"

// ObjectSchema builds a closed JSON object schema for capability metadata.
func ObjectSchema(properties map[string]any, required ...string) json.RawMessage {
	object := map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"properties":           properties,
	}
	if len(required) > 0 {
		object["required"] = required
	}
	encoded, _ := json.Marshal(object)
	return encoded
}

// StringSchema returns a JSON string schema.
func StringSchema() map[string]any { return map[string]any{"type": "string"} }

// NullableStringSchema returns a JSON string-or-null schema.
func NullableStringSchema() map[string]any {
	return map[string]any{"type": []string{"string", "null"}}
}

// BooleanSchema returns a JSON boolean schema.
func BooleanSchema() map[string]any { return map[string]any{"type": "boolean"} }

// IntegerSchema returns a JSON integer schema.
func IntegerSchema() map[string]any { return map[string]any{"type": "integer"} }

// NullableIntegerSchema returns a JSON integer-or-null schema.
func NullableIntegerSchema() map[string]any {
	return map[string]any{"type": []string{"integer", "null"}}
}

// ArraySchema returns a JSON array schema with the supplied item schema.
func ArraySchema(items any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

// EnumSchema returns a JSON string schema constrained to values.
func EnumSchema(values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values}
}

// AnySchema returns an unconstrained JSON schema placeholder.
func AnySchema() map[string]any { return map[string]any{} }
