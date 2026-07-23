package dsc

import (
	"reflect"
	"strings"
)

// fieldInfo is the parsed view of one struct field relevant to schema
// generation.
type fieldInfo struct {
	// Name is the JSON property name (json tag name, or the Go field name
	// when untagged).
	Name string
	// Skip is true for unexported fields and json:"-".
	Skip bool
	// HasTag is true when the field carries a json tag with a name.
	HasTag bool
	// OmitEmpty is true when the json tag contains omitempty.
	OmitEmpty bool
	// Description from the `description` struct tag, if any.
	Description string
	// Enum values from the `enum:"a,b,c"` struct tag, if any.
	Enum []string
	// RequiredOverride: "" (none), "required", or "optional" from the
	// `dsc` struct tag.
	RequiredOverride string
}

func parseFieldInfo(field reflect.StructField) fieldInfo {
	info := fieldInfo{Name: field.Name}

	if !field.IsExported() {
		info.Skip = true
		return info
	}

	jsonTag := field.Tag.Get("json")
	if jsonTag == "-" {
		info.Skip = true
		return info
	}
	if jsonTag != "" {
		parts := strings.Split(jsonTag, ",")
		if parts[0] != "" {
			info.Name = parts[0]
			info.HasTag = true
		}
		for _, opt := range parts[1:] {
			if opt == "omitempty" {
				info.OmitEmpty = true
			}
		}
	}

	info.Description = field.Tag.Get("description")

	if enum := field.Tag.Get("enum"); enum != "" {
		for _, v := range strings.Split(enum, ",") {
			info.Enum = append(info.Enum, strings.TrimSpace(v))
		}
	}

	switch field.Tag.Get("dsc") {
	case "required":
		info.RequiredOverride = "required"
	case "optional":
		info.RequiredOverride = "optional"
	}

	return info
}

// required decides whether the field goes into the schema's required list.
// Default rule: tagged, not omitempty, and not a pointer. The dsc struct tag
// overrides in either direction.
func (f fieldInfo) required(isPointer bool) bool {
	switch f.RequiredOverride {
	case "required":
		return true
	case "optional":
		return false
	}
	return f.HasTag && !f.OmitEmpty && !isPointer
}
