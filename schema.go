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
// tagged without omitempty (and not pointers) are required; `description:"..."`
// and `enum:"a,b,c"` tags annotate properties; embedded structs are flattened
// (embedding [ExistProperty] yields the canonical _exist property with
// default true); nested structs are inlined recursively, with an error on
// cyclic types; a [SecureString] field accepts a string or the engine's
// secure wrapper object and is marked writeOnly.
//
// The `dsc` struct tag takes a comma-separated list of options, as in
// `dsc:"optional,readOnly"`:
//
//   - required, optional: override whether the property is required;
//   - readOnly: the resource reports the property but never accepts it as
//     desired state (emits readOnly);
//   - writeOnly: the resource accepts the property but never returns it
//     (emits writeOnly);
//   - openEnum: the enum tag lists the known values without rejecting others
//     (see below).
//
// An enum tag normally emits a closed enum. The DSC engine validates every
// state a resource returns against this schema, so a closed enum on a value
// that comes from a service makes get and export fail as soon as the service
// adds a value. For such properties combine the enum tag with the openEnum
// option: the schema then documents the known values for editors but accepts
// any value of the property's type. On a list property the enum applies to
// the list items.
//
// When T (or *T) implements [ExportNamer], the schema also declares the
// canonical read-only _name property that export output carries.
//
// An unknown or contradictory dsc tag option is an error.
//
// [NewResource] generates the schema the same way and, for a resource with a
// test operation, adds the canonical read-only _inDesiredState property that
// test output carries.
func GenerateSchema[T any](opts SchemaOptions) (map[string]any, error) {
	var zero T
	return GenerateSchemaForType(reflect.TypeOf(zero), opts)
}

// GenerateSchemaForType is the non-generic form of [GenerateSchema] for
// callers holding a reflect.Type.
func GenerateSchemaForType(t reflect.Type, opts SchemaOptions) (map[string]any, error) {
	return generateSchema(t, opts, false)
}

// generateSchema builds the instance schema. withTest declares the canonical
// _inDesiredState property: the engine requires it in the schema of every
// resource whose manifest has a test method, because it validates the test
// output, which carries the property, against the schema.
func generateSchema(t reflect.Type, opts SchemaOptions, withTest bool) (map[string]any, error) {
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

	if implementsExportNamer(t) {
		if _, declared := props[nameProperty]; !declared {
			props[nameProperty] = map[string]any{
				"type":        "string",
				"description": "The name of the exported instance. Only the export operation returns it.",
				"readOnly":    true,
			}
		}
	}
	if withTest {
		if _, declared := props[inDesiredStateProperty]; !declared {
			props[inDesiredStateProperty] = map[string]any{
				"type":        []string{"boolean", "null"},
				"description": "Indicates whether the instance is in the desired state. Only the test operation returns it.",
				"readOnly":    true,
			}
		}
	}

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

var (
	existPropertyType = reflect.TypeFor[ExistProperty]()
	secureStringType  = reflect.TypeFor[SecureString]()
	exportNamerType   = reflect.TypeFor[ExportNamer]()
)

// implementsExportNamer reports whether the struct type t, or a pointer to
// it, implements [ExportNamer].
func implementsExportNamer(t reflect.Type) bool {
	return t.Implements(exportNamerType) || reflect.PointerTo(t).Implements(exportNamerType)
}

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

		info, err := parseFieldInfo(field)
		if err != nil {
			return fmt.Errorf("dsc: field %s.%s: %w", t.Name(), field.Name, err)
		}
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
		if err := annotateProperty(propSchema, info, holdsSecureString(field.Type)); err != nil {
			return fmt.Errorf("dsc: field %s.%s: %w", t.Name(), field.Name, err)
		}

		props[info.Name] = propSchema
		if info.required(field.Type.Kind() == reflect.Pointer) {
			*required = append(*required, info.Name)
		}
	}
	return nil
}

// holdsSecureString reports whether t is a [SecureString], a pointer to one,
// or a list of them.
func holdsSecureString(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Array {
		t = t.Elem()
	}
	return t == secureStringType
}

// annotateProperty applies the enum tag and the readOnly, writeOnly, and
// openEnum options of the dsc tag to a property schema.
func annotateProperty(propSchema map[string]any, info fieldInfo, secure bool) error {
	if secure {
		// A secure string is any secret the caller provides and the resource
		// never returns; neither a value list nor readOnly can apply to it.
		if len(info.Enum) > 0 {
			return fmt.Errorf("an enum tag cannot be used on a SecureString")
		}
		if info.ReadOnly {
			return fmt.Errorf("dsc tag option %s cannot be used on a SecureString, which is always %s", tagReadOnly, tagWriteOnly)
		}
	}
	if info.ReadOnly {
		propSchema["readOnly"] = true
	}
	if info.WriteOnly {
		propSchema["writeOnly"] = true
	}
	if len(info.Enum) == 0 {
		return nil
	}

	target := enumTarget(propSchema)
	if !info.OpenEnum {
		target["enum"] = info.Enum
		return nil
	}
	// An open enumeration: the first branch documents the known values for
	// editors and other tooling, the second accepts any value of the base
	// type, so a value the list does not know yet still validates.
	anyValue := map[string]any{}
	if baseType, ok := target["type"]; ok {
		anyValue["type"] = baseType
	}
	target["anyOf"] = []any{
		map[string]any{"enum": info.Enum},
		anyValue,
	}
	return nil
}

// enumTarget returns the schema an enum tag constrains: the items schema for
// a list of scalar values, otherwise the property schema itself.
func enumTarget(propSchema map[string]any) map[string]any {
	if propSchema["type"] != "array" {
		return propSchema
	}
	items, ok := propSchema["items"].(map[string]any)
	if !ok {
		return propSchema
	}
	if itemType, _ := items["type"].(string); itemType == "object" || itemType == "array" {
		return propSchema
	}
	return items
}

// schemaForType maps a Go type to a JSON Schema fragment.
func schemaForType(t reflect.Type, visiting map[reflect.Type]bool) (map[string]any, error) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t == secureStringType {
		return secureStringSchema(), nil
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
