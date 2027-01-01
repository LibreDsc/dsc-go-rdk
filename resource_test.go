package dsc

import (
	"os"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func TestNewResourceValidation(t *testing.T) {
	valid := ResourceConfig{Type: "Test/KeyValue", Version: "1.0.0"}
	handler := newKVHandler(nil)

	cases := []struct {
		name    string
		mutate  func(cfg *ResourceConfig)
		wantErr string
	}{
		{"bad type", func(c *ResourceConfig) { c.Type = "no-slash" }, "invalid resource type"},
		{"too many segments", func(c *ResourceConfig) { c.Type = "a.b.c.d/Name" }, "invalid resource type"},
		{"bad version", func(c *ResourceConfig) { c.Version = "1.0" }, "invalid version"},
		{"bad tag", func(c *ResourceConfig) { c.Tags = []string{"has space"} }, "invalid tag"},
		{"synthesize with tester", func(c *ResourceConfig) { c.SynthesizeTest = true }, ""},
	}
	for _, tc := range cases[:4] {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid
			tc.mutate(&cfg)
			_, err := NewResource[kvState](handler, cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestNewResourceSetReturnRequiresSettable(t *testing.T) {
	cfg := ResourceConfig{Type: "Test/X", Version: "1.0.0", SetReturn: SetReturnState}
	if _, err := NewResource[kvState](getOnly{newKVHandler(nil)}, cfg); err == nil {
		t.Fatal("expected SetReturn-without-Settable error")
	}
}

func TestNewResourceSynthesizeConflictsWithTester(t *testing.T) {
	cfg := ResourceConfig{Type: "Test/X", Version: "1.0.0", SynthesizeTest: true}
	if _, err := NewResource[kvState](testerHandler{newKVHandler(nil)}, cfg); err == nil {
		t.Fatal("expected SynthesizeTest conflict error")
	}
}

func TestNewResourceWhatIfRequiresSetReturn(t *testing.T) {
	cfg := ResourceConfig{Type: "Test/X", Version: "1.0.0"}
	if _, err := NewResource[kvState](whatIfHandler{newKVHandler(nil)}, cfg); err == nil {
		t.Fatal("expected WhatIfSettable-without-SetReturn error")
	}
}

func TestNewResourceSchemaOverrideExclusive(t *testing.T) {
	cfg := ResourceConfig{
		Type: "Test/X", Version: "1.0.0",
		Schema:        map[string]any{"type": "object"},
		SchemaOptions: SchemaOptions{SchemaDescription: "clash"},
	}
	if _, err := NewResource[kvState](newKVHandler(nil), cfg); err == nil {
		t.Fatal("expected mutual-exclusion error")
	}
}

func TestNotFoundHelper(t *testing.T) {
	state, err := NotFound(kvState{Key: "a"}, "Test/KeyValue", "a")
	if err != nil {
		t.Fatalf("NotFound with ExistProperty errored: %v", err)
	}
	if state.ShouldExist() {
		t.Error("expected _exist=false")
	}

	type plain struct{ Name string }
	_, err = NotFound(plain{"x"}, "Test/Plain", "x")
	if err == nil {
		t.Fatal("expected NotFoundError for plain struct")
	}
}

func TestNewResourceExportFilterValidation(t *testing.T) {
	filterSchema := map[string]any{"type": "object"}
	base := ResourceConfig{Type: "Test/X", Version: "1.0.0"}

	tests := []struct {
		name    string
		handler Gettable[kvState]
		mutate  func(cfg *ResourceConfig)
		wantErr string // empty: must succeed
	}{
		{
			"engine filter without export",
			getOnly{newKVHandler(nil)},
			func(c *ResourceConfig) { c.ExportFilter = ExportFilterEngine }, "require an Exportable handler",
		},
		{
			"native filter without export",
			getOnly{newKVHandler(nil)},
			func(c *ResourceConfig) { c.ExportFilter = ExportFilterNative }, "require an Exportable handler",
		},
		{
			"filter schema without export",
			getOnly{newKVHandler(nil)},
			func(c *ResourceConfig) { c.ExportSchema = filterSchema }, "require an Exportable handler",
		},
		{
			"filter schema with engine filtering", newKVHandler(nil),
			func(c *ResourceConfig) { c.ExportFilter = ExportFilterEngine; c.ExportSchema = filterSchema }, "conflicts with ExportFilterEngine",
		},
		{"engine filter", newKVHandler(nil), func(c *ResourceConfig) { c.ExportFilter = ExportFilterEngine }, ""},
		{"native filter", newKVHandler(nil), func(c *ResourceConfig) { c.ExportFilter = ExportFilterNative }, ""},
		{"filter schema alone", newKVHandler(nil), func(c *ResourceConfig) { c.ExportSchema = filterSchema }, ""},
		{
			"filter schema with native filter", newKVHandler(nil),
			func(c *ResourceConfig) { c.ExportFilter = ExportFilterNative; c.ExportSchema = filterSchema }, "",
		},
		{"no declaration on a get-only handler", getOnly{newKVHandler(nil)}, func(*ResourceConfig) {}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := base
			tt.mutate(&cfg)
			_, err := NewResource[kvState](tt.handler, cfg)
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("err = %v, want containing %q", err, tt.wantErr)
			}
			if !strings.Contains(err.Error(), "Test/X") {
				t.Errorf("error should name the resource type: %v", err)
			}
		})
	}
}

func TestResourceConfigRoundTrips(t *testing.T) {
	cfg := ResourceConfig{
		Type: "Test/KeyValue", Version: "1.2.3",
		Author: "Example Corp", DeprecationMessage: "old", Condition: "[true()]",
		Metadata: map[string]any{"k": "v"}, ExportFilter: ExportFilterEngine,
	}
	r, err := NewResource[kvState](newKVHandler(nil), cfg)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	got := r.Config()
	if got.Author != cfg.Author || got.DeprecationMessage != cfg.DeprecationMessage ||
		got.Condition != cfg.Condition || got.ExportFilter != cfg.ExportFilter || got.Metadata["k"] != "v" {
		t.Errorf("Config() = %+v", got)
	}
}

// schemaProps returns the properties of a resource's generated schema.
func schemaProps(t *testing.T, r *Resource[kvState]) map[string]any {
	t.Helper()
	schema, ok := r.schemaDocument().(map[string]any)
	if !ok {
		t.Fatalf("schema document is %T, want a generated schema", r.schemaDocument())
	}
	return schema["properties"].(map[string]any)
}

// The engine validates test output against the instance schema, and test
// output carries _inDesiredState. Every resource with a test method must
// therefore declare the property, or a closed schema rejects its own output.
func TestSchemaDeclaresInDesiredStateForTestableResources(t *testing.T) {
	want := map[string]any{
		"type":        []string{"boolean", "null"},
		"description": "Indicates whether the instance is in the desired state. Only the test operation returns it.",
		"readOnly":    true,
	}

	t.Run("own test", func(t *testing.T) {
		r := kvResource(t, testerHandler{newKVHandler(nil)}, ResourceConfig{})
		got, ok := schemaProps(t, r)["_inDesiredState"].(map[string]any)
		if !ok {
			t.Fatal("_inDesiredState missing for a Testable handler")
		}
		if got["readOnly"] != want["readOnly"] || got["description"] != want["description"] {
			t.Errorf("_inDesiredState = %v, want %v", got, want)
		}
		if types, _ := got["type"].([]string); len(types) != 2 || types[0] != "boolean" || types[1] != "null" {
			t.Errorf("_inDesiredState.type = %v, want [boolean null]", got["type"])
		}
		// The manifest embeds the same schema, so the engine sees it.
		embedded := manifestJSON(t, r.Manifest("kvstore"))["schema"].(map[string]any)["embedded"].(map[string]any)
		if _, ok := embedded["properties"].(map[string]any)["_inDesiredState"]; !ok {
			t.Error("_inDesiredState missing from the manifest's embedded schema")
		}
		if embedded["additionalProperties"] != false {
			t.Errorf("additionalProperties = %v, want the schema to stay closed", embedded["additionalProperties"])
		}
	})

	t.Run("synthesized test", func(t *testing.T) {
		r := kvResource(t, newKVHandler(nil), ResourceConfig{SynthesizeTest: true})
		if _, ok := schemaProps(t, r)["_inDesiredState"]; !ok {
			t.Error("_inDesiredState missing for SynthesizeTest")
		}
	})

	t.Run("no test method", func(t *testing.T) {
		// Without a test method the engine runs its synthetic test, and the
		// schema must not claim the property.
		r := kvResource(t, newKVHandler(nil), ResourceConfig{})
		if _, ok := schemaProps(t, r)["_inDesiredState"]; ok {
			t.Error("_inDesiredState declared for a resource without a test method")
		}
		if _, ok := mustSchema[kvState](t, SchemaOptions{})["properties"].(map[string]any)["_inDesiredState"]; ok {
			t.Error("GenerateSchema knows no handler and must not declare _inDesiredState")
		}
	})

	t.Run("overrides hook sees the final document", func(t *testing.T) {
		var seen bool
		r := kvResource(t, testerHandler{newKVHandler(nil)}, ResourceConfig{SchemaOptions: SchemaOptions{
			Overrides: func(schema map[string]any) {
				_, seen = schema["properties"].(map[string]any)["_inDesiredState"]
			},
		}})
		if !seen {
			t.Error("Overrides ran before _inDesiredState was declared")
		}
		if _, ok := schemaProps(t, r)["_inDesiredState"]; !ok {
			t.Error("_inDesiredState missing after Overrides")
		}
	})

	t.Run("schema override is left alone", func(t *testing.T) {
		custom := map[string]any{"type": "object", "properties": map[string]any{"key": map[string]any{"type": "string"}}}
		r := kvResource(t, testerHandler{newKVHandler(nil)}, ResourceConfig{Schema: custom})
		if _, ok := schemaProps(t, r)["_inDesiredState"]; ok {
			t.Error("a replaced schema must be used exactly as given")
		}
	})
}
