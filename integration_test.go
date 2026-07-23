package dsc_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestDscEngineRoundTrip drives the kvstore example through a real DSC
// engine. It is skipped when dsc is not on PATH (e.g. most CI runners).
func TestDscEngineRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in -short mode")
	}
	dscExe, err := exec.LookPath("dsc")
	if err != nil {
		t.Skip("dsc not found on PATH; skipping engine integration test")
	}

	dir := t.TempDir()
	exe := filepath.Join(dir, "kvstore")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}

	build := exec.Command("go", "build", "-o", exe, "./examples/kvstore")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatalf("go build: %v", err)
	}

	// Write the manifest next to the binary and point discovery at it.
	manifest := exec.Command(exe, "manifest", "--out-dir", dir)
	manifest.Stderr = os.Stderr
	if err := manifest.Run(); err != nil {
		t.Fatalf("manifest: %v", err)
	}

	env := append(os.Environ(),
		"DSC_RESOURCE_PATH="+dir,
		"KVSTORE_PATH="+filepath.Join(dir, "store.json"),
	)
	run := func(args ...string) (string, error) {
		cmd := exec.Command(dscExe, args...)
		cmd.Env = env
		out, err := cmd.Output()
		return string(out), err
	}

	const resourceType = "LibreDsc.Example/KeyValue"

	if _, err := run("resource", "set", "-r", resourceType, "--input", `{"key":"demo","value":"one"}`); err != nil {
		t.Fatalf("dsc resource set: %v", err)
	}

	out, err := run("resource", "get", "-r", resourceType, "--input", `{"key":"demo"}`)
	if err != nil {
		t.Fatalf("dsc resource get: %v", err)
	}
	if !strings.Contains(out, `"value":"one"`) && !strings.Contains(out, "value: one") {
		t.Errorf("get output missing stored value: %s", out)
	}

	out, err = run("resource", "test", "-r", resourceType, "--input", `{"key":"demo","value":"one"}`)
	if err != nil {
		t.Fatalf("dsc resource test: %v", err)
	}
	if !strings.Contains(out, "inDesiredState: true") && !strings.Contains(out, `"inDesiredState":true`) {
		t.Errorf("test output not in desired state: %s", out)
	}

	out, err = run("resource", "export", "-r", resourceType)
	if err != nil {
		t.Fatalf("dsc resource export: %v", err)
	}
	if !strings.Contains(out, "demo") {
		t.Errorf("export output missing instance: %s", out)
	}

	if _, err := run("resource", "delete", "-r", resourceType, "--input", `{"key":"demo"}`); err != nil {
		t.Fatalf("dsc resource delete: %v", err)
	}

	out, err = run("resource", "get", "-r", resourceType, "--input", `{"key":"demo"}`)
	if err != nil {
		t.Fatalf("dsc resource get after delete: %v", err)
	}
	if !strings.Contains(out, "_exist: false") && !strings.Contains(out, `"_exist":false`) {
		t.Errorf("get after delete should report _exist false: %s", out)
	}
}

// TestKvstoreBinaryProtocol exercises the built example binary directly with
// the exact invocations the DSC engine performs (per the generated
// manifest), verifying the raw JSON protocol without needing dsc installed.
func TestKvstoreBinaryProtocol(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "kvstore")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.Command("go", "build", "-o", exe, "./examples/kvstore")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatalf("go build: %v", err)
	}

	env := append(os.Environ(), "KVSTORE_PATH="+filepath.Join(dir, "store.json"))
	run := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command(exe, args...)
		cmd.Env = env
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.Output()
		return string(out), err
	}

	// set: two JSON lines (stateAndDiff)
	out, err := run("", "set", "--input", `{"key":"demo","value":"one"}`)
	if err != nil {
		t.Fatalf("set: %v", err)
	}
	setLines := strings.Split(strings.TrimSpace(out), "\n")
	if len(setLines) != 2 {
		t.Fatalf("set should print 2 lines, got %d: %q", len(setLines), out)
	}
	if setLines[0] != `{"key":"demo","value":"one"}` {
		t.Errorf("set state line = %q", setLines[0])
	}
	var changed []string
	if err := json.Unmarshal([]byte(setLines[1]), &changed); err != nil {
		t.Fatalf("set diff line not a string array: %q", setLines[1])
	}

	// get via stdin (the manifest also allows --input)
	out, err = run(`{"key":"demo"}`, "get")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.TrimSpace(out) != `{"key":"demo","value":"one"}` {
		t.Errorf("get output = %q", out)
	}

	// export: JSON lines
	out, err = run("", "export")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if strings.TrimSpace(out) != `{"key":"demo","value":"one"}` {
		t.Errorf("export output = %q", out)
	}

	// delete: silent
	out, err = run("", "delete", "--input", `{"key":"demo"}`)
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("delete wrote output: %q", out)
	}

	// get after delete: _exist:false
	out, err = run("", "get", "--input", `{"key":"demo"}`)
	if err != nil {
		t.Fatalf("get after delete: %v", err)
	}
	if !strings.Contains(out, `"_exist":false`) {
		t.Errorf("get after delete = %q, want _exist:false", out)
	}

	// schema: valid JSON schema document
	out, err = run("", "schema")
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	var schema map[string]any
	if err := json.Unmarshal([]byte(out), &schema); err != nil {
		t.Fatalf("schema output not JSON: %v", err)
	}
	if schema["type"] != "object" {
		t.Errorf("schema type = %v", schema["type"])
	}

	// missing input → exit code 4
	_, err = run("", "get")
	var exitErr *exec.ExitError
	if err == nil || !errors.As(err, &exitErr) || exitErr.ExitCode() != 4 {
		t.Errorf("missing input: err = %v, want exit code 4", err)
	}
}
