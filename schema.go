package dsc

import (
	"fmt"
	"reflect"
	"sort"
)

// SchemaOptions customizes generated instance schemas.
type SchemaOptions struct {
	// Descriptions maps JSON property names to descriptions, for properties
	// on types you cannot tag (e.g. structs from an external SDK). The
	// `description` struct tag takes precedence.
	Descriptions map[string]string

	// SchemaDescription is the top-level description of the schema document.
	SchemaDescription string

	// AllowAdditionalProperties leaves additionalProperties unset instead of
	// the default false.
	AllowAdditionalProperties bool

	// Overrides, when set, is called with the fully generated schema document
	// for arbitrary post-processing.
	Overrides func(schema map[string]any)
}

// GenerateSchema builds a JSON Schema (draft 2020-12) document describing T,
// the resource's instance state struct.
//
// Rules: exported fields become properties named by their json tag; fields
// tagged without omitempty (and not pointers) are required, overridable per
// field with `dsc:"required"` or `dsc:"optional"`; `description:"..."` and
// `enum:"a,b,c"` tags annotate properties; embedded structs are flattened
// (embedding [ExistProperty] yields the canonical _exist property with
// default true); nested structs are inlined recursively, with an error on
// cyclic types.
func GenerateSchema[T any](opts SchemaOptions) (map[string]any, error) {
	var zero T
	return GenerateSchemaForType(reflect.TypeOf(zero), opts)
}

// GenerateSchemaForType is the non-generic form of [GenerateSchema] for
// callers holding a reflect.Type.
func GenerateSchemaForType(t reflect.Type, opts SchemaOptions) (map[string]any, error) {
	if t == nil {
		return nil, fmt.Errorf("dsc: cannot generate a schema for a nil type")
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("dsc: schema type must be a struct, got %s", t.Kind())
	}

	props := make(map[string]any)
	var required []string
	if err := addStructFields(t, opts, props, &required, map[reflect.Type]bool{}); err != nil {
		return nil, err
	}
	sort.Strings(required)

	schema := map[string]any{
		"$schema":    "https://json-schema.org/draft/2020-12/schema",
		"type":       "object",
		"properties": props,
	}
	if opts.SchemaDescription != "" {
		schema["description"] = opts.SchemaDescription
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	if !opts.AllowAdditionalProperties {
		schema["additionalProperties"] = false
	}
	if opts.Overrides != nil {
		opts.Overrides(schema)
	}
	return schema, nil
}

var existPropertyType = reflect.TypeOf(ExistProperty{})

// addStructFields walks t's fields, flattening embedded structs, and fills
// props/required. visiting guards against cyclic embedding.
func addStructFields(t reflect.Type, opts SchemaOptions, props map[string]any, required *[]string, visiting map[reflect.Type]bool) error {
	if visiting[t] {
		return fmt.Errorf("dsc: cyclic type %s in schema generation", t)
	}
	visiting[t] = true
	defer delete(visiting, t)

	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)

		if field.Anonymous {
			ft := field.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft == existPropertyType {
				props["_exist"] = map[string]any{
					"type":        "boolean",
					"description": "Indicates whether the instance should exist.",
					"default":     true,
				}
				continue
			}
			if ft.Kind() == reflect.Struct && field.Tag.Get("json") == "" {
				if err := addStructFields(ft, opts, props, required, visiting); err != nil {
					return err
				}
				continue
			}
		}

		info := parseFieldInfo(field)
		if info.Skip {
			continue
		}

		propSchema, err := schemaForType(field.Type, visiting)
		if err != nil {
			return fmt.Errorf("dsc: field %s.%s: %w", t.Name(), field.Name, err)
		}

		if info.Description != "" {
			propSchema["description"] = info.Description
		} else if desc, ok := opts.Descriptions[info.Name]; ok {
			propSchema["description"] = desc
		}
		if len(info.Enum) > 0 {
			propSchema["enum"] = info.Enum
		}

		props[info.Name] = propSchema
		if info.required(field.Type.Kind() == reflect.Pointer) {
			*required = append(*required, info.Name)
		}
	}
	return nil
}

// schemaForType maps a Go type to a JSON Schema fragment.
func schemaForType(t reflect.Type, visiting map[reflect.Type]bool) (map[string]any, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	schema := make(map[string]any)
	switch t.Kind() {
	case reflect.Struct:
		if visiting[t] {
			return nil, fmt.Errorf("cyclic type %s", t)
		}
		schema["type"] = "object"
		props := make(map[string]any)
		var required []string
		if err := addStructFields(t, SchemaOptions{}, props, &required, visiting); err != nil {
			return nil, err
		}
		sort.Strings(required)
		schema["properties"] = props
		if len(required) > 0 {
			schema["required"] = required
		}

	case reflect.Slice, reflect.Array:
		schema["type"] = "array"
		items, err := schemaForType(t.Elem(), visiting)
		if err != nil {
			return nil, err
		}
		schema["items"] = items

	case reflect.Map:
		schema["type"] = "object"
		additional, err := schemaForType(t.Elem(), visiting)
		if err != nil {
			return nil, err
		}
		schema["additionalProperties"] = additional

	case reflect.String:
		schema["type"] = "string"

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		schema["type"] = "integer"

	case reflect.Float32, reflect.Float64:
		schema["type"] = "number"

	case reflect.Bool:
		schema["type"] = "boolean"

	case reflect.Interface:
		// any: no type constraint

	default:
		return nil, fmt.Errorf("unsupported kind %s", t.Kind())
	}
	return schema, nil
}
