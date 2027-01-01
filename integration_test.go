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

// dscEngineEnv names an environment variable that selects the DSC engine for
// TestDscEngineRoundTrip, for example a preview build. Without it the test
// uses the dsc found on PATH.
const dscEngineEnv = "DSC_GO_RDK_TEST_DSC"

// buildKvstore builds the kvstore example into dir and returns its path.
func buildKvstore(t *testing.T, dir string) string {
	t.Helper()
	exe := filepath.Join(dir, "kvstore")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.Command("go", "build", "-o", exe, "./examples/kvstore")
	build.Stderr = os.Stderr
	if err := build.Run(); err != nil {
		t.Fatalf("go build: %v", err)
	}
	return exe
}

// TestDscEngineRoundTrip drives the kvstore example through a real DSC
// engine. It is skipped when no engine is available (e.g. most CI runners).
// Everything it asserts works on DSC 3.2 and later.
func TestDscEngineRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping integration test in -short mode")
	}
	dscExe := os.Getenv(dscEngineEnv)
	if dscExe == "" {
		found, err := exec.LookPath("dsc")
		if err != nil {
			t.Skip("dsc not found on PATH; skipping engine integration test")
		}
		dscExe = found
	}

	dir := t.TempDir()
	exe := buildKvstore(t, dir)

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
	runWithInput := func(stdin string, args ...string) (string, error) {
		cmd := exec.Command(dscExe, args...)
		cmd.Env = env
		// Run in the scratch directory: some engine builds write files into
		// their working directory.
		cmd.Dir = dir
		if stdin != "" {
			cmd.Stdin = strings.NewReader(stdin)
		}
		out, err := cmd.Output()
		return string(out), err
	}
	run := func(args ...string) (string, error) { return runWithInput("", args...) }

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

	// A value far beyond what fits on a command line. It reaches dsc through
	// a file argument ("-" is stdin) and the resource through stdin, as the
	// manifest declares, so its size does not matter.
	large := strings.Repeat("x", 100_000)
	if _, err := runWithInput(`{"key":"large","value":"`+large+`"}`, "resource", "set", "-r", resourceType, "--file", "-"); err != nil {
		t.Fatalf("dsc resource set with a 100 KB value: %v", err)
	}
	out, err = run("resource", "get", "-r", resourceType, "--input", `{"key":"large"}`, "--output-format", "json")
	if err != nil {
		t.Fatalf("dsc resource get of the 100 KB value: %v", err)
	}
	if !strings.Contains(out, large) {
		t.Errorf("get did not return the 100 KB value (got %d bytes)", len(out))
	}
	if _, err := run("resource", "delete", "-r", resourceType, "--input", `{"key":"large"}`); err != nil {
		t.Fatalf("dsc resource delete of the 100 KB value: %v", err)
	}

	// The exported instance is named after its key (the _name property).
	out, err = run("resource", "export", "-r", resourceType, "--output-format", "json")
	if err != nil {
		t.Fatalf("dsc resource export: %v", err)
	}
	var exported struct {
		Resources []struct {
			Name       string         `json:"name"`
			Properties map[string]any `json:"properties"`
		} `json:"resources"`
	}
	if err := json.Unmarshal([]byte(out), &exported); err != nil {
		t.Fatalf("export output is not a configuration document: %v\n%s", err, out)
	}
	if len(exported.Resources) != 1 || exported.Resources[0].Name != "demo" || exported.Resources[0].Properties["key"] != "demo" {
		t.Errorf("export = %+v, want one instance named demo", exported.Resources)
	}
	if _, leaked := exported.Resources[0].Properties["_name"]; leaked {
		t.Errorf("_name must become the instance name, not a property: %v", exported.Resources[0].Properties)
	}

	// Native what-if for delete: the engine reports the resource's message
	// and nothing is removed.
	out, err = run("resource", "delete", "-r", resourceType, "--input", `{"key":"demo"}`, "--what-if")
	if err != nil {
		t.Fatalf("dsc resource delete --what-if: %v", err)
	}
	if !strings.Contains(out, "Would delete key") {
		t.Errorf("what-if delete output misses the resource's prediction: %s", out)
	}
	out, err = run("resource", "get", "-r", resourceType, "--input", `{"key":"demo"}`)
	if err != nil {
		t.Fatalf("dsc resource get after what-if delete: %v", err)
	}
	if !strings.Contains(out, `"value":"one"`) && !strings.Contains(out, "value: one") {
		t.Errorf("what-if delete removed the instance: %s", out)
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
	exe := buildKvstore(t, dir)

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

	// The manifest tells the engine to send the instance over stdin.
	out, err := run("", "manifest")
	if err != nil {
		t.Fatalf("manifest: %v", err)
	}
	var manifest struct {
		Get struct {
			Args  []any  `json:"args"`
			Input string `json:"input"`
		} `json:"get"`
	}
	if err := json.Unmarshal([]byte(out), &manifest); err != nil {
		t.Fatalf("manifest output not JSON: %v", err)
	}
	if manifest.Get.Input != "stdin" || len(manifest.Get.Args) != 1 || manifest.Get.Args[0] != "get" {
		t.Errorf("manifest get = %+v, want stdin input and no input argument", manifest.Get)
	}

	// set over stdin: two JSON lines (stateAndDiff)
	out, err = run(`{"key":"demo","value":"one"}`, "set")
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

	// get via stdin
	out, err = run(`{"key":"demo"}`, "get")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.TrimSpace(out) != `{"key":"demo","value":"one"}` {
		t.Errorf("get output = %q", out)
	}

	// --input still works for running the binary by hand
	out, err = run("", "get", "--input", `{"key":"demo"}`)
	if err != nil {
		t.Fatalf("get --input: %v", err)
	}
	if strings.TrimSpace(out) != `{"key":"demo","value":"one"}` {
		t.Errorf("get --input output = %q", out)
	}

	// An instance's _metadata comes back with its state.
	out, err = run(`{"key":"demo","_metadata":{"owner":"team-a"}}`, "get")
	if err != nil {
		t.Fatalf("get with _metadata: %v", err)
	}
	var withMetadata map[string]any
	if err := json.Unmarshal([]byte(out), &withMetadata); err != nil {
		t.Fatalf("get output not JSON: %v", err)
	}
	if metadata, _ := withMetadata["_metadata"].(map[string]any); metadata["owner"] != "team-a" || withMetadata["value"] != "one" {
		t.Errorf("get with _metadata = %s", out)
	}

	// stdin has no size limit
	large := strings.Repeat("x", 200_000)
	if _, err := run(`{"key":"large","value":"`+large+`"}`, "set"); err != nil {
		t.Fatalf("set with a 200 KB value: %v", err)
	}
	out, err = run(`{"key":"large"}`, "get")
	if err != nil {
		t.Fatalf("get of the 200 KB value: %v", err)
	}
	if !strings.Contains(out, large) {
		t.Errorf("get did not return the 200 KB value (got %d bytes)", len(out))
	}
	if _, err := run(`{"key":"large"}`, "delete"); err != nil {
		t.Fatalf("delete of the 200 KB value: %v", err)
	}

	// export: JSON lines, each named after its key
	out, err = run("", "export")
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if strings.TrimSpace(out) != `{"_name":"demo","key":"demo","value":"one"}` {
		t.Errorf("export output = %q", out)
	}

	// delete --what-if: the prediction under _metadata.whatIf, nothing removed
	out, err = run(`{"key":"demo"}`, "delete", "--what-if")
	if err != nil {
		t.Fatalf("delete --what-if: %v", err)
	}
	var whatIf struct {
		Metadata struct {
			WhatIf []string `json:"whatIf"`
		} `json:"_metadata"`
	}
	if err := json.Unmarshal([]byte(out), &whatIf); err != nil {
		t.Fatalf("delete --what-if output not JSON: %q", out)
	}
	if len(whatIf.Metadata.WhatIf) != 1 || !strings.Contains(whatIf.Metadata.WhatIf[0], `Would delete key "demo"`) {
		t.Errorf("delete --what-if = %q", out)
	}
	out, err = run(`{"key":"missing"}`, "delete", "--what-if")
	if err != nil {
		t.Fatalf("delete --what-if of an absent key: %v", err)
	}
	if strings.TrimSpace(out) != `{}` {
		t.Errorf("delete --what-if of an absent key = %q, want {}", out)
	}

	// delete: silent
	out, err = run(`{"key":"demo"}`, "delete")
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("delete wrote output: %q", out)
	}

	// get after delete: _exist:false
	out, err = run(`{"key":"demo"}`, "get")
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
