package dsc

import (
	"bytes"
	"encoding/json"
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
