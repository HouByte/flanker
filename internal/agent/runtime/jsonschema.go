package runtime

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/eino-contrib/jsonschema"
	orderedmap "github.com/wk8/go-ordered-map/v2"
)

// schemaNode is the supported subset of JSON Schema used by the built-in agent
// output contracts: object, array, string, number, integer, boolean, and null
// with required properties, closed objects, enum, and length bounds.
type schemaNode struct {
	types                []string
	properties           map[string]*schemaNode
	required             []string
	additionalProperties *bool
	items                *schemaNode
	enum                 []any
	minLength            *int
	maxLength            *int
	description          string
	title                string
}

func parseSchema(raw json.RawMessage) (*schemaNode, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("decode schema: %w", err)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil, errors.New("schema must be a JSON object")
	}
	return parseSchemaNode(object)
}

func parseSchemaNode(object map[string]any) (*schemaNode, error) {
	node := &schemaNode{}
	if raw, ok := object["type"]; ok {
		types, err := parseSchemaTypes(raw)
		if err != nil {
			return nil, err
		}
		node.types = types
	}
	if raw, ok := object["properties"]; ok {
		properties, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("schema properties must be an object")
		}
		node.properties = make(map[string]*schemaNode, len(properties))
		for name, value := range properties {
			child, ok := value.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("schema property %s must be an object", name)
			}
			parsed, err := parseSchemaNode(child)
			if err != nil {
				return nil, fmt.Errorf("schema property %s: %w", name, err)
			}
			node.properties[name] = parsed
		}
	}
	if raw, ok := object["required"]; ok {
		required, ok := raw.([]any)
		if !ok {
			return nil, errors.New("schema required must be an array")
		}
		for _, value := range required {
			name, ok := value.(string)
			if !ok {
				return nil, errors.New("schema required entries must be strings")
			}
			node.required = append(node.required, name)
		}
	}
	if raw, ok := object["additionalProperties"]; ok {
		allowed, ok := raw.(bool)
		if !ok {
			return nil, errors.New("schema additionalProperties must be a boolean")
		}
		node.additionalProperties = &allowed
	}
	if raw, ok := object["items"]; ok {
		items, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("schema items must be an object")
		}
		parsed, err := parseSchemaNode(items)
		if err != nil {
			return nil, fmt.Errorf("schema items: %w", err)
		}
		node.items = parsed
	}
	if raw, ok := object["enum"]; ok {
		values, ok := raw.([]any)
		if !ok {
			return nil, errors.New("schema enum must be an array")
		}
		node.enum = values
	}
	if raw, ok := object["minLength"]; ok {
		value, err := parseSchemaInt(raw)
		if err != nil {
			return nil, fmt.Errorf("schema minLength: %w", err)
		}
		node.minLength = &value
	}
	if raw, ok := object["maxLength"]; ok {
		value, err := parseSchemaInt(raw)
		if err != nil {
			return nil, fmt.Errorf("schema maxLength: %w", err)
		}
		node.maxLength = &value
	}
	if raw, ok := object["description"]; ok {
		description, ok := raw.(string)
		if !ok {
			return nil, errors.New("schema description must be a string")
		}
		node.description = description
	}
	if raw, ok := object["title"]; ok {
		title, ok := raw.(string)
		if !ok {
			return nil, errors.New("schema title must be a string")
		}
		node.title = title
	}
	return node, nil
}

func parseSchemaTypes(raw any) ([]string, error) {
	switch value := raw.(type) {
	case string:
		return []string{value}, nil
	case []any:
		types := make([]string, 0, len(value))
		for _, entry := range value {
			name, ok := entry.(string)
			if !ok {
				return nil, errors.New("schema type entries must be strings")
			}
			types = append(types, name)
		}
		return types, nil
	default:
		return nil, errors.New("schema type must be a string or an array of strings")
	}
}

func parseSchemaInt(raw any) (int, error) {
	number, ok := raw.(json.Number)
	if !ok {
		return 0, errors.New("schema length bound must be a number")
	}
	value, err := number.Int64()
	if err != nil {
		return 0, errors.New("schema length bound must be an integer")
	}
	return int(value), nil
}

// validate returns one message per violated constraint of the value.
func (n *schemaNode) validate(value any, path string) []string {
	if n == nil {
		return nil
	}
	var problems []string
	if len(n.types) > 0 && !matchesAnyType(value, n.types) {
		return []string{fmt.Sprintf("%s must be of type %s", path, strings.Join(n.types, " or "))}
	}
	if len(n.enum) > 0 && !matchesEnum(value, n.enum) {
		return []string{fmt.Sprintf("%s must be one of the allowed values", path)}
	}
	if text, ok := value.(string); ok {
		if n.minLength != nil && len([]rune(text)) < *n.minLength {
			problems = append(problems, fmt.Sprintf("%s must be at least %d characters", path, *n.minLength))
		}
		if n.maxLength != nil && len([]rune(text)) > *n.maxLength {
			problems = append(problems, fmt.Sprintf("%s must be at most %d characters", path, *n.maxLength))
		}
	}
	switch typed := value.(type) {
	case map[string]any:
		for _, name := range n.required {
			if _, ok := typed[name]; !ok {
				problems = append(problems, fmt.Sprintf("%s.%s is required", path, name))
			}
		}
		names := make([]string, 0, len(typed))
		for name := range typed {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			child, ok := n.properties[name]
			if !ok {
				if n.additionalProperties != nil && !*n.additionalProperties {
					problems = append(problems, fmt.Sprintf("%s.%s is not allowed", path, name))
				}
				continue
			}
			problems = append(problems, child.validate(typed[name], path+"."+name)...)
		}
	case []any:
		if n.items != nil {
			for index, item := range typed {
				problems = append(problems, n.items.validate(item, fmt.Sprintf("%s[%d]", path, index))...)
			}
		}
	}
	return problems
}

func matchesAnyType(value any, types []string) bool {
	for _, name := range types {
		if matchesType(value, name) {
			return true
		}
	}
	return false
}

func matchesType(value any, name string) bool {
	switch name {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	case "number":
		switch typed := value.(type) {
		case json.Number:
			_, err := typed.Float64()
			return err == nil
		case float64:
			return true
		default:
			return false
		}
	case "integer":
		switch typed := value.(type) {
		case json.Number:
			_, err := typed.Int64()
			return err == nil
		case float64:
			return typed == float64(int64(typed))
		default:
			return false
		}
	default:
		return false
	}
}

func matchesEnum(value any, allowed []any) bool {
	for _, candidate := range allowed {
		if fmt.Sprintf("%v", candidate) == fmt.Sprintf("%v", value) {
			return true
		}
	}
	return false
}

// toEino converts the parsed schema into the model-facing JSON Schema.
func (n *schemaNode) toEino() *jsonschema.Schema {
	if n == nil {
		return nil
	}
	out := &jsonschema.Schema{
		Title:       n.title,
		Description: n.description,
		Required:    append([]string(nil), n.required...),
		Enum:        append([]any(nil), n.enum...),
	}
	switch len(n.types) {
	case 0:
	case 1:
		out.Type = n.types[0]
	default:
		out.TypeEnhanced = append([]string(nil), n.types...)
	}
	if len(n.properties) > 0 {
		out.Properties = orderedmap.New[string, *jsonschema.Schema]()
		names := make([]string, 0, len(n.properties))
		for name := range n.properties {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			out.Properties.Set(name, n.properties[name].toEino())
		}
	}
	if n.items != nil {
		out.Items = n.items.toEino()
	}
	if n.additionalProperties != nil {
		if *n.additionalProperties {
			out.AdditionalProperties = jsonschema.TrueSchema
		} else {
			out.AdditionalProperties = jsonschema.FalseSchema
		}
	}
	if n.minLength != nil {
		value := uint64(*n.minLength)
		out.MinLength = &value
	}
	if n.maxLength != nil {
		value := uint64(*n.maxLength)
		out.MaxLength = &value
	}
	return out
}
