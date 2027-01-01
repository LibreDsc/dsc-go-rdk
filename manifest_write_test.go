package dsc

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManifestFileNames(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"resource", ManifestFileName("MyOrg.Example/KeyValue"), "myorg.example.keyvalue.dsc.resource.json"},
		{"extension", ExtensionManifestFileName("MyOrg.Vault/Secrets"), "myorg.vault.secrets.dsc.extension.json"},
		{"action", ActionManifestFileName("MyOrg.Storage.Action/Compact"), "myorg.storage.action.compact.dsc.action.json"},
		// The list name is the caller's to choose; only the suffix is added.
		{"manifest list", ManifestListFileName("My-Host"), "My-Host.dsc.manifests.json"},
	}
	for _, tt := range tests {
		if tt.got != tt.want {
			t.Errorf("%s file name = %q, want %q", tt.name, tt.got, tt.want)
		}
	}
}

func TestWriteManifestFileCreatesDirectory(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	dir := filepath.Join(t.TempDir(), "nested", "out")

	if err := r.WriteManifest(dir, "kvstore"); err != nil {
		t.Fatalf("WriteManifest: %v", err)
	}
	data := readFile(t, filepath.Join(dir, "test.keyvalue.dsc.resource.json"))
	// Pretty-printed, newline-terminated JSON: manifests are read and diffed
	// by people too.
	if !strings.HasPrefix(string(data), "{\n  \"$schema\"") || !strings.HasSuffix(string(data), "}\n") {
		t.Errorf("manifest file is not indented, newline-terminated JSON:\n%s", data)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("manifest file not JSON: %v", err)
	}
	if doc["type"] != "Test/KeyValue" {
		t.Errorf("type = %v", doc["type"])
	}
	if get := doc["get"].(map[string]any); get["input"] != "stdin" {
		t.Errorf("get.input = %v in the written file", get["input"])
	}
}

func TestWriteManifestFileReportsUnwritableDirectory(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{})
	// A regular file where the directory should be.
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteManifest(blocker, "kvstore"); err == nil {
		t.Error("expected an error when the output directory cannot be created")
	}
}

func TestWriteManifestsWith(t *testing.T) {
	m := NewManager("testhost")
	MustRegister(m, kvResource(t, whatIfHandler{newKVHandler(nil)}, ResourceConfig{SetReturn: SetReturnState}))
	MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{Type: "Test/Other"}))

	dir := t.TempDir()
	if err := m.WriteManifests(dir); err != nil {
		t.Fatalf("WriteManifests: %v", err)
	}
	for _, name := range []string{"test.keyvalue.dsc.resource.json", "test.other.dsc.resource.json"} {
		data := readFile(t, filepath.Join(dir, name))
		if strings.Contains(string(data), `"jsonrpc"`) {
			t.Errorf("%s: WriteManifests must use the default options", name)
		}
	}
}

func TestWriteManifestList(t *testing.T) {
	m := NewManager("testhost")
	MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{}))
	dir := t.TempDir()

	if err := m.WriteManifestList(dir, "testhost", ManifestOptions{}); err != nil {
		t.Fatalf("WriteManifestList: %v", err)
	}
	data := readFile(t, filepath.Join(dir, "testhost.dsc.manifests.json"))

	var list ManifestList
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("manifest list does not round-trip: %v", err)
	}
	if len(list.Resources) != 1 || list.Resources[0].Type != "Test/KeyValue" {
		t.Errorf("resources = %+v", list.Resources)
	}
	if list.Resources[0].Get == nil || list.Resources[0].Get.Input != InputStdin {
		t.Errorf("get = %+v", list.Resources[0].Get)
	}
	if !strings.HasSuffix(string(data), "}\n") {
		t.Error("manifest list file must end with a newline")
	}
}

func TestManifestListOmitsEmptySections(t *testing.T) {
	data, err := json.Marshal(ManifestList{})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{}` {
		t.Errorf("empty manifest list = %s, want {}", data)
	}
}
