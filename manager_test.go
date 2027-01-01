package dsc

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testManager wires a manager with in-memory streams.
func testManager(t *testing.T, stdin []byte, resources ...*Resource[kvState]) (*Manager, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	m := NewManager("testhost")
	var out, errBuf bytes.Buffer
	m.stdout = &out
	m.stderr = &errBuf
	m.stdin = func() []byte { return stdin }
	for _, r := range resources {
		MustRegister(m, r)
	}
	return m, &out, &errBuf
}

func TestManagerGetViaInputFlag(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})
	m, out, _ := testManager(t, nil, r)
	code := m.Run([]string{"get", "--resource", "Test/KeyValue", "--input", `{"key":"a"}`})
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if got := strings.TrimSpace(out.String()); got != `{"key":"a","value":"1"}` {
		t.Errorf("output = %q", got)
	}
}

func TestManagerGetViaStdin(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})
	m, out, _ := testManager(t, []byte(`{"key":"a"}`), r)
	if code := m.Run([]string{"get", "-r", "Test/KeyValue"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if got := strings.TrimSpace(out.String()); got != `{"key":"a","value":"1"}` {
		t.Errorf("output = %q", got)
	}
}

func TestManagerMissingInputExitCode(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	m, _, _ := testManager(t, nil, r)
	if code := m.Run([]string{"get", "-r", "Test/KeyValue"}); code != int(ExitInvalidInput) {
		t.Errorf("exit code = %d, want %d", code, ExitInvalidInput)
	}
}

func TestManagerInvalidJSONInputExitCode(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	m, _, _ := testManager(t, nil, r)
	if code := m.Run([]string{"get", "-r", "Test/KeyValue", "-i", `{not json`}); code != int(ExitInvalidInput) {
		t.Errorf("exit code = %d, want %d", code, ExitInvalidInput)
	}
}

func TestManagerUnknownResource(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	m, _, errBuf := testManager(t, nil, r)
	if code := m.Run([]string{"get", "-r", "No/Such", "-i", `{}`}); code != int(ExitError) {
		t.Errorf("exit code = %d", code)
	}
	if !strings.Contains(errBuf.String(), "Test/KeyValue") {
		t.Errorf("stderr should list registered types: %q", errBuf.String())
	}
}

func TestManagerUnknownCommand(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	m, _, errBuf := testManager(t, nil, r)
	if code := m.Run([]string{"frobnicate"}); code != int(ExitError) {
		t.Errorf("exit code = %d", code)
	}
	if !strings.Contains(errBuf.String(), "unknown command") {
		t.Errorf("stderr = %q", errBuf.String())
	}
}

func TestManagerSchemaCommand(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	m, out, _ := testManager(t, nil, r)
	if code := m.Run([]string{"schema", "-r", "Test/KeyValue"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	var schema map[string]any
	if err := json.Unmarshal(out.Bytes(), &schema); err != nil {
		t.Fatalf("schema output not JSON: %v", err)
	}
	if schema["type"] != "object" {
		t.Errorf("schema type = %v", schema["type"])
	}
}

func TestManagerManifestJSONLines(t *testing.T) {
	r1 := kvResource(t, newKVHandler(nil), ResourceConfig{})
	r2 := kvResource(t, newKVHandler(nil), ResourceConfig{Type: "Test/Other"})
	m, out, _ := testManager(t, nil, r1, r2)
	if code := m.Run([]string{"manifest"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	got := lines(out.String())
	if len(got) != 2 {
		t.Fatalf("expected 2 manifest lines, got %d", len(got))
	}
	for _, line := range got {
		var doc map[string]any
		if err := json.Unmarshal([]byte(line), &doc); err != nil {
			t.Errorf("manifest line not JSON: %v", err)
		}
	}
}

func TestManagerManifestOutDir(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	m, _, _ := testManager(t, nil, r)
	dir := t.TempDir()
	if code := m.Run([]string{"manifest", "--out-dir", dir}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	path := filepath.Join(dir, "test.keyvalue.dsc.resource.json")
	data := readFile(t, path)
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("manifest file not JSON: %v", err)
	}
	if doc["type"] != "Test/KeyValue" {
		t.Errorf("manifest type = %v", doc["type"])
	}
}

func TestManagerHandlerErrorExitCode(t *testing.T) {
	h := newKVHandler(nil)
	h.setErr = NewNotFoundError("Test/KeyValue", "gone")
	r := kvResource(t, h, ResourceConfig{})
	m, _, _ := testManager(t, nil, r)
	if code := m.Run([]string{"set", "-r", "Test/KeyValue", "-i", `{"key":"a"}`}); code != int(ExitNotFound) {
		t.Errorf("exit code = %d, want %d", code, ExitNotFound)
	}
}

func TestSingleResourceRun(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})
	m := r.manager("kvstore")
	var out bytes.Buffer
	m.stdout = &out
	m.stdin = func() []byte { return nil }
	// no --resource needed in single mode
	if code := m.Run([]string{"get", "-i", `{"key":"a"}`}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if got := strings.TrimSpace(out.String()); got != `{"key":"a","value":"1"}` {
		t.Errorf("output = %q", got)
	}
}

func TestRunOperationEmbeddingHook(t *testing.T) {
	r := kvResource(t, newKVHandler(map[string]string{"a": "1"}), ResourceConfig{})
	m, out, _ := testManager(t, nil, r)
	code := m.RunOperation(t.Context(), "get", "Test/KeyValue", []byte(`{"key":"a"}`), false)
	if code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if got := strings.TrimSpace(out.String()); got != `{"key":"a","value":"1"}` {
		t.Errorf("output = %q", got)
	}
}

func TestRegisterDuplicate(t *testing.T) {
	m := NewManager("x")
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	if err := Register(m, r); err != nil {
		t.Fatal(err)
	}
	if err := Register(m, r); err == nil {
		t.Fatal("expected duplicate registration error")
	}
}

func TestManagerWithAuthor(t *testing.T) {
	own := kvResource(t, newKVHandler(nil), ResourceConfig{Author: "Resource Author"})
	inherits := kvResource(t, newKVHandler(nil), ResourceConfig{Type: "Test/Other"})

	m := NewManager("testhost", WithAuthor("Manager Author"), WithDescription("desc"))
	MustRegister(m, own)
	MustRegister(m, inherits)

	manifests := m.Manifests()
	if manifests[0].Author != "Resource Author" {
		t.Errorf("a resource's own author must win, got %q", manifests[0].Author)
	}
	if manifests[1].Author != "Manager Author" {
		t.Errorf("manager-wide author not applied, got %q", manifests[1].Author)
	}

	// Without the option nothing is written.
	plain := NewManager("testhost")
	MustRegister(plain, kvResource(t, newKVHandler(nil), ResourceConfig{}))
	if got := plain.Manifests()[0].Author; got != "" {
		t.Errorf("author = %q, want empty", got)
	}
}

func TestManagerManifestListFile(t *testing.T) {
	r1 := kvResource(t, newKVHandler(nil), ResourceConfig{})
	r2 := kvResource(t, newKVHandler(nil), ResourceConfig{Type: "Test/Other"})
	m, out, _ := testManager(t, nil, r1, r2)
	dir := t.TempDir()

	if code := m.Run([]string{"manifest", "--out-dir", dir, "--list-name", "testhost"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if out.Len() != 0 {
		t.Errorf("manifest --out-dir wrote to stdout: %q", out.String())
	}

	var list struct {
		Resources  []map[string]any `json:"resources"`
		Extensions []map[string]any `json:"extensions"`
		Actions    []map[string]any `json:"actions"`
	}
	data := readFile(t, filepath.Join(dir, "testhost.dsc.manifests.json"))
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("manifest list not JSON: %v", err)
	}
	if len(list.Resources) != 2 || list.Resources[0]["type"] != "Test/KeyValue" || list.Resources[1]["type"] != "Test/Other" {
		t.Errorf("resources = %v", list.Resources)
	}
	// Empty sections are left out rather than written as empty arrays.
	if strings.Contains(string(data), `"extensions"`) || strings.Contains(string(data), `"actions"`) {
		t.Errorf("manifest list has empty sections: %s", data)
	}

	// One list file replaces the per-resource files.
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("out-dir holds %v, want only the manifest list", names)
	}
}

func TestManagerManifestListNameNeedsOutDir(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})

	m, out, errBuf := testManager(t, nil, r)
	if code := m.Run([]string{"manifest", "--list-name", "testhost"}); code != int(ExitError) {
		t.Errorf("--list-name without --out-dir: exit code = %d, want %d", code, ExitError)
	}
	if !strings.Contains(errBuf.String(), "--list-name requires --out-dir") || out.Len() != 0 {
		t.Errorf("stderr = %q, stdout = %q", errBuf.String(), out.String())
	}

	m, _, errBuf = testManager(t, nil, r)
	code := m.Run([]string{"manifest", "--out-dir", t.TempDir(), "--list-name", "testhost", "--resource", "Test/KeyValue"})
	if code != int(ExitError) || !strings.Contains(errBuf.String(), "--resource") {
		t.Errorf("--list-name with --resource: exit code = %d, stderr = %q", code, errBuf.String())
	}
}

func TestManagerManifestListDocument(t *testing.T) {
	m := NewManager("testhost", WithAuthor("Example Corp"))
	MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{}))

	list := m.ManifestList(ManifestOptions{})
	if len(list.Resources) != 1 || list.Resources[0].Type != "Test/KeyValue" {
		t.Fatalf("resources = %+v", list.Resources)
	}
	if list.Resources[0].Author != "Example Corp" {
		t.Errorf("manager-wide author missing from the manifest list: %q", list.Resources[0].Author)
	}
	if len(list.Extensions) != 0 || len(list.Actions) != 0 {
		t.Errorf("unexpected extensions/actions: %+v", list)
	}
}

func TestManagerWhatIfFlagOnlyForSetAndDelete(t *testing.T) {
	h := whatIfDeleteMessages{whatIfHandler{newKVHandler(map[string]string{"a": "1"})}}
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnState})

	m, out, _ := testManager(t, []byte(`{"key":"a"}`), r)
	if code := m.Run([]string{"delete", "-r", "Test/KeyValue", "--what-if"}); code != 0 {
		t.Fatalf("delete --what-if over stdin: exit code = %d", code)
	}
	if got := strings.TrimSpace(out.String()); got != `{"_metadata":{"whatIf":["Would delete key a"]}}` {
		t.Errorf("delete --what-if output = %s", got)
	}
	if _, ok := h.store["a"]; !ok {
		t.Error("delete --what-if removed the instance")
	}

	m, _, _ = testManager(t, []byte(`{"key":"a"}`), r)
	if code := m.Run([]string{"get", "-r", "Test/KeyValue", "--what-if"}); code != int(ExitError) {
		t.Errorf("get --what-if: exit code = %d, want %d (flag not defined for get)", code, ExitError)
	}
}
