package capability

import "encoding/json"

// OptionalField distinguishes an omitted JSON field from an explicit null or value.
type OptionalField[T any] struct {
	Set    bool
	IsNull bool
	Value  T
}

// UnmarshalJSON records presence and decodes either null or a typed value.
func (o *OptionalField[T]) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		o.IsNull = true
		var zero T
		o.Value = zero
		return nil
	}
	o.IsNull = false
	return json.Unmarshal(data, &o.Value)
}
