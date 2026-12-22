package capability

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
)

var capabilityNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// Registry is an immutable lookup of capability descriptors and handlers.
type Registry struct {
	definitions map[string]Definition
	ordered     []string
}

// NewRegistry validates definitions and creates an immutable registry.
func NewRegistry(definitions ...Definition) (*Registry, error) {
	registry := &Registry{definitions: make(map[string]Definition, len(definitions))}
	for _, definition := range definitions {
		descriptor := definition.Descriptor.Clone()
		if err := descriptor.Validate(); err != nil {
			return nil, err
		}
		if definition.Handler == nil {
			return nil, validationError("capability handler is required for " + descriptor.Name)
		}
		if _, exists := registry.definitions[descriptor.Name]; exists {
			return nil, validationError("duplicate capability name " + descriptor.Name)
		}
		registry.definitions[descriptor.Name] = Definition{Descriptor: descriptor, Handler: definition.Handler}
		registry.ordered = append(registry.ordered, descriptor.Name)
	}
	sort.Strings(registry.ordered)
	return registry, nil
}

// Get returns a copy of the named definition.
func (r *Registry) Get(name string) (Definition, bool) {
	if r == nil {
		return Definition{}, false
	}
	definition, ok := r.definitions[name]
	if !ok {
		return Definition{}, false
	}
	definition.Descriptor = definition.Descriptor.Clone()
	return definition, true
}

// Has reports whether name is registered.
func (r *Registry) Has(name string) bool {
	if r == nil {
		return false
	}
	_, ok := r.definitions[name]
	return ok
}

// Descriptors returns immutable copies of all registered descriptors in name order.
func (r *Registry) Descriptors() []Descriptor {
	if r == nil {
		return []Descriptor{}
	}
	descriptors := make([]Descriptor, 0, len(r.ordered))
	for _, name := range r.ordered {
		descriptors = append(descriptors, r.definitions[name].Descriptor.Clone())
	}
	return descriptors
}

// Names returns all registered capability names in lexical order.
func (r *Registry) Names() []string {
	if r == nil {
		return []string{}
	}
	return append([]string(nil), r.ordered...)
}

func validName(name string) bool {
	return capabilityNamePattern.MatchString(name)
}

func validJSONObject(raw json.RawMessage) bool {
	if len(bytes.TrimSpace(raw)) == 0 || !json.Valid(raw) {
		return false
	}
	var object map[string]json.RawMessage
	return json.Unmarshal(raw, &object) == nil && object != nil
}

func cloneBytes(value json.RawMessage) json.RawMessage {
	if value == nil {
		return nil
	}
	return append(json.RawMessage(nil), value...)
}
