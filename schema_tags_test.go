package dsc

import (
	"context"
	"reflect"
	"strings"
	"testing"
)

type tagNested struct {
	ID    string `json:"id,omitempty" dsc:"readOnly"`
	State string `json:"state,omitempty" enum:"RUNNING,STOPPED" dsc:"openEnum"`
	Tier  string `json:"tier,omitempty" enum:"basic,premium"`
}

type tagSubject struct {
	ExistProperty
	Name     string      `json:"name"`
	ID       string      `json:"id,omitempty" description:"Assigned by the service." dsc:"readOnly"`
	Seed     string      `json:"seed,omitempty" dsc:"writeOnly"`
	Created  string      `json:"created" dsc:"optional,readOnly"`
	Spaced   string      `json:"spaced" dsc:" optional , readOnly "`
	Cased    string      `json:"cased" dsc:"OPTIONAL,ReadOnly"`
	Forced   string      `json:"forced,omitempty" dsc:"readOnly,required"`
	Mode     string      `json:"mode,omitempty" enum:"ISOLATED,OPEN" dsc:"openEnum"`
	Strict   string      `json:"strict,omitempty" enum:"on,off"`
	Level    int         `json:"level,omitempty" enum:"1,2" dsc:"openEnum"`
	Kinds    []string    `json:"kinds,omitempty" enum:"a,b" dsc:"openEnum"`
	Flags    []string    `json:"flags,omitempty" enum:"x,y"`
	Anything any         `json:"anything,omitempty" enum:"one,two" dsc:"openEnum"`
	Pointer  *string     `json:"pointer,omitempty" enum:"p,q" dsc:"openEnum,readOnly"`
	Nested   tagNested   `json:"nested" dsc:"optional"`
	List     []tagNested `json:"list,omitempty"`
	Plain    string      `json:"plain,omitempty"`
	Empty    string      `json:"empty,omitempty" dsc:""`
	Comma    string      `json:"comma,omitempty" dsc:"readOnly,"`
}

func tagProps(t *testing.T) (map[string]any, map[string]any) {
	t.Helper()
	schema := mustSchema[tagSubject](t, SchemaOptions{})
	return schema, schema["properties"].(map[string]any)
}

func prop(t *testing.T, props map[string]any, name string) map[string]any {
	t.Helper()
	p, ok := props[name].(map[string]any)
	if !ok {
		t.Fatalf("property %q missing", name)
	}
	return p
}

func TestDscTagReadOnlyAndWriteOnly(t *testing.T) {
	_, props := tagProps(t)

	id := prop(t, props, "id")
	if id["readOnly"] != true {
		t.Errorf("id.readOnly = %v, want true", id["readOnly"])
	}
	if _, set := id["writeOnly"]; set {
		t.Errorf("id must not be writeOnly: %v", id)
	}
	if id["description"] != "Assigned by the service." || id["type"] != "string" {
		t.Errorf("readOnly must not disturb the other keywords: %v", id)
	}

	seed := prop(t, props, "seed")
	if seed["writeOnly"] != true {
		t.Errorf("seed.writeOnly = %v, want true", seed["writeOnly"])
	}
	if _, set := seed["readOnly"]; set {
		t.Errorf("seed must not be readOnly: %v", seed)
	}

	// A property without the options carries neither keyword.
	plain := prop(t, props, "plain")
	for _, keyword := range []string{"readOnly", "writeOnly", "enum", "anyOf"} {
		if _, set := plain[keyword]; set {
			t.Errorf("plain property has %s: %v", keyword, plain)
		}
	}
	// An empty tag and a stray comma are not options.
	if empty := prop(t, props, "empty"); empty["readOnly"] != nil || empty["writeOnly"] != nil {
		t.Errorf("empty dsc tag = %v", empty)
	}
	if comma := prop(t, props, "comma"); comma["readOnly"] != true {
		t.Errorf("dsc tag with a trailing comma = %v", comma)
	}
}

func TestDscTagCombinesOptions(t *testing.T) {
	schema, props := tagProps(t)

	// optional + readOnly in one tag, with spaces and in any letter case.
	for _, name := range []string{"created", "spaced", "cased"} {
		if p := prop(t, props, name); p["readOnly"] != true {
			t.Errorf("%s.readOnly = %v, want true", name, p["readOnly"])
		}
	}
	// name is required by the default rule; forced by its option; the three
	// optional ones are not, although their json tags have no omitempty.
	if got, want := schema["required"], []string{"forced", "name"}; !reflect.DeepEqual(got, want) {
		t.Errorf("required = %v, want %v", got, want)
	}
	if forced := prop(t, props, "forced"); forced["readOnly"] != true {
		t.Errorf("forced.readOnly = %v, want true", forced["readOnly"])
	}
}

func TestDscTagOpenEnum(t *testing.T) {
	_, props := tagProps(t)

	// Known values stay visible to tooling; any string validates.
	mode := prop(t, props, "mode")
	want := []any{
		map[string]any{"enum": []string{"ISOLATED", "OPEN"}},
		map[string]any{"type": "string"},
	}
	if !reflect.DeepEqual(mode["anyOf"], want) {
		t.Errorf("mode.anyOf = %v, want %v", mode["anyOf"], want)
	}
	if mode["type"] != "string" {
		t.Errorf("mode.type = %v, want string next to anyOf", mode["type"])
	}
	if _, closed := mode["enum"]; closed {
		t.Errorf("an open enum must not also emit a closed enum: %v", mode)
	}

	// Without the option the enum stays closed.
	strict := prop(t, props, "strict")
	if !reflect.DeepEqual(strict["enum"], []string{"on", "off"}) {
		t.Errorf("strict.enum = %v", strict["enum"])
	}
	if _, open := strict["anyOf"]; open {
		t.Errorf("a closed enum must not emit anyOf: %v", strict)
	}

	// The second branch follows the property's own type.
	level := prop(t, props, "level")
	if got := level["anyOf"].([]any)[1]; !reflect.DeepEqual(got, map[string]any{"type": "integer"}) {
		t.Errorf("level open branch = %v, want integer", got)
	}
	// A property without a type accepts anything in the second branch.
	anything := prop(t, props, "anything")
	if got := anything["anyOf"].([]any)[1]; !reflect.DeepEqual(got, map[string]any{}) {
		t.Errorf("untyped open branch = %v, want an empty schema", got)
	}
	// A pointer is the same as its element, and other options still apply.
	pointer := prop(t, props, "pointer")
	if pointer["readOnly"] != true || pointer["anyOf"] == nil {
		t.Errorf("pointer with openEnum,readOnly = %v", pointer)
	}
}

func TestEnumOnListAppliesToItems(t *testing.T) {
	_, props := tagProps(t)

	// An enum on a list constrains the items; on the list itself no array
	// could ever validate.
	kinds := prop(t, props, "kinds")
	if kinds["anyOf"] != nil || kinds["enum"] != nil {
		t.Errorf("enum keywords landed on the list instead of its items: %v", kinds)
	}
	items := kinds["items"].(map[string]any)
	want := []any{
		map[string]any{"enum": []string{"a", "b"}},
		map[string]any{"type": "string"},
	}
	if !reflect.DeepEqual(items["anyOf"], want) || items["type"] != "string" {
		t.Errorf("kinds.items = %v", items)
	}

	flags := prop(t, props, "flags")
	if flags["enum"] != nil {
		t.Errorf("closed enum landed on the list: %v", flags)
	}
	if got := flags["items"].(map[string]any)["enum"]; !reflect.DeepEqual(got, []string{"x", "y"}) {
		t.Errorf("flags.items.enum = %v", got)
	}
}

func TestDscTagAppliesInNestedStructs(t *testing.T) {
	_, props := tagProps(t)

	check := func(where string, nested map[string]any) {
		t.Helper()
		nestedProps := nested["properties"].(map[string]any)
		if id := prop(t, nestedProps, "id"); id["readOnly"] != true {
			t.Errorf("%s.id.readOnly = %v, want true", where, id["readOnly"])
		}
		state := prop(t, nestedProps, "state")
		if state["anyOf"] == nil || state["enum"] != nil {
			t.Errorf("%s.state is not an open enum: %v", where, state)
		}
		tier := prop(t, nestedProps, "tier")
		if !reflect.DeepEqual(tier["enum"], []string{"basic", "premium"}) {
			t.Errorf("%s.tier.enum = %v", where, tier["enum"])
		}
	}
	check("nested", prop(t, props, "nested"))
	check("list items", prop(t, props, "list")["items"].(map[string]any))
}

func TestDscTagErrors(t *testing.T) {
	type unknownOption struct {
		Name string `json:"name" dsc:"readOnyl"`
	}
	type requiredAndOptional struct {
		Name string `json:"name" dsc:"required,optional"`
	}
	type readAndWrite struct {
		Name string `json:"name" dsc:"readOnly,writeOnly"`
	}
	type openWithoutEnum struct {
		Name string `json:"name" dsc:"openEnum"`
	}
	type nestedBad struct {
		Inner struct {
			Value string `json:"value" dsc:"secret"`
		} `json:"inner"`
	}
	type skipped struct {
		Ignored string `json:"-" dsc:"nonsense"`
		hidden  string `dsc:"nonsense"` //nolint:unused
		Name    string `json:"name"`
	}

	tests := []struct {
		name     string
		generate func() (map[string]any, error)
		want     []string
	}{
		{
			"unknown option", func() (map[string]any, error) { return GenerateSchema[unknownOption](SchemaOptions{}) },
			[]string{"unknownOption.Name", `unknown dsc tag option "readOnyl"`, "required, optional, readOnly, writeOnly, openEnum"},
		},
		{
			"required and optional", func() (map[string]any, error) { return GenerateSchema[requiredAndOptional](SchemaOptions{}) },
			[]string{"requiredAndOptional.Name", "required and optional"},
		},
		{
			"readOnly and writeOnly", func() (map[string]any, error) { return GenerateSchema[readAndWrite](SchemaOptions{}) },
			[]string{"readAndWrite.Name", "readOnly and writeOnly"},
		},
		{
			"openEnum without enum", func() (map[string]any, error) { return GenerateSchema[openWithoutEnum](SchemaOptions{}) },
			[]string{"openWithoutEnum.Name", "openEnum", "enum tag"},
		},
		{
			"in a nested struct", func() (map[string]any, error) { return GenerateSchema[nestedBad](SchemaOptions{}) },
			[]string{"Value", `unknown dsc tag option "secret"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := tt.generate()
			if err == nil {
				t.Fatal("expected schema generation to fail")
			}
			for _, fragment := range tt.want {
				if !strings.Contains(err.Error(), fragment) {
					t.Errorf("error %q does not mention %q", err, fragment)
				}
			}
		})
	}

	// Fields that never reach the schema are not validated.
	if _, err := GenerateSchema[skipped](SchemaOptions{}); err != nil {
		t.Errorf("tags on skipped fields must be ignored: %v", err)
	}
}

type badTagState struct {
	Key string `json:"key" dsc:"keyProperty"`
}

type badTagHandler struct{}

func (badTagHandler) Get(_ context.Context, in badTagState) (badTagState, error) { return in, nil }

func TestNewResourceSurfacesTagErrors(t *testing.T) {
	_, err := NewResource[badTagState](badTagHandler{}, ResourceConfig{Type: "Test/BadTag", Version: "0.1.0"})
	if err == nil {
		t.Fatal("NewResource must fail for an unknown dsc tag option")
	}
	for _, fragment := range []string{"Test/BadTag", "badTagState.Key", `"keyProperty"`} {
		if !strings.Contains(err.Error(), fragment) {
			t.Errorf("error %q does not mention %q", err, fragment)
		}
	}
}

func TestSchemaDeclaresNameForExportNamer(t *testing.T) {
	wantName := map[string]any{
		"type":        "string",
		"description": "The name of the exported instance. Only the export operation returns it.",
		"readOnly":    true,
	}

	t.Run("value receiver", func(t *testing.T) {
		schema := mustSchema[namedValue](t, SchemaOptions{})
		props := schema["properties"].(map[string]any)
		if !reflect.DeepEqual(props["_name"], wantName) {
			t.Errorf("_name = %v, want %v", props["_name"], wantName)
		}
		// Declared, so a closed schema accepts export output; never required.
		if schema["additionalProperties"] != false {
			t.Errorf("additionalProperties = %v", schema["additionalProperties"])
		}
		if got := schema["required"]; !reflect.DeepEqual(got, []string{"id"}) {
			t.Errorf("required = %v, want only id", got)
		}
	})

	t.Run("pointer receiver", func(t *testing.T) {
		schema := mustSchema[namedPointer](t, SchemaOptions{})
		if _, ok := schema["properties"].(map[string]any)["_name"]; !ok {
			t.Error("_name missing for a pointer-receiver ExportNamer")
		}
		// GenerateSchemaForType sees through a pointer type as well.
		viaPointer, err := GenerateSchemaForType(reflect.TypeFor[*namedPointer](), SchemaOptions{})
		if err != nil {
			t.Fatalf("GenerateSchemaForType: %v", err)
		}
		if _, ok := viaPointer["properties"].(map[string]any)["_name"]; !ok {
			t.Error("_name missing when the schema is generated from *T")
		}
	})

	t.Run("not an ExportNamer", func(t *testing.T) {
		schema := mustSchema[schemaSubject](t, SchemaOptions{})
		if _, ok := schema["properties"].(map[string]any)["_name"]; ok {
			t.Error("_name declared for a type without ExportNamer")
		}
	})

	t.Run("own _name field wins", func(t *testing.T) {
		schema := mustSchema[selfNamed](t, SchemaOptions{})
		name := schema["properties"].(map[string]any)["_name"].(map[string]any)
		if name["description"] != "Declared by the struct." {
			t.Errorf("_name = %v, want the struct's own declaration", name)
		}
	})

	t.Run("nested ExportNamer adds nothing", func(t *testing.T) {
		type wrapper struct {
			Inner namedValue `json:"inner"`
		}
		schema := mustSchema[wrapper](t, SchemaOptions{})
		inner := schema["properties"].(map[string]any)["inner"].(map[string]any)
		if _, ok := inner["properties"].(map[string]any)["_name"]; ok {
			t.Error("_name is a property of the instance, not of nested objects")
		}
	})
}

// selfNamed declares _name itself and also implements ExportNamer.
type selfNamed struct {
	ID   string `json:"id"`
	Name string `json:"_name,omitempty" description:"Declared by the struct."`
}

func (s selfNamed) ExportName() string { return s.Name }
