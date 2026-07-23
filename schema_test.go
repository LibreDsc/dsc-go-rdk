package dsc

import (
	"reflect"
	"testing"
)

type schemaNested struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

type schemaSubject struct {
	ExistProperty
	Name     string            `json:"name" description:"The name."`
	Value    string            `json:"value,omitempty"`
	Level    string            `json:"level,omitempty" enum:"low, high"`
	Forced   string            `json:"forced,omitempty" dsc:"required"`
	Loose    string            `json:"loose" dsc:"optional"`
	Ptr      *int              `json:"ptr"`
	Labels   map[string]string `json:"labels,omitempty"`
	Backends []schemaNested    `json:"backends,omitempty"`
	hidden   string            //nolint:unused
	Ignored  string            `json:"-"`
}

func mustSchema[T any](t *testing.T, opts SchemaOptions) map[string]any {
	t.Helper()
	schema, err := GenerateSchema[T](opts)
	if err != nil {
		t.Fatalf("GenerateSchema: %v", err)
	}
	return schema
}

func TestGenerateSchemaBasics(t *testing.T) {
	schema := mustSchema[schemaSubject](t, SchemaOptions{SchemaDescription: "Test schema."})

	if schema["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Errorf("$schema = %v", schema["$schema"])
	}
	if schema["description"] != "Test schema." {
		t.Errorf("description = %v", schema["description"])
	}
	if schema["additionalProperties"] != false {
		t.Errorf("additionalProperties = %v", schema["additionalProperties"])
	}

	props := schema["properties"].(map[string]any)
	for _, name := range []string{"_exist", "name", "value", "level", "forced", "loose", "ptr", "labels", "backends"} {
		if _, ok := props[name]; !ok {
			t.Errorf("missing property %q", name)
		}
	}
	if _, ok := props["hidden"]; ok {
		t.Error("unexported field leaked into schema")
	}
	if _, ok := props["Ignored"]; ok {
		t.Error("json:\"-\" field leaked into schema")
	}

	// required: name (tagged, no omitempty) + forced (dsc:"required");
	// loose is opted out, ptr is a pointer, the rest are omitempty.
	required := schema["required"].([]string)
	want := []string{"forced", "name"}
	if !reflect.DeepEqual(required, want) {
		t.Errorf("required = %v, want %v", required, want)
	}
}

func TestGenerateSchemaExistFlattening(t *testing.T) {
	schema := mustSchema[schemaSubject](t, SchemaOptions{})
	props := schema["properties"].(map[string]any)
	exist := props["_exist"].(map[string]any)
	if exist["type"] != "boolean" || exist["default"] != true {
		t.Errorf("_exist = %v", exist)
	}
	required, _ := schema["required"].([]string)
	for _, r := range required {
		if r == "_exist" {
			t.Error("_exist must never be required")
		}
	}
}

func TestGenerateSchemaAnnotations(t *testing.T) {
	schema := mustSchema[schemaSubject](t, SchemaOptions{
		Descriptions: map[string]string{"value": "From the map."},
	})
	props := schema["properties"].(map[string]any)

	name := props["name"].(map[string]any)
	if name["description"] != "The name." {
		t.Errorf("tag description = %v", name["description"])
	}
	value := props["value"].(map[string]any)
	if value["description"] != "From the map." {
		t.Errorf("map description = %v", value["description"])
	}
	level := props["level"].(map[string]any)
	if !reflect.DeepEqual(level["enum"], []string{"low", "high"}) {
		t.Errorf("enum = %v", level["enum"])
	}
}

func TestGenerateSchemaNestedTypes(t *testing.T) {
	schema := mustSchema[schemaSubject](t, SchemaOptions{})
	props := schema["properties"].(map[string]any)

	backends := props["backends"].(map[string]any)
	if backends["type"] != "array" {
		t.Fatalf("backends type = %v", backends["type"])
	}
	items := backends["items"].(map[string]any)
	if items["type"] != "object" {
		t.Fatalf("items type = %v", items["type"])
	}
	nestedProps := items["properties"].(map[string]any)
	if nestedProps["host"].(map[string]any)["type"] != "string" {
		t.Errorf("nested host schema wrong: %v", nestedProps["host"])
	}
	if !reflect.DeepEqual(items["required"], []string{"host"}) {
		t.Errorf("nested required = %v", items["required"])
	}

	labels := props["labels"].(map[string]any)
	if labels["additionalProperties"].(map[string]any)["type"] != "string" {
		t.Errorf("labels schema wrong: %v", labels)
	}
}

type cyclic struct {
	Self *cyclic `json:"self,omitempty"`
	next *cyclic //nolint:unused
}

func TestGenerateSchemaCyclicError(t *testing.T) {
	if _, err := GenerateSchema[cyclic](SchemaOptions{}); err == nil {
		t.Fatal("expected cyclic type error")
	}
}

func TestGenerateSchemaNonStructError(t *testing.T) {
	if _, err := GenerateSchemaForType(reflect.TypeOf("s"), SchemaOptions{}); err == nil {
		t.Fatal("expected non-struct error")
	}
}

func TestGenerateSchemaOverridesHook(t *testing.T) {
	schema := mustSchema[schemaNested](t, SchemaOptions{
		AllowAdditionalProperties: true,
		Overrides: func(s map[string]any) {
			s["x-custom"] = "yes"
		},
	})
	if _, ok := schema["additionalProperties"]; ok {
		t.Error("additionalProperties should be absent when allowed")
	}
	if schema["x-custom"] != "yes" {
		t.Error("Overrides hook not applied")
	}
}
