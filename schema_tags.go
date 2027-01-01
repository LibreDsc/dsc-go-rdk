package dsc

import (
	"fmt"
	"reflect"
	"strings"
)

// Options of the `dsc` struct tag. A field can combine several of them with
// commas, as in `dsc:"optional,readOnly"`. Option names are matched without
// regard to case.
const (
	// tagRequired forces the property into the schema's required list.
	tagRequired = "required"
	// tagOptional keeps the property out of the required list.
	tagOptional = "optional"
	// tagReadOnly marks a property the resource reports but never accepts as
	// desired state (the JSON Schema readOnly keyword).
	tagReadOnly = "readOnly"
	// tagWriteOnly marks a property the resource accepts but never returns
	// (the JSON Schema writeOnly keyword).
	tagWriteOnly = "writeOnly"
	// tagOpenEnum turns the field's enum tag into an open enumeration: the
	// known values are documented, any value of the base type validates.
	tagOpenEnum = "openEnum"
)

// dscTagOptions lists the valid options in the order error messages show.
var dscTagOptions = []string{tagRequired, tagOptional, tagReadOnly, tagWriteOnly, tagOpenEnum}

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
	// ReadOnly is true for the readOnly option of the `dsc` struct tag.
	ReadOnly bool
	// WriteOnly is true for the writeOnly option of the `dsc` struct tag.
	WriteOnly bool
	// OpenEnum is true for the openEnum option of the `dsc` struct tag.
	OpenEnum bool
}

// parseFieldInfo reads the json, description, enum, and dsc struct tags of a
// field. It returns an error for a dsc tag that names an unknown option or
// combines options that contradict each other.
func parseFieldInfo(field reflect.StructField) (fieldInfo, error) {
	info := fieldInfo{Name: field.Name}

	if !field.IsExported() {
		info.Skip = true
		return info, nil
	}

	jsonTag := field.Tag.Get("json")
	if jsonTag == "-" {
		info.Skip = true
		return info, nil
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
		for v := range strings.SplitSeq(enum, ",") {
			info.Enum = append(info.Enum, strings.TrimSpace(v))
		}
	}

	if err := info.applyDscTag(field.Tag.Get("dsc")); err != nil {
		return info, err
	}
	return info, nil
}

// applyDscTag parses the comma-separated option list of a `dsc` struct tag.
func (f *fieldInfo) applyDscTag(tag string) error {
	for raw := range strings.SplitSeq(tag, ",") {
		option := strings.TrimSpace(raw)
		switch {
		case option == "":
			// an empty tag or a stray comma carries no option
		case strings.EqualFold(option, tagRequired), strings.EqualFold(option, tagOptional):
			override := strings.ToLower(option)
			if f.RequiredOverride != "" && f.RequiredOverride != override {
				return fmt.Errorf("dsc tag %q combines %s and %s", tag, tagRequired, tagOptional)
			}
			f.RequiredOverride = override
		case strings.EqualFold(option, tagReadOnly):
			f.ReadOnly = true
		case strings.EqualFold(option, tagWriteOnly):
			f.WriteOnly = true
		case strings.EqualFold(option, tagOpenEnum):
			f.OpenEnum = true
		default:
			return fmt.Errorf("unknown dsc tag option %q (valid options: %s)", option, strings.Join(dscTagOptions, ", "))
		}
	}
	if f.ReadOnly && f.WriteOnly {
		return fmt.Errorf("dsc tag %q combines %s and %s", tag, tagReadOnly, tagWriteOnly)
	}
	if f.OpenEnum && len(f.Enum) == 0 {
		return fmt.Errorf("dsc tag option %s needs an enum tag that lists the known values", tagOpenEnum)
	}
	return nil
}

// required decides whether the field goes into the schema's required list.
// Default rule: tagged, not omitempty, and not a pointer. The dsc struct tag
// overrides in either direction.
func (f fieldInfo) required(isPointer bool) bool {
	switch f.RequiredOverride {
	case tagRequired:
		return true
	case tagOptional:
		return false
	}
	return f.HasTag && !f.OmitEmpty && !isPointer
}
