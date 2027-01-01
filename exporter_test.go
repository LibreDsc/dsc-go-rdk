package dsc

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// extrasNamed is a state type that names its exported instances.
type extrasNamed struct {
	ExistProperty
	ID    int64  `json:"id"`
	Label string `json:"label,omitempty"`
}

func (n extrasNamed) ExportName() string { return n.Label }

// extrasPlain is a state type without an export name.
type extrasPlain struct {
	Key   string   `json:"key"`
	Value string   `json:"value,omitempty"`
	Items []string `json:"items,omitempty"`
}

// extrasListHandler returns fixed instances from Export, or err.
type extrasListHandler[T any] struct {
	items []T
	err   error
}

func (h extrasListHandler[T]) Get(_ context.Context, in T) (T, error) { return in, nil }

func (h extrasListHandler[T]) Export(context.Context, T) ([]T, error) {
	return h.items, h.err
}

// extrasGetOnlyHandler implements no export.
type extrasGetOnlyHandler struct{}

func (extrasGetOnlyHandler) Get(_ context.Context, in extrasPlain) (extrasPlain, error) {
	return in, nil
}

func extrasRegister[T any](t *testing.T, m *Manager, resourceType string, handler Gettable[T]) {
	t.Helper()
	MustRegister(m, MustResource[T](handler, ResourceConfig{Type: resourceType, Version: "0.1.0"}))
}

// extrasExporterManager registers, in this order: Test.App/Named (two
// instances with export names), the exporter, Test.App/Plain (two instances
// without names), and Test.Ops/GetOnly (not exportable).
func extrasExporterManager(t *testing.T, cfg ExporterConfig, stdin []byte) (*Manager, *bytes.Buffer) {
	t.Helper()
	m, out, _ := extrasManager(t, stdin, WithAuthor("Test Author"))
	extrasRegister[extrasNamed](t, m, "Test.App/Named", extrasListHandler[extrasNamed]{items: []extrasNamed{
		{ID: 1, Label: "first"},
		{ID: 2, Label: "second"},
	}})
	if cfg.Type == "" {
		cfg.Type = "Test/Everything"
	}
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}
	MustRegisterExporter(m, cfg)
	extrasRegister[extrasPlain](t, m, "Test.App/Plain", extrasListHandler[extrasPlain]{items: []extrasPlain{
		{Key: "a", Value: "1"},
		{Key: "b", Value: "2"},
	}})
	extrasRegister[extrasPlain](t, m, "Test.Ops/GetOnly", extrasGetOnlyHandler{})
	return m, out
}

// extrasInstances decodes exporter output: one instance per line.
func extrasInstances(t *testing.T, out *bytes.Buffer) []exportedInstance {
	t.Helper()
	var instances []exportedInstance
	scanner := bufio.NewScanner(bytes.NewReader(out.Bytes()))
	for scanner.Scan() {
		var instance exportedInstance
		decoder := json.NewDecoder(strings.NewReader(scanner.Text()))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&instance); err != nil {
			t.Fatalf("output line %q is not a resource instance: %v", scanner.Text(), err)
		}
		instances = append(instances, instance)
	}
	return instances
}

// extrasSummary renders instances as "type:name" for compact assertions.
func extrasSummary(instances []exportedInstance) []string {
	summary := make([]string, 0, len(instances))
	for _, instance := range instances {
		summary = append(summary, instance.Type+":"+instance.Name)
	}
	return summary
}

func TestExporterManifest(t *testing.T) {
	m, _ := extrasExporterManager(t, ExporterConfig{
		Description: "Exports everything",
		Tags:        []string{"test"},
		ExitCodes:   []ExitCodeRule{{Code: 30, Description: "Backend unavailable", Matches: func(error) bool { return false }}},
	}, nil)

	for _, opts := range []ManifestOptions{{}} {
		var manifest *Manifest
		for _, candidate := range m.ManifestsWith(opts) {
			if candidate.Type == "Test/Everything" {
				manifest = candidate
			}
		}
		if manifest == nil {
			t.Fatal("exporter manifest missing from the resource manifests")
		}
		doc := extrasDoc(t, manifest)

		if doc["kind"] != "exporter" || doc["$schema"] != ManifestSchemaURI {
			t.Errorf("kind/$schema = %v / %v", doc["kind"], doc["$schema"])
		}
		if doc["version"] != "0.1.0" || doc["description"] != "Exports everything" || doc["author"] != "Test Author" {
			t.Errorf("identity = %v / %v / %v", doc["version"], doc["description"], doc["author"])
		}
		for _, absent := range []string{"get", "set", "test", "delete", "whatIf", "jsonrpc"} {
			if _, ok := doc[absent]; ok {
				t.Errorf("%s present in an exporter manifest (options %+v)", absent, opts)
			}
		}

		export := doc["export"].(map[string]any)
		if export["executable"] != "testhost" || export["input"] != InputStdin {
			t.Errorf("export = %v", export)
		}
		if !reflect.DeepEqual(export["args"], []any{"export", "--resource", "Test/Everything"}) {
			t.Errorf("export.args = %v", export["args"])
		}
		if _, ok := export["supportsFiltering"]; ok {
			t.Error("the exporter filters natively and must not declare supportsFiltering")
		}

		// The instance schema is the export input schema: a closed object
		// with the optional types list.
		schema := doc["schema"].(map[string]any)["embedded"].(map[string]any)
		if schema["type"] != "object" || schema["additionalProperties"] != false {
			t.Errorf("schema type/additionalProperties = %v / %v", schema["type"], schema["additionalProperties"])
		}
		if _, ok := schema["required"]; ok {
			t.Errorf("schema required = %v, want none", schema["required"])
		}
		types := schema["properties"].(map[string]any)["types"].(map[string]any)
		if types["type"] != "array" || !reflect.DeepEqual(types["items"], map[string]any{"type": "string"}) {
			t.Errorf("types property = %v", types)
		}
		if got := doc["exitCodes"].(map[string]any)["30"]; got != "Backend unavailable" {
			t.Errorf("exitCodes[30] = %v", got)
		}
	}
}

func TestExporterExportsEveryExportableResource(t *testing.T) {
	m, out := extrasExporterManager(t, ExporterConfig{}, nil)
	if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	instances := extrasInstances(t, out)

	// Registration order; the exporter itself and the resource without
	// export are left out. Names come from ExportName, or are generated the
	// way the engine generates them.
	want := []string{
		"Test.App/Named:first", "Test.App/Named:second",
		"Test.App/Plain:Plain-0", "Test.App/Plain:Plain-1",
	}
	if got := extrasSummary(instances); !reflect.DeepEqual(got, want) {
		t.Errorf("instances = %v, want %v", got, want)
	}

	// Properties are the instance state, without the canonical _name.
	if !reflect.DeepEqual(instances[0].Properties, map[string]any{"id": float64(1), "label": "first"}) {
		t.Errorf("first instance properties = %v", instances[0].Properties)
	}
	if !reflect.DeepEqual(instances[2].Properties, map[string]any{"key": "a", "value": "1"}) {
		t.Errorf("third instance properties = %v", instances[2].Properties)
	}
}

func TestExporterTypeSelection(t *testing.T) {
	named := []string{"Test.App/Named:first", "Test.App/Named:second"}
	plain := []string{"Test.App/Plain:Plain-0", "Test.App/Plain:Plain-1"}
	both := slices.Concat(named, plain)

	tests := []struct {
		name     string
		exclude  []string
		input    string
		want     []string
		wantCode ExitCode
	}{
		{name: "no input exports everything", want: both},
		{name: "empty object exports everything", input: `{}`, want: both},
		{name: "empty types list exports everything", input: `{"types":[]}`, want: both},
		{name: "exact type", input: `{"types":["Test.App/Plain"]}`, want: plain},
		{name: "exact type ignores case", input: `{"types":["test.app/NAMED"]}`, want: named},
		{name: "wildcard", input: `{"types":["Test.App/*"]}`, want: both},
		{name: "wildcard in the middle", input: `{"types":["Test.*/Pl*n"]}`, want: plain},
		{name: "several patterns keep registration order", input: `{"types":["Test.App/Plain","Test.App/Named"]}`, want: both},
		{name: "excluded type is skipped by default", exclude: []string{"Test.App/Named"}, want: plain},
		{name: "exclusion ignores case and takes wildcards", exclude: []string{"test.app/n*"}, want: plain},
		{name: "wildcard does not override the exclusion", exclude: []string{"Test.App/Named"}, input: `{"types":["Test.App/*"]}`, want: plain},
		{name: "exact name overrides the exclusion", exclude: []string{"Test.App/Named"}, input: `{"types":["Test.App/Named"]}`, want: named},
		{
			name:    "exact name overrides the exclusion next to a wildcard",
			exclude: []string{"Test.App/Named"}, input: `{"types":["Test.App/*","Test.App/Named"]}`, want: both,
		},
		{name: "unknown type is invalid input", input: `{"types":["Test.App/Missing"]}`, wantCode: ExitInvalidInput},
		{name: "wildcard without a match is invalid input", input: `{"types":["Other/*"]}`, wantCode: ExitInvalidInput},
		{name: "type without export is invalid input", input: `{"types":["Test.Ops/GetOnly"]}`, wantCode: ExitInvalidInput},
		{name: "the exporter itself is invalid input", input: `{"types":["Test/Everything"]}`, wantCode: ExitInvalidInput},
		{name: "types of the wrong shape is a JSON error", input: `{"types":"Test.App/Plain"}`, wantCode: ExitJSONError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extrasTraces(t)
			m, out := extrasExporterManager(t, ExporterConfig{Exclude: tt.exclude}, nil)
			args := []string{"export", "--resource", "Test/Everything"}
			if tt.input != "" {
				args = append(args, "--input", tt.input)
			}
			if code := m.Run(args); code != int(tt.wantCode) {
				t.Fatalf("exit code = %d, want %d", code, tt.wantCode)
			}
			if tt.wantCode != ExitSuccess {
				if out.Len() != 0 {
					t.Errorf("a rejected export must write nothing, got %q", out.String())
				}
				return
			}
			if got := extrasSummary(extrasInstances(t, out)); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("instances = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestExporterInputOverStdin(t *testing.T) {
	m, out := extrasExporterManager(t, ExporterConfig{}, []byte(`{"types":["Test.App/Named"]}`))
	if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	want := []string{"Test.App/Named:first", "Test.App/Named:second"}
	if got := extrasSummary(extrasInstances(t, out)); !reflect.DeepEqual(got, want) {
		t.Errorf("instances = %v, want %v", got, want)
	}
}

func TestExporterFailurePolicy(t *testing.T) {
	failing := errors.New("api unavailable")
	setup := func(t *testing.T, rules []ExitCodeRule) (*Manager, *bytes.Buffer) {
		t.Helper()
		m, out, _ := extrasManager(t, nil)
		extrasRegister[extrasPlain](t, m, "Test.App/Broken", extrasListHandler[extrasPlain]{err: failing})
		extrasRegister[extrasPlain](t, m, "Test.App/Plain", extrasListHandler[extrasPlain]{items: []extrasPlain{{Key: "a"}}})
		MustRegisterExporter(m, ExporterConfig{Type: "Test/Everything", Version: "0.1.0", ExitCodes: rules})
		return m, out
	}

	t.Run("a failing resource is skipped with a warning", func(t *testing.T) {
		traces := extrasTraces(t)
		m, out := setup(t, nil)
		if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
			t.Fatalf("exit code = %d, want the export to continue", code)
		}
		if got := extrasSummary(extrasInstances(t, out)); !reflect.DeepEqual(got, []string{"Test.App/Plain:Plain-0"}) {
			t.Errorf("instances = %v", got)
		}
		if !strings.Contains(traces.String(), `"warn"`) || !strings.Contains(traces.String(), "Test.App/Broken") ||
			!strings.Contains(traces.String(), "api unavailable") {
			t.Errorf("expected a warning naming the skipped resource and the error, got %s", traces.String())
		}
	})

	t.Run("the same goes for a wildcard match", func(t *testing.T) {
		extrasTraces(t)
		m, out := setup(t, nil)
		if code := m.Run([]string{"export", "--resource", "Test/Everything", "--input", `{"types":["Test.App/*"]}`}); code != 0 {
			t.Fatalf("exit code = %d, want the export to continue", code)
		}
		if got := extrasSummary(extrasInstances(t, out)); !reflect.DeepEqual(got, []string{"Test.App/Plain:Plain-0"}) {
			t.Errorf("instances = %v", got)
		}
	})

	t.Run("a resource requested by name fails the export", func(t *testing.T) {
		traces := extrasTraces(t)
		m, _ := setup(t, []ExitCodeRule{RuleForSentinel(failing, ExitCode(30), "API unavailable")})
		code := m.Run([]string{"export", "--resource", "Test/Everything", "--input", `{"types":["Test.App/Broken","Test.App/Plain"]}`})
		if code != 30 {
			t.Errorf("exit code = %d, want the resource's error mapped through the exit code rules (30)", code)
		}
		if !strings.Contains(traces.String(), "export of Test.App/Broken failed") {
			t.Errorf("error should name the failing resource, got %s", traces.String())
		}
	})
}

func TestExporterNames(t *testing.T) {
	t.Run("names are unique per type", func(t *testing.T) {
		m, out, _ := extrasManager(t, nil)
		// Two instances share an export name, one has none, and one is
		// named like a generated name.
		extrasRegister[extrasNamed](t, m, "Test.App/Named", extrasListHandler[extrasNamed]{items: []extrasNamed{
			{ID: 1, Label: "same"},
			{ID: 2, Label: "same"},
			{ID: 3},
			{ID: 4, Label: "Named-2"},
		}})
		MustRegisterExporter(m, ExporterConfig{Type: "Test/Everything", Version: "0.1.0"})
		if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
			t.Fatalf("exit code = %d", code)
		}
		names := map[string]bool{}
		var ordered []string
		for _, instance := range extrasInstances(t, out) {
			if names[instance.Name] {
				t.Errorf("name %q is used twice", instance.Name)
			}
			names[instance.Name] = true
			ordered = append(ordered, instance.Name)
		}
		want := []string{"same", "same (2)", "Named-2", "Named-2 (2)"}
		if !reflect.DeepEqual(ordered, want) {
			t.Errorf("names = %v, want %v", ordered, want)
		}
	})

	t.Run("the same name may repeat across types", func(t *testing.T) {
		m, out, _ := extrasManager(t, nil)
		items := []extrasNamed{{ID: 1, Label: "shared"}}
		extrasRegister[extrasNamed](t, m, "Test.App/One", extrasListHandler[extrasNamed]{items: items})
		extrasRegister[extrasNamed](t, m, "Test.App/Two", extrasListHandler[extrasNamed]{items: items})
		MustRegisterExporter(m, ExporterConfig{Type: "Test/Everything", Version: "0.1.0"})
		if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
			t.Fatalf("exit code = %d", code)
		}
		want := []string{"Test.App/One:shared", "Test.App/Two:shared"}
		if got := extrasSummary(extrasInstances(t, out)); !reflect.DeepEqual(got, want) {
			t.Errorf("instances = %v, want %v", got, want)
		}
	})
}

func TestExporterEscapesExpressions(t *testing.T) {
	m, out, _ := extrasManager(t, nil)
	extrasRegister[extrasNamed](t, m, "Test.App/Named", extrasListHandler[extrasNamed]{items: []extrasNamed{
		{ID: 1, Label: "[looks like an expression]"},
	}})
	extrasRegister[extrasPlain](t, m, "Test.App/Plain", extrasListHandler[extrasPlain]{items: []extrasPlain{
		{Key: "[k]", Value: "plain [not at the edges] text", Items: []string{"[item]", "item", "[unterminated"}},
	}})
	MustRegisterExporter(m, ExporterConfig{Type: "Test/Everything", Version: "0.1.0"})
	if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	instances := extrasInstances(t, out)

	// The engine takes an exporter's instances as they are, so a string that
	// a configuration document would evaluate as an expression is escaped
	// with a leading bracket, in the name and anywhere in the properties.
	if instances[0].Name != "[[looks like an expression]" {
		t.Errorf("name = %q", instances[0].Name)
	}
	if got := instances[0].Properties["label"]; got != "[[looks like an expression]" {
		t.Errorf("label = %q", got)
	}
	wantPlain := map[string]any{
		"key":   "[[k]",
		"value": "plain [not at the edges] text",
		"items": []any{"[[item]", "item", "[unterminated"},
	}
	if !reflect.DeepEqual(instances[1].Properties, wantPlain) {
		t.Errorf("properties = %v, want %v", instances[1].Properties, wantPlain)
	}
}

func TestExporterKeepsIntegerPrecision(t *testing.T) {
	m, out, _ := extrasManager(t, nil)
	extrasRegister[extrasNamed](t, m, "Test.App/Named", extrasListHandler[extrasNamed]{items: []extrasNamed{
		{ID: 9007199254740993, Label: "big"},
	}})
	MustRegisterExporter(m, ExporterConfig{Type: "Test/Everything", Version: "0.1.0"})
	if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if !strings.Contains(out.String(), `"id":9007199254740993`) {
		t.Errorf("a 64-bit ID lost precision: %s", out.String())
	}
}

func TestExporterCoversResourcesRegisteredLater(t *testing.T) {
	m, out, _ := extrasManager(t, nil)
	MustRegisterExporter(m, ExporterConfig{Type: "Test/Everything", Version: "0.1.0"})
	MustRegisterExporter(m, ExporterConfig{Type: "Test/Second", Version: "0.1.0"})
	extrasRegister[extrasPlain](t, m, "Test.App/Plain", extrasListHandler[extrasPlain]{items: []extrasPlain{{Key: "a"}}})

	if code := m.Run([]string{"export", "--resource", "Test/Everything"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	// The later resource is covered; the other exporter is not.
	if got := extrasSummary(extrasInstances(t, out)); !reflect.DeepEqual(got, []string{"Test.App/Plain:Plain-0"}) {
		t.Errorf("instances = %v", got)
	}
}

func TestExporterOnlyImplementsExport(t *testing.T) {
	extrasTraces(t)
	m, out := extrasExporterManager(t, ExporterConfig{}, nil)
	for _, op := range []string{"get", "set", "test", "delete"} {
		if code := m.Run([]string{op, "--resource", "Test/Everything", "--input", `{}`}); code != int(ExitError) {
			t.Errorf("%s exit code = %d, want %d", op, code, ExitError)
		}
	}
	if out.Len() != 0 {
		t.Errorf("unsupported operations wrote output: %q", out.String())
	}

	if code := m.Run([]string{"schema", "--resource", "Test/Everything"}); code != 0 {
		t.Fatalf("schema exit code = %d", code)
	}
	var schema map[string]any
	if err := json.Unmarshal(out.Bytes(), &schema); err != nil {
		t.Fatalf("schema output: %v", err)
	}
	if _, ok := schema["properties"].(map[string]any)["types"]; !ok {
		t.Errorf("schema = %v, want the export input schema", schema)
	}
}

func TestRegisterExporterValidation(t *testing.T) {
	valid := ExporterConfig{Type: "Test/Everything", Version: "0.1.0", Tags: []string{"test"}}
	tests := []struct {
		name    string
		mutate  func(*ExporterConfig)
		wantErr string
	}{
		{"bad type", func(c *ExporterConfig) { c.Type = "Everything" }, "invalid exporter type"},
		{"bad version", func(c *ExporterConfig) { c.Version = "" }, "invalid version"},
		{"bad tag", func(c *ExporterConfig) { c.Tags = []string{"a b"} }, "invalid tag"},
		{"empty exclusion", func(c *ExporterConfig) { c.Exclude = []string{"Test.App/Named", " "} }, "Exclude"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _, _ := extrasManager(t, nil)
			cfg := valid
			tt.mutate(&cfg)
			err := RegisterExporter(m, cfg)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want one containing %q", err, tt.wantErr)
			}
			if len(m.ResourceTypes()) != 0 {
				t.Error("an invalid exporter must not be registered")
			}
		})
	}

	if err := RegisterExporter(nil, valid); err == nil {
		t.Error("nil manager: expected an error")
	}

	m, _, _ := extrasManager(t, nil)
	MustRegisterExporter(m, valid)
	if err := RegisterExporter(m, valid); err == nil {
		t.Error("duplicate type: expected an error")
	}
	if got := m.ResourceTypes(); !reflect.DeepEqual(got, []string{"Test/Everything"}) {
		t.Errorf("ResourceTypes() = %v: the exporter is hosted as a resource", got)
	}

	t.Run("must variant panics", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("expected a panic")
			}
		}()
		MustRegisterExporter(m, valid)
	})
}

func TestWildcardMatch(t *testing.T) {
	tests := []struct {
		pattern, text string
		want          bool
	}{
		{"Test.App/Named", "Test.App/Named", true},
		{"test.app/named", "Test.App/Named", true},
		{"Test.App/Name", "Test.App/Named", false},
		{"Test.App/Named", "Test.App/Name", false},
		{"*", "Test.App/Named", true},
		{"*", "", true},
		{"", "", true},
		{"", "x", false},
		{"Test.App/*", "Test.App/Named", true},
		{"Test.App/*", "Test.Ops/Named", false},
		{"*/Named", "Test.App/Named", true},
		{"T*/N*d", "Test.App/Named", true},
		{"T**d", "Test.App/Named", true},
		{"*App*", "Test.App/Named", true},
		{"*x*", "Test.App/Named", false},
		{"Test.App/Named*", "Test.App/Named", true},
	}
	for _, tt := range tests {
		if got := wildcardMatch(tt.pattern, tt.text); got != tt.want {
			t.Errorf("wildcardMatch(%q, %q) = %v, want %v", tt.pattern, tt.text, got, tt.want)
		}
	}
}
