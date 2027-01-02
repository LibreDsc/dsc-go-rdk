package dsc

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type kvState struct {
	ExistProperty
	Key   string `json:"key"`
	Value string `json:"value,omitempty"`
}

// kvHandler is an in-memory key-value handler implementing Gettable,
// Settable, Deletable, and Exportable.
type kvHandler struct {
	store  map[string]string
	setErr error
}

func newKVHandler(initial map[string]string) *kvHandler {
	if initial == nil {
		initial = map[string]string{}
	}
	return &kvHandler{store: initial}
}

func (h *kvHandler) Get(_ context.Context, in kvState) (kvState, error) {
	if in.Key == "" {
		return in, NewExitCodeErrorf(ExitInvalidInput, "key is required")
	}
	value, ok := h.store[in.Key]
	if !ok {
		return NotFound(in, "Test/KeyValue", in.Key)
	}
	return kvState{Key: in.Key, Value: value}, nil
}

func (h *kvHandler) Set(_ context.Context, desired kvState) (kvState, error) {
	if h.setErr != nil {
		return kvState{}, h.setErr
	}
	h.store[desired.Key] = desired.Value
	return kvState{Key: desired.Key, Value: desired.Value}, nil
}

func (h *kvHandler) Delete(_ context.Context, in kvState) error {
	delete(h.store, in.Key)
	return nil
}

func (h *kvHandler) Export(_ context.Context, _ kvState) ([]kvState, error) {
	keys := make([]string, 0, len(h.store))
	for k := range h.store {
		keys = append(keys, k)
	}
	// deterministic order for assertions
	for i := 0; i < len(keys); i++ {
		for j := i + 1; j < len(keys); j++ {
			if keys[j] < keys[i] {
				keys[i], keys[j] = keys[j], keys[i]
			}
		}
	}
	states := make([]kvState, 0, len(keys))
	for _, k := range keys {
		states = append(states, kvState{Key: k, Value: h.store[k]})
	}
	return states, nil
}

// getOnlyHandler implements just Gettable.
type getOnlyHandler struct{ kvHandler }

// Only promote Get; shadow the other capabilities away.
type getOnly struct{ inner *kvHandler }

func (g getOnly) Get(ctx context.Context, in kvState) (kvState, error) { return g.inner.Get(ctx, in) }

// testerHandler adds an explicit Test implementation.
type testerHandler struct{ *kvHandler }

func (h testerHandler) Test(ctx context.Context, desired kvState) (TestResult[kvState], error) {
	actual, err := h.Get(ctx, desired)
	if err != nil {
		return TestResult[kvState]{}, err
	}
	return TestResult[kvState]{ActualState: actual, DifferingProperties: CompareStates(desired, actual)}, nil
}

// whatIfHandler adds SetWhatIf.
type whatIfHandler struct{ *kvHandler }

func (h whatIfHandler) SetWhatIf(_ context.Context, desired kvState) (kvState, error) {
	return kvState{Key: desired.Key, Value: desired.Value}, nil
}

// whatIfDeleteHandler adds DeleteWhatIf on top of SetWhatIf.
type whatIfDeleteHandler struct{ whatIfHandler }

func (h whatIfDeleteHandler) DeleteWhatIf(_ context.Context, _ kvState) ([]string, error) {
	return nil, nil
}

func kvResource(t *testing.T, handler Gettable[kvState], cfg ResourceConfig) *Resource[kvState] {
	t.Helper()
	if cfg.Type == "" {
		cfg.Type = "Test/KeyValue"
	}
	if cfg.Version == "" {
		cfg.Version = "0.1.0"
	}
	r, err := NewResource(handler, cfg)
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	return r
}

func runOp(t *testing.T, r *Resource[kvState], op operation, input string, whatIf bool) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	var raw json.RawMessage
	if input != "" {
		raw = json.RawMessage(input)
	}
	err := r.run(context.Background(), op, raw, whatIf, &buf)
	return buf.String(), err
}

func lines(s string) []string {
	trimmed := strings.TrimSuffix(s, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

func TestRunGet(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})
	out, err := runOp(t, r, opGet, `{"key":"a"}`, false)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got := strings.TrimSpace(out); got != `{"key":"a","value":"1"}` {
		t.Errorf("get output = %q", got)
	}
}

func TestRunGetMissingReturnsExistFalse(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	out, err := runOp(t, r, opGet, `{"key":"nope"}`, false)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got := strings.TrimSpace(out); got != `{"_exist":false,"key":"nope"}` {
		t.Errorf("get output = %q", got)
	}
}

func TestRunSetReturnNoneIsSilent(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	out, err := runOp(t, r, opSet, `{"key":"a","value":"1"}`, false)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	if out != "" {
		t.Errorf("SetReturnNone wrote output: %q", out)
	}
}

func TestRunSetStateAndDiffTwoLines(t *testing.T) {
	h := newKVHandler(map[string]string{"a": "old"})
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnStateAndDiff})
	out, err := runOp(t, r, opSet, `{"key":"a","value":"new"}`, false)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	got := lines(out)
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %d: %q", len(got), out)
	}
	if got[0] != `{"key":"a","value":"new"}` {
		t.Errorf("state line = %q", got[0])
	}
	if got[1] != `["value"]` {
		t.Errorf("diff line = %q", got[1])
	}
}

func TestRunSetStateAndDiffNoChangesEmptyArray(t *testing.T) {
	h := newKVHandler(map[string]string{"a": "same"})
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnStateAndDiff})
	out, err := runOp(t, r, opSet, `{"key":"a","value":"same"}`, false)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	got := lines(out)
	if len(got) != 2 || got[1] != `[]` {
		t.Errorf("expected empty array diff line, got %q", out)
	}
}

func TestRunSetStateAndDiffCreatePath(t *testing.T) {
	// before-Get sees _exist:false; diff must still be computed sensibly.
	h := newKVHandler(nil)
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnStateAndDiff})
	out, err := runOp(t, r, opSet, `{"key":"a","value":"1"}`, false)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	got := lines(out)
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %q", out)
	}
	// The instance did not exist before, so every property counts as changed.
	if got[1] != `["key","value"]` {
		t.Errorf("diff line = %q, want [\"key\",\"value\"]", got[1])
	}
}

func TestRunTestSynthesized(t *testing.T) {
	h := newKVHandler(map[string]string{"a": "1"})
	r := kvResource(t, h, ResourceConfig{SynthesizeTest: true})

	out, err := runOp(t, r, opTest, `{"key":"a","value":"1"}`, false)
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	var state map[string]any
	if err := json.Unmarshal([]byte(out), &state); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if state["_inDesiredState"] != true {
		t.Errorf("_inDesiredState = %v", state["_inDesiredState"])
	}

	out, err = runOp(t, r, opTest, `{"key":"a","value":"2"}`, false)
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	if err := json.Unmarshal([]byte(out), &state); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if state["_inDesiredState"] != false {
		t.Errorf("_inDesiredState = %v", state["_inDesiredState"])
	}
}

// The synthesized test settles existence before it compares properties:
// CompareStates skips canonical properties, so without this an instance that
// should be absent but is present would pass.
func TestRunTestSynthesizedExistence(t *testing.T) {
	cases := []struct {
		name          string
		input         string
		wantDesired   bool
		wantDiffering string
	}{
		{"present, should be present", `{"key":"a","value":"1"}`, true, `[]`},
		{"present, explicit _exist true", `{"key":"a","value":"1","_exist":true}`, true, `[]`},
		{"present, should be absent", `{"key":"a","_exist":false}`, false, `["_exist"]`},
		{"present, should be absent, stale value", `{"key":"a","value":"other","_exist":false}`, false, `["_exist"]`},
		{"absent, should be present", `{"key":"missing","value":"1"}`, false, `["_exist"]`},
		{"absent, should be present without value", `{"key":"missing"}`, false, `["_exist"]`},
		{"absent, should be absent", `{"key":"missing","_exist":false}`, true, `[]`},
		{"absent, should be absent, stale value", `{"key":"missing","value":"1","_exist":false}`, true, `[]`},
		{"present, value differs", `{"key":"a","value":"2"}`, false, `["value"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := newKVHandler(map[string]string{"a": "1"})
			r := kvResource(t, h, ResourceConfig{SynthesizeTest: true, TestReturn: TestReturnStateAndDiff})
			out, err := runOp(t, r, opTest, tc.input, false)
			if err != nil {
				t.Fatalf("test: %v", err)
			}
			lines := strings.Split(strings.TrimSpace(out), "\n")
			if len(lines) != 2 {
				t.Fatalf("want state and diff lines, got %q", out)
			}
			var state map[string]any
			if err := json.Unmarshal([]byte(lines[0]), &state); err != nil {
				t.Fatalf("unmarshal: %v", err)
			}
			if state["_inDesiredState"] != tc.wantDesired {
				t.Errorf("_inDesiredState = %v, want %v", state["_inDesiredState"], tc.wantDesired)
			}
			if lines[1] != tc.wantDiffering {
				t.Errorf("differing = %s, want %s", lines[1], tc.wantDiffering)
			}
		})
	}
}

// A state type that does not model _exist is compared as before.
func TestSynthesizedDiffWithoutExistProperty(t *testing.T) {
	type plain struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	got := synthesizedDiff(json.RawMessage(`{"key":"a","value":"2"}`), plain{Key: "a", Value: "1"}, nil)
	if len(got) != 1 || got[0] != "value" {
		t.Errorf("differing = %v, want [value]", got)
	}
	if got := synthesizedDiff(json.RawMessage(`{"key":"a","value":"1"}`), plain{Key: "a", Value: "1"}, nil); len(got) != 0 {
		t.Errorf("differing = %v, want none", got)
	}
}

func TestRunTestOwnImplementationStateAndDiff(t *testing.T) {
	h := testerHandler{newKVHandler(map[string]string{"a": "1"})}
	r := kvResource(t, h, ResourceConfig{TestReturn: TestReturnStateAndDiff})
	out, err := runOp(t, r, opTest, `{"key":"a","value":"other"}`, false)
	if err != nil {
		t.Fatalf("test: %v", err)
	}
	got := lines(out)
	if len(got) != 2 {
		t.Fatalf("expected 2 lines, got %q", out)
	}
	if !strings.Contains(got[0], `"_inDesiredState":false`) {
		t.Errorf("state line missing _inDesiredState=false: %q", got[0])
	}
	if got[1] != `["value"]` {
		t.Errorf("diff line = %q", got[1])
	}
}

func TestRunTestUnsupported(t *testing.T) {
	r := kvResource(t, getOnly{newKVHandler(nil)}, ResourceConfig{})
	_, err := runOp(t, r, opTest, `{"key":"a"}`, false)
	if err == nil {
		t.Fatal("expected error for unsupported test")
	}
}

func TestRunDeleteSilent(t *testing.T) {
	h := newKVHandler(map[string]string{"a": "1"})
	r := kvResource(t, h, ResourceConfig{})
	out, err := runOp(t, r, opDelete, `{"key":"a"}`, false)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if out != "" {
		t.Errorf("delete wrote output: %q", out)
	}
	if _, exists := h.store["a"]; exists {
		t.Error("delete did not remove the key")
	}
}

func TestRunExportJSONLines(t *testing.T) {
	h := newKVHandler(map[string]string{"a": "1", "b": "2"})
	r := kvResource(t, h, ResourceConfig{})
	out, err := runOp(t, r, opExport, "", false)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	got := lines(out)
	want := []string{`{"key":"a","value":"1"}`, `{"key":"b","value":"2"}`}
	if len(got) != len(want) {
		t.Fatalf("lines = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestRunSetWhatIf(t *testing.T) {
	h := whatIfHandler{newKVHandler(nil)}
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnState})
	out, err := runOp(t, r, opSet, `{"key":"a","value":"1"}`, true)
	if err != nil {
		t.Fatalf("what-if: %v", err)
	}
	if got := strings.TrimSpace(out); got != `{"key":"a","value":"1"}` {
		t.Errorf("what-if output = %q", got)
	}
	if len(h.store) != 0 {
		t.Error("what-if mutated the store")
	}
}

func TestRunSetWhatIfUnsupported(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{SetReturn: SetReturnState})
	if _, err := runOp(t, r, opSet, `{"key":"a"}`, true); err == nil {
		t.Fatal("expected error for unsupported what-if")
	}
}

func TestRunDeleteWhatIf(t *testing.T) {
	h := whatIfDeleteHandler{whatIfHandler{newKVHandler(map[string]string{"a": "1"})}}
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnState})
	out, err := runOp(t, r, opDelete, `{"key":"a"}`, true)
	if err != nil {
		t.Fatalf("what-if delete: %v", err)
	}
	if got := strings.TrimSpace(out); got != "{}" {
		t.Errorf("what-if delete output = %q, want {}", got)
	}
	if _, ok := h.store["a"]; !ok {
		t.Error("what-if delete removed the instance")
	}
}

func TestRunDeleteWhatIfUnsupported(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})
	if _, err := runOp(t, r, opDelete, `{"key":"a"}`, true); err == nil {
		t.Fatal("expected error for unsupported what-if delete")
	}
}

func TestRunSetHandlerErrorPropagates(t *testing.T) {
	h := newKVHandler(nil)
	h.setErr = fmt.Errorf("backend down")
	r := kvResource(t, h, ResourceConfig{})
	_, err := runOp(t, r, opSet, `{"key":"a"}`, false)
	if err == nil || err.Error() != "backend down" {
		t.Fatalf("err = %v", err)
	}
	if code := r.exitCodeFor(err, ExitResourceError); code != ExitResourceError {
		t.Errorf("code = %d", code)
	}
}

func TestRunBadInputTypeMapsToJSONError(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	_, err := runOp(t, r, opGet, `{"key":123}`, false)
	if err == nil {
		t.Fatal("expected type error")
	}
	if code := r.exitCodeFor(err, ExitResourceError); code != ExitJSONError {
		t.Errorf("code = %d, want %d", code, ExitJSONError)
	}
}

// silence the unused-type linter for the intermediate embedding example
var _ = getOnlyHandler{}
