package dsc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// runAny is runOp for a resource over any state type.
func runAny[T any](t *testing.T, r *Resource[T], op operation, input string, whatIf bool) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	var raw json.RawMessage
	if input != "" {
		raw = json.RawMessage(input)
	}
	err := r.run(context.Background(), op, raw, whatIf, &buf)
	return buf.String(), err
}

// decodeObject parses one JSON object line, keeping numbers as written.
func decodeObject(t *testing.T, line string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := newJSONDecoder([]byte(line)).Decode(&m); err != nil {
		t.Fatalf("not a JSON object: %q: %v", line, err)
	}
	return m
}

// --- _metadata pass-through -------------------------------------------------

const metadataInput = `"_metadata":{"owner":"team-a","ticket":12345678901234567890}`

// wantMetadata is metadataInput as decodeObject returns it.
var wantMetadata = map[string]any{"owner": "team-a", "ticket": json.Number("12345678901234567890")}

func assertMetadataEchoed(t *testing.T, line string) map[string]any {
	t.Helper()
	state := decodeObject(t, line)
	if !reflect.DeepEqual(state["_metadata"], wantMetadata) {
		t.Errorf("_metadata = %v, want the input value %v (state: %s)", state["_metadata"], wantMetadata, line)
	}
	return state
}

func TestMetadataEchoedByGet(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})

	out, err := runOp(t, r, opGet, `{"key":"a",`+metadataInput+`}`, false)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	state := assertMetadataEchoed(t, strings.TrimSpace(out))
	if state["key"] != "a" || state["value"] != "1" {
		t.Errorf("state lost its properties: %s", out)
	}

	// An absent instance echoes it too: the engine compares _metadata whether
	// or not the instance exists.
	out, err = runOp(t, r, opGet, `{"key":"missing",`+metadataInput+`}`, false)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	state = assertMetadataEchoed(t, strings.TrimSpace(out))
	if state["_exist"] != false {
		t.Errorf("absent instance lost _exist:false: %s", out)
	}
}

func TestMetadataAbsentLeavesOutputUntouched(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{SetReturn: SetReturnState})
	for _, input := range []string{
		`{"key":"a"}`,
		`{"key":"a","_metadata":null}`,
	} {
		out, err := runOp(t, r, opGet, input, false)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		// Exactly the struct's own JSON: no _metadata, original property order.
		if got := strings.TrimSpace(out); got != `{"key":"a","value":"1"}` {
			t.Errorf("get(%s) = %q", input, got)
		}
	}
}

func TestMetadataEchoedByTest(t *testing.T) {
	input := `{"key":"a","value":"1",` + metadataInput + `}`

	t.Run("synthesized test", func(t *testing.T) {
		r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{SynthesizeTest: true})
		out, err := runOp(t, r, opTest, input, false)
		if err != nil {
			t.Fatalf("test: %v", err)
		}
		state := assertMetadataEchoed(t, strings.TrimSpace(out))
		// _metadata is canonical: it never counts as a difference.
		if state["_inDesiredState"] != true {
			t.Errorf("_inDesiredState = %v, want true: %s", state["_inDesiredState"], out)
		}
	})

	t.Run("own test with stateAndDiff", func(t *testing.T) {
		h := testerHandler{newKVHandler(map[string]string{"a": "other"})}
		r := kvResource(t, h, ResourceConfig{TestReturn: TestReturnStateAndDiff})
		out, err := runOp(t, r, opTest, input, false)
		if err != nil {
			t.Fatalf("test: %v", err)
		}
		got := lines(out)
		if len(got) != 2 {
			t.Fatalf("expected 2 lines, got %q", out)
		}
		assertMetadataEchoed(t, got[0])
		if got[1] != `["value"]` {
			t.Errorf("diff line = %q, want only the real difference", got[1])
		}
	})
}

func TestMetadataEchoedBySet(t *testing.T) {
	input := `{"key":"a","value":"new",` + metadataInput + `}`

	t.Run("state", func(t *testing.T) {
		r := kvResource(t, newKVHandler(nil), ResourceConfig{SetReturn: SetReturnState})
		out, err := runOp(t, r, opSet, input, false)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		assertMetadataEchoed(t, strings.TrimSpace(out))
	})

	t.Run("stateAndDiff", func(t *testing.T) {
		r := kvResource(t, newKVHandler(map[string]string{"a": "old"}), ResourceConfig{SetReturn: SetReturnStateAndDiff})
		out, err := runOp(t, r, opSet, input, false)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		got := lines(out)
		if len(got) != 2 {
			t.Fatalf("expected 2 lines, got %q", out)
		}
		assertMetadataEchoed(t, got[0])
		if got[1] != `["value"]` {
			t.Errorf("changed properties = %q, want [\"value\"]: _metadata is not a change", got[1])
		}
	})

	t.Run("what-if", func(t *testing.T) {
		h := whatIfHandler{newKVHandler(nil)}
		r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnStateAndDiff})
		out, err := runOp(t, r, opSet, input, true)
		if err != nil {
			t.Fatalf("what-if: %v", err)
		}
		got := lines(out)
		if len(got) != 2 {
			t.Fatalf("expected 2 lines, got %q", out)
		}
		assertMetadataEchoed(t, got[0])
		if len(h.store) != 0 {
			t.Error("what-if mutated the store")
		}
	})

	t.Run("no return", func(t *testing.T) {
		r := kvResource(t, newKVHandler(nil), ResourceConfig{})
		out, err := runOp(t, r, opSet, input, false)
		if err != nil {
			t.Fatalf("set: %v", err)
		}
		if out != "" {
			t.Errorf("SetReturnNone wrote output: %q", out)
		}
	})
}

func TestMetadataNotEchoedByDeleteOrExport(t *testing.T) {
	h := whatIfDeleteMessages{whatIfHandler{newKVHandler(map[string]string{"a": "1"})}}
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnState})

	out, err := runOp(t, r, opExport, `{"key":"a",`+metadataInput+`}`, false)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if strings.Contains(out, "_metadata") {
		t.Errorf("export echoed _metadata: %s", out)
	}

	// The delete what-if document has its own _metadata: only the prediction.
	out, err = runOp(t, r, opDelete, `{"key":"a",`+metadataInput+`}`, true)
	if err != nil {
		t.Fatalf("what-if delete: %v", err)
	}
	if got := strings.TrimSpace(out); got != `{"_metadata":{"whatIf":["Would delete key a"]}}` {
		t.Errorf("what-if delete = %s", got)
	}

	out, err = runOp(t, r, opDelete, `{"key":"a",`+metadataInput+`}`, false)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if out != "" {
		t.Errorf("delete wrote output: %q", out)
	}
}

// metaState declares its own _metadata, as a resource does that reports
// restart requirements or other details through it.
type metaState struct {
	Key      string         `json:"key"`
	Metadata map[string]any `json:"_metadata,omitempty"`
}

type metaHandler struct{ own map[string]any }

func (h metaHandler) Get(_ context.Context, in metaState) (metaState, error) {
	return metaState{Key: in.Key, Metadata: h.own}, nil
}

func TestMetadataMergesWithHandlerMetadata(t *testing.T) {
	input := `{"key":"a","_metadata":{"owner":"team-a","note":"from input"}}`

	t.Run("handler keys win and input keys are added", func(t *testing.T) {
		h := metaHandler{own: map[string]any{"note": "from handler", "restartRequired": true}}
		r, err := NewResource[metaState](h, ResourceConfig{Type: "Test/Meta", Version: "0.1.0"})
		if err != nil {
			t.Fatalf("NewResource: %v", err)
		}
		out, err := runAny(t, r, opGet, input, false)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		want := map[string]any{"owner": "team-a", "note": "from handler", "restartRequired": true}
		if got := decodeObject(t, strings.TrimSpace(out))["_metadata"]; !reflect.DeepEqual(got, want) {
			t.Errorf("_metadata = %v, want %v", got, want)
		}
	})

	t.Run("handler without metadata gets the input value", func(t *testing.T) {
		r, err := NewResource[metaState](metaHandler{}, ResourceConfig{Type: "Test/Meta", Version: "0.1.0"})
		if err != nil {
			t.Fatalf("NewResource: %v", err)
		}
		out, err := runAny(t, r, opGet, input, false)
		if err != nil {
			t.Fatalf("get: %v", err)
		}
		want := map[string]any{"owner": "team-a", "note": "from input"}
		if got := decodeObject(t, strings.TrimSpace(out))["_metadata"]; !reflect.DeepEqual(got, want) {
			t.Errorf("_metadata = %v, want %v", got, want)
		}
	})
}

func TestInputMetadata(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"object", `{"key":"a","_metadata":{"owner":"x"}}`, `{"owner":"x"}`},
		{"empty object is still echoed", `{"_metadata":{}}`, `{}`},
		{"absent", `{"key":"a"}`, ""},
		{"null", `{"_metadata":null}`, ""},
		{"no input", ``, ""},
		{"not an object", `[1,2]`, ""},
		{"nested key does not count", `{"key":{"_metadata":{"a":1}}}`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := string(inputMetadata(json.RawMessage(tt.input))); got != tt.want {
				t.Errorf("inputMetadata(%s) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- export names -----------------------------------------------------------

// namedValue implements ExportNamer with a value receiver.
type namedValue struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

func (n namedValue) ExportName() string { return n.Name }

// namedPointer implements ExportNamer with a pointer receiver.
type namedPointer struct {
	ID   string `json:"id"`
	Name string `json:"name,omitempty"`
}

func (n *namedPointer) ExportName() string { return n.Name }

// listHandler is a get/export handler over a fixed list of instances.
type listHandler[T any] struct{ items []T }

func (h listHandler[T]) Get(_ context.Context, in T) (T, error) { return in, nil }

func (h listHandler[T]) Export(_ context.Context, _ T) ([]T, error) { return h.items, nil }

func exportNames(t *testing.T, out string) []any {
	t.Helper()
	var names []any
	for _, line := range lines(out) {
		names = append(names, decodeObject(t, line)["_name"])
	}
	return names
}

func TestExportNamesValueReceiver(t *testing.T) {
	h := listHandler[namedValue]{items: []namedValue{
		{ID: "1", Name: "web"},
		{ID: "2", Name: "db"},
		{ID: "3"}, // no name: the engine generates one
		{ID: "4", Name: "web"},
		{ID: "5", Name: "web"},
	}}
	r, err := NewResource[namedValue](h, ResourceConfig{Type: "Test/Named", Version: "0.1.0"})
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	out, err := runAny(t, r, opExport, "", false)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	want := []any{"web", "db", nil, "web (2)", "web (3)"}
	if got := exportNames(t, out); !reflect.DeepEqual(got, want) {
		t.Errorf("_name values = %v, want %v", got, want)
	}
	// _name is added next to the properties; it replaces none of them.
	first := decodeObject(t, lines(out)[0])
	if first["id"] != "1" || first["name"] != "web" {
		t.Errorf("first instance = %v", first)
	}
	if _, named := decodeObject(t, lines(out)[2])["_name"]; named {
		t.Errorf("an empty ExportName must not add _name: %s", lines(out)[2])
	}
}

func TestExportNamesPointerReceiver(t *testing.T) {
	h := listHandler[namedPointer]{items: []namedPointer{{ID: "1", Name: "alpha"}, {ID: "2", Name: "alpha"}}}
	r, err := NewResource[namedPointer](h, ResourceConfig{Type: "Test/NamedPointer", Version: "0.1.0"})
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	out, err := runAny(t, r, opExport, "", false)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if got, want := exportNames(t, out), []any{"alpha", "alpha (2)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("_name values = %v, want %v", got, want)
	}
}

func TestExportNamesStayUniqueNextToSuffixedNames(t *testing.T) {
	// An instance that is really called "web (2)" must not collide with the
	// suffix given to the second "web".
	h := listHandler[namedValue]{items: []namedValue{
		{ID: "1", Name: "web"},
		{ID: "2", Name: "web (2)"},
		{ID: "3", Name: "web"},
		{ID: "4", Name: "web"},
		{ID: "5", Name: "web (2)"},
	}}
	r, err := NewResource[namedValue](h, ResourceConfig{Type: "Test/Named", Version: "0.1.0"})
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	out, err := runAny(t, r, opExport, "", false)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	got := exportNames(t, out)
	seen := map[any]bool{}
	for _, name := range got {
		if seen[name] {
			t.Fatalf("duplicate exported name %v in %v", name, got)
		}
		seen[name] = true
	}
	if want := []any{"web", "web (2)", "web (3)", "web (4)", "web (2) (2)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("_name values = %v, want %v", got, want)
	}
}

func TestExportNamesEscapeExpressionSyntax(t *testing.T) {
	// The engine reads a name starting with "[" as an expression. A doubled
	// bracket keeps it a literal, exactly as the engine escapes property
	// values it exports.
	tests := []struct{ name, want string }{
		{"web", "web"},
		{"[prod] etl", "[[prod] etl"},
		{"[bracketed]", "[[bracketed]"},
		{"[[already literal", "[[[already literal"},
		{" [after a space", " [[after a space"},
		{"\n[after a newline", "\n[[after a newline"},
		{"tail]", "tail]"},
		{"mid[dle]", "mid[dle]"},
		{"", ""},
	}
	for _, tt := range tests {
		if got := escapeInstanceName(tt.name); got != tt.want {
			t.Errorf("escapeInstanceName(%q) = %q, want %q", tt.name, got, tt.want)
		}
	}

	h := listHandler[namedValue]{items: []namedValue{{ID: "1", Name: "[prod] etl"}, {ID: "2", Name: "[prod] etl"}}}
	r, err := NewResource[namedValue](h, ResourceConfig{Type: "Test/Named", Version: "0.1.0"})
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	out, err := runAny(t, r, opExport, "", false)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	// Names are made unique first, then escaped; properties stay untouched.
	if got, want := exportNames(t, out), []any{"[[prod] etl", "[[prod] etl (2)"}; !reflect.DeepEqual(got, want) {
		t.Errorf("_name values = %v, want %v", got, want)
	}
	if first := decodeObject(t, lines(out)[0]); first["name"] != "[prod] etl" {
		t.Errorf("the name property must keep its value, got %v", first["name"])
	}
}

func TestExportWithoutNamerHasNoName(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})
	out, err := runOp(t, r, opExport, "", false)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if strings.Contains(out, "_name") {
		t.Errorf("export added _name for a type without ExportNamer: %s", out)
	}
}

func TestExportStatesFeedsOtherExporters(t *testing.T) {
	h := listHandler[namedValue]{items: []namedValue{{ID: "1", Name: "web"}}}
	r, err := NewResource[namedValue](h, ResourceConfig{Type: "Test/Named", Version: "0.1.0"})
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	if !r.exportable() {
		t.Fatal("exportable() = false for an Exportable handler")
	}
	states, err := r.exportStates(context.Background(), nil)
	if err != nil {
		t.Fatalf("exportStates: %v", err)
	}
	want := []map[string]any{{"id": "1", "name": "web", "_name": "web"}}
	if !reflect.DeepEqual(states, want) {
		t.Errorf("exportStates = %v, want %v", states, want)
	}

	getOnlyResource := kvResource(t, getOnly{newKVHandler(nil)}, ResourceConfig{})
	if getOnlyResource.exportable() {
		t.Error("exportable() = true for a handler without Export")
	}
	if _, err := getOnlyResource.exportStates(context.Background(), nil); err == nil {
		t.Error("exportStates must fail for a handler without Export")
	}
}

func TestUniqueNamesManyRepeats(t *testing.T) {
	names := newUniqueNames()
	seen := map[string]bool{}
	for range 5000 {
		name := names.claim("same")
		if seen[name] {
			t.Fatalf("claim returned %q twice", name)
		}
		seen[name] = true
	}
	if !seen["same"] || !seen["same (2)"] || !seen["same (5000)"] {
		t.Errorf("unexpected suffix sequence; have same=%v same (2)=%v same (5000)=%v",
			seen["same"], seen["same (2)"], seen["same (5000)"])
	}
}

// --- delete what-if ---------------------------------------------------------

// whatIfDeleteMessages reports what delete would do.
type whatIfDeleteMessages struct{ whatIfHandler }

func (h whatIfDeleteMessages) DeleteWhatIf(_ context.Context, in kvState) ([]string, error) {
	if in.Key == "" {
		return nil, NewExitCodeErrorf(ExitInvalidInput, "key is required")
	}
	if _, ok := h.store[in.Key]; !ok {
		return nil, nil
	}
	return []string{fmt.Sprintf("Would delete key %s", in.Key)}, nil
}

func TestRunDeleteWhatIfMessages(t *testing.T) {
	h := whatIfDeleteMessages{whatIfHandler{newKVHandler(map[string]string{"a": "1"})}}
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnState})

	// The engine reports a native delete prediction only through
	// _metadata.whatIf, so the messages must arrive in exactly this shape.
	out, err := runOp(t, r, opDelete, `{"key":"a"}`, true)
	if err != nil {
		t.Fatalf("what-if delete: %v", err)
	}
	if got := strings.TrimSpace(out); got != `{"_metadata":{"whatIf":["Would delete key a"]}}` {
		t.Errorf("what-if delete output = %s", got)
	}
	if _, ok := h.store["a"]; !ok {
		t.Error("what-if delete removed the instance")
	}

	// Nothing to delete: an empty result document.
	out, err = runOp(t, r, opDelete, `{"key":"gone"}`, true)
	if err != nil {
		t.Fatalf("what-if delete of an absent instance: %v", err)
	}
	if got := strings.TrimSpace(out); got != `{}` {
		t.Errorf("what-if delete of an absent instance = %s, want {}", got)
	}

	// Validation errors surface with their exit code and write nothing.
	out, err = runOp(t, r, opDelete, `{"key":""}`, true)
	if err == nil {
		t.Fatal("expected the handler's validation error")
	}
	if out != "" {
		t.Errorf("failed what-if delete wrote output: %q", out)
	}
	var exitErr *ExitCodeError
	if !errors.As(err, &exitErr) || exitErr.Code != ExitInvalidInput {
		t.Errorf("err = %v, want exit code %d", err, ExitInvalidInput)
	}
}

func TestDeleteWhatIfResult(t *testing.T) {
	for name, messages := range map[string][]string{"nil": nil, "empty": {}} {
		if got, err := json.Marshal(deleteWhatIfResult(messages)); err != nil || string(got) != `{}` {
			t.Errorf("%s messages: result = %s (%v), want {}", name, got, err)
		}
	}
	got, err := json.Marshal(deleteWhatIfResult([]string{"one", "two"}))
	if err != nil || string(got) != `{"_metadata":{"whatIf":["one","two"]}}` {
		t.Errorf("result = %s (%v)", got, err)
	}
}
