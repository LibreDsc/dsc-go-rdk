package dsc

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

var exitCodeKeyRegex = regexp.MustCompile(`^-?[0-9]+$`)

func manifestJSON(t *testing.T, m *Manifest) map[string]any {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	return doc
}

func TestManifestFullCapabilitiesSingleMode(t *testing.T) {
	h := whatIfHandler{newKVHandler(nil)}
	r := kvResource(t, h, ResourceConfig{
		Description: "KV test resource",
		Tags:        []string{"test", "kv"},
		SetReturn:   SetReturnStateAndDiff,
		Type:        "Test.Area/KeyValue",
	})
	doc := manifestJSON(t, r.Manifest("kvstore"))

	if doc["$schema"] != ManifestSchemaURI {
		t.Errorf("$schema = %v", doc["$schema"])
	}
	if doc["type"] != "Test.Area/KeyValue" || doc["version"] != "0.1.0" {
		t.Errorf("identity = %v / %v", doc["type"], doc["version"])
	}

	get := doc["get"].(map[string]any)
	if get["executable"] != "kvstore" {
		t.Errorf("get.executable = %v", get["executable"])
	}
	args := get["args"].([]any)
	if args[0] != "get" {
		t.Errorf("args[0] = %v", args[0])
	}
	// The instance JSON travels over stdin, never as an argument: arguments
	// are visible in the process list and limited in length.
	if get["input"] != InputStdin {
		t.Errorf("get.input = %v, want %q", get["input"], InputStdin)
	}
	for _, a := range args {
		if s, ok := a.(string); ok && s == "--resource" {
			t.Error("single mode must not include --resource")
		}
		if obj, ok := a.(map[string]any); ok && obj["jsonInputArg"] != nil {
			t.Errorf("get args must not pass the instance as an argument: %v", obj)
		}
	}

	set := doc["set"].(map[string]any)
	if set["return"] != "stateAndDiff" {
		t.Errorf("set.return = %v", set["return"])
	}
	// Native what-if is advertised through a whatIfArg entry in the set
	// args, not the deprecated dedicated whatIf method.
	foundWhatIfArg := false
	for _, a := range set["args"].([]any) {
		if obj, ok := a.(map[string]any); ok && obj["whatIfArg"] == "--what-if" {
			foundWhatIfArg = true
		}
	}
	if !foundWhatIfArg {
		t.Error("set args missing whatIfArg entry")
	}
	if _, ok := doc["whatIf"]; ok {
		t.Error("deprecated whatIf method must not be emitted")
	}

	// no Testable and no SynthesizeTest: test must be absent
	if _, ok := doc["test"]; ok {
		t.Error("test must be omitted so the engine synthesizes it")
	}
	if _, ok := doc["delete"]; !ok {
		t.Error("delete missing")
	}
	export := doc["export"].(map[string]any)
	if _, declared := export["supportsFiltering"]; declared {
		t.Errorf("export must not declare supportsFiltering by default: %v", export)
	}

	// structural invariants: stdin input everywhere and no object args,
	// except the whatIfArg on set for this WhatIfSettable handler
	for method, want := range map[string]int{"get": 0, "set": 1, "delete": 0, "export": 0} {
		spec := doc[method].(map[string]any)
		if spec["input"] != InputStdin {
			t.Errorf("%s.input = %v, want %q", method, spec["input"], InputStdin)
		}
		count := 0
		for _, a := range spec["args"].([]any) {
			if _, ok := a.(map[string]any); ok {
				count++
			}
		}
		if count != want {
			t.Errorf("%s has %d object args, want %d", method, count, want)
		}
	}
	for _, absent := range []string{"jsonrpc", "kind", "deprecationMessage", "condition", "metadata", "author"} {
		if _, ok := doc[absent]; ok {
			t.Errorf("%s must be omitted by default", absent)
		}
	}
	for key := range doc["exitCodes"].(map[string]any) {
		if !exitCodeKeyRegex.MatchString(key) {
			t.Errorf("bad exitCodes key %q", key)
		}
	}
	schema := doc["schema"].(map[string]any)
	embedded := schema["embedded"].(map[string]any)
	if embedded["type"] != "object" {
		t.Errorf("embedded schema type = %v", embedded["type"])
	}
}

func TestManifestGetOnlyCapabilities(t *testing.T) {
	r := kvResource(t, getOnly{newKVHandler(nil)}, ResourceConfig{})
	doc := manifestJSON(t, r.Manifest("kvstore"))
	for _, absent := range []string{"set", "whatIf", "test", "delete", "export"} {
		if _, ok := doc[absent]; ok {
			t.Errorf("%s present for a get-only handler", absent)
		}
	}
	if _, ok := doc["get"]; !ok {
		t.Error("get missing")
	}
}

func TestManifestMultiModeArgs(t *testing.T) {
	m := NewManager("multihost")
	MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{}))
	manifests := m.Manifests()
	if len(manifests) != 1 {
		t.Fatalf("manifests = %d", len(manifests))
	}
	doc := manifestJSON(t, manifests[0])
	args := doc["get"].(map[string]any)["args"].([]any)
	joined := make([]string, 0, len(args))
	for _, a := range args {
		if s, ok := a.(string); ok {
			joined = append(joined, s)
		}
	}
	if strings.Join(joined, " ") != "get --resource Test/KeyValue" {
		t.Errorf("multi args = %v", joined)
	}
}

func TestManifestSynthesizedTestAdvertised(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{SynthesizeTest: true})
	doc := manifestJSON(t, r.Manifest("kvstore"))
	test, ok := doc["test"].(map[string]any)
	if !ok {
		t.Fatal("test method missing despite SynthesizeTest")
	}
	if test["return"] != "state" {
		t.Errorf("test.return = %v", test["return"])
	}
}

func TestManifestWhatIfDeletableAdvertisesDeleteArg(t *testing.T) {
	h := whatIfDeleteHandler{whatIfHandler{newKVHandler(nil)}}
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnState})
	doc := manifestJSON(t, r.Manifest("kvstore"))
	del := doc["delete"].(map[string]any)
	found := false
	for _, a := range del["args"].([]any) {
		if obj, ok := a.(map[string]any); ok && obj["whatIfArg"] == "--what-if" {
			found = true
		}
	}
	if !found {
		t.Error("delete args missing whatIfArg entry")
	}
}

func TestManifestFileName(t *testing.T) {
	if got := ManifestFileName("MyOrg.Example/KeyValue"); got != "myorg.example.keyvalue.dsc.resource.json" {
		t.Errorf("ManifestFileName = %q", got)
	}
}

func TestArgRoundTrip(t *testing.T) {
	original := []Arg{StringArg("get"), JSONInputArg("--input", true), WhatIfArg("--what-if")}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `["get",{"jsonInputArg":"--input","mandatory":true},{"whatIfArg":"--what-if"}]` {
		t.Errorf("marshal = %s", data)
	}
	var back []Arg
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	round, err := json.Marshal(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(round) != string(data) {
		t.Errorf("round trip = %s, want %s", round, data)
	}
}

// fullHandler implements every capability: Get, Set, SetWhatIf, Test, Delete,
// DeleteWhatIf, and Export.
type fullHandler struct{ whatIfDeleteMessages }

func (h fullHandler) Test(ctx context.Context, desired kvState) (TestResult[kvState], error) {
	actual, err := h.Get(ctx, desired)
	if err != nil {
		return TestResult[kvState]{}, err
	}
	return TestResult[kvState]{ActualState: actual, DifferingProperties: CompareStates(desired, actual)}, nil
}

func newFullHandler() fullHandler {
	return fullHandler{whatIfDeleteMessages{whatIfHandler{newKVHandler(nil)}}}
}

// methodSpec returns one operation section of a manifest document.
func methodSpec(t *testing.T, doc map[string]any, method string) map[string]any {
	t.Helper()
	spec, ok := doc[method].(map[string]any)
	if !ok {
		t.Fatalf("manifest has no %s section", method)
	}
	return spec
}

// hasObjectArg reports whether the args of a method contain an object with key.
func hasObjectArg(spec map[string]any, key string) bool {
	args, _ := spec["args"].([]any)
	for _, a := range args {
		if obj, ok := a.(map[string]any); ok {
			if _, found := obj[key]; found {
				return true
			}
		}
	}
	return false
}

func TestManifestInputIsStdinOnEveryMethod(t *testing.T) {
	cfg := ResourceConfig{SetReturn: SetReturnStateAndDiff, TestReturn: TestReturnStateAndDiff}
	single := manifestJSON(t, kvResource(t, newFullHandler(), cfg).Manifest("kvstore"))

	m := NewManager("multihost")
	MustRegister(m, kvResource(t, newFullHandler(), cfg))
	multi := manifestJSON(t, m.Manifests()[0])

	for mode, doc := range map[string]map[string]any{"single": single, "multi": multi} {
		for _, method := range []string{"get", "set", "test", "delete", "export"} {
			spec := methodSpec(t, doc, method)
			if spec["input"] != "stdin" {
				t.Errorf("%s %s.input = %v, want stdin", mode, method, spec["input"])
			}
			// The instance must never be a command-line argument: arguments
			// show up in process lists and have a length limit.
			if hasObjectArg(spec, "jsonInputArg") {
				t.Errorf("%s %s still passes the instance as an argument: %v", mode, method, spec["args"])
			}
			if args := spec["args"].([]any); args[0] != method {
				t.Errorf("%s %s args start with %v, want the operation name", mode, method, args[0])
			}
		}
	}

	// Multi mode keeps the --resource selector in every method.
	for _, method := range []string{"get", "set", "test", "delete", "export"} {
		args := methodSpec(t, multi, method)["args"].([]any)
		if len(args) < 3 || args[1] != "--resource" || args[2] != "Test/KeyValue" {
			t.Errorf("multi %s args = %v, want the --resource selector", method, args)
		}
	}
	if methodSpec(t, single, "test")["return"] != "stateAndDiff" {
		t.Errorf("test.return = %v", methodSpec(t, single, "test")["return"])
	}
}

func TestManifestExportFiltering(t *testing.T) {
	filterSchema := map[string]any{
		"type":       "object",
		"properties": map[string]any{"prefix": map[string]any{"type": "string"}},
	}
	tests := []struct {
		name          string
		cfg           ResourceConfig
		wantFiltering any // nil: key absent
		wantSchema    bool
	}{
		{"default declares nothing", ResourceConfig{}, nil, false},
		{"engine filtering", ResourceConfig{ExportFilter: ExportFilterEngine}, false, false},
		{"native filtering", ResourceConfig{ExportFilter: ExportFilterNative}, true, false},
		{"filter schema", ResourceConfig{ExportSchema: filterSchema}, nil, true},
		// The manifest schema forbids both keys at once; the schema already
		// says that the resource filters natively.
		{"filter schema with native filtering", ResourceConfig{ExportFilter: ExportFilterNative, ExportSchema: filterSchema}, nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			doc := manifestJSON(t, kvResource(t, newKVHandler(nil), tt.cfg).Manifest("kvstore"))
			export := methodSpec(t, doc, "export")

			got, declared := export["supportsFiltering"]
			if tt.wantFiltering == nil && declared {
				t.Errorf("supportsFiltering = %v, want it absent", got)
			}
			if tt.wantFiltering != nil && got != tt.wantFiltering {
				t.Errorf("supportsFiltering = %v, want %v", got, tt.wantFiltering)
			}

			schema, hasSchema := export["schema"].(map[string]any)
			if hasSchema != tt.wantSchema {
				t.Fatalf("export.schema present = %v, want %v", hasSchema, tt.wantSchema)
			}
			if tt.wantSchema {
				embedded, _ := schema["embedded"].(map[string]any)
				if _, ok := embedded["properties"].(map[string]any)["prefix"]; !ok {
					t.Errorf("export.schema.embedded = %v, want the configured filter schema", schema)
				}
			}
			if export["input"] != "stdin" {
				t.Errorf("export.input = %v, want stdin so a filter reaches the resource", export["input"])
			}
		})
	}
}

func TestManifestIdentityFields(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{
		Author:             "Example Corp",
		DeprecationMessage: "Use Test/KeyValueV2 instead.",
		Condition:          "[equals(context().os.family, 'Windows')]",
		Metadata:           map[string]any{"docs": "https://example.com/kv", "tier": 2},
	})
	doc := manifestJSON(t, r.Manifest("kvstore"))

	if doc["author"] != "Example Corp" {
		t.Errorf("author = %v", doc["author"])
	}
	if doc["deprecationMessage"] != "Use Test/KeyValueV2 instead." {
		t.Errorf("deprecationMessage = %v", doc["deprecationMessage"])
	}
	if doc["condition"] != "[equals(context().os.family, 'Windows')]" {
		t.Errorf("condition = %v", doc["condition"])
	}
	metadata, ok := doc["metadata"].(map[string]any)
	if !ok || metadata["docs"] != "https://example.com/kv" || metadata["tier"] != float64(2) {
		t.Errorf("metadata = %v", doc["metadata"])
	}
	// An ordinary resource leaves kind to the engine's inference.
	if _, ok := doc["kind"]; ok {
		t.Errorf("kind = %v, want it absent", doc["kind"])
	}
}

func TestManifestDeleteWhatIfKeepsStdin(t *testing.T) {
	r := kvResource(t, newFullHandler(), ResourceConfig{SetReturn: SetReturnState})
	manifest := r.Manifest("kvstore")
	data, err := json.Marshal(manifest.Delete)
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"executable":"kvstore","args":["delete",{"whatIfArg":"--what-if"}],"input":"stdin"}`; string(data) != want {
		t.Errorf("delete = %s, want %s", data, want)
	}
}
