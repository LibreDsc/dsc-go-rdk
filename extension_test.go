package dsc

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// extrasManager wires a manager with in-memory streams for the extension,
// action, and exporter tests.
func extrasManager(t *testing.T, stdin []byte, opts ...ManagerOption) (*Manager, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	m := NewManager("testhost", opts...)
	var out, errBuf bytes.Buffer
	m.stdout = &out
	m.stderr = &errBuf
	m.stdin = func() []byte { return stdin }
	return m, &out, &errBuf
}

// extrasTraces redirects the package logger to a buffer at trace level for
// the duration of the test.
func extrasTraces(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	Logger.SetOutput(&buf)
	Logger.SetLevel(TraceTrace)
	t.Cleanup(func() {
		Logger.SetOutput(os.Stderr)
		Logger.SetLevel(ParseTraceLevel(os.Getenv("DSC_TRACE_LEVEL")))
	})
	return &buf
}

// extrasDoc marshals v and decodes it into a generic document.
func extrasDoc(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return doc
}

// extrasMapVault is a secret provider over vault -> name -> value.
type extrasMapVault map[string]map[string]string

func (v extrasMapVault) GetSecret(_ context.Context, name, vault string) (string, bool, error) {
	if vault != "" {
		value, ok := v[vault][name]
		return value, ok, nil
	}
	for _, secrets := range v {
		if value, ok := secrets[name]; ok {
			return value, true, nil
		}
	}
	return "", false, nil
}

var extrasVault = extrasMapVault{"prod": {
	"token":     "s3cr3t-value",
	"empty":     "",
	"multiline": "line one\nline two",
	"carriage":  "line one\rline two",
}}

func extrasSecretConfig() ExtensionConfig {
	return ExtensionConfig{
		Type:        "Test.Vault/Secrets",
		Version:     "1.2.3",
		Description: "Test secrets",
		Tags:        []string{"test", "secret"},
	}
}

// engineExtensionManifestFields are the top-level fields of the engine's
// extension manifest since DSC 3.2. The engine rejects a manifest that has
// any other field.
var engineExtensionManifestFields = []string{
	"$schema", "type", "version", "condition", "deprecationMessage", "description", "tags",
	"discover", "import", "importParameters", "secret", "exitCodes", "metadata",
}

func extrasOnlyKeys(t *testing.T, what string, doc map[string]any, allowed []string) {
	t.Helper()
	for key := range doc {
		if !slices.Contains(allowed, key) {
			t.Errorf("%s has field %q, which the engine does not accept", what, key)
		}
	}
}

func TestSecretExtensionManifest(t *testing.T) {
	m, _, _ := extrasManager(t, nil, WithAuthor("Test Author"))
	cfg := extrasSecretConfig()
	cfg.Condition = "[equals(1, 1)]"
	cfg.DeprecationMessage = "use Test.Vault/Secrets2"
	MustRegisterSecretExtension(m, cfg, extrasVault)

	manifests := m.ExtensionManifests()
	if len(manifests) != 1 {
		t.Fatalf("got %d extension manifests, want 1", len(manifests))
	}
	doc := extrasDoc(t, manifests[0])
	extrasOnlyKeys(t, "extension manifest", doc, engineExtensionManifestFields)

	if doc["$schema"] != ExtensionManifestSchemaURI {
		t.Errorf("$schema = %v", doc["$schema"])
	}
	if doc["type"] != "Test.Vault/Secrets" || doc["version"] != "1.2.3" || doc["description"] != "Test secrets" {
		t.Errorf("identity = %v / %v / %v", doc["type"], doc["version"], doc["description"])
	}
	if doc["condition"] != "[equals(1, 1)]" || doc["deprecationMessage"] != "use Test.Vault/Secrets2" {
		t.Errorf("condition/deprecationMessage = %v / %v", doc["condition"], doc["deprecationMessage"])
	}
	if !reflect.DeepEqual(doc["tags"], []any{"test", "secret"}) {
		t.Errorf("tags = %v", doc["tags"])
	}

	// The engine requires exactly one name argument and accepts one vault
	// argument; the flags are the ones the secret subcommand parses.
	secret := doc["secret"].(map[string]any)
	if secret["executable"] != "testhost" {
		t.Errorf("secret.executable = %v", secret["executable"])
	}
	wantArgs := []any{
		"secret", "--extension", "Test.Vault/Secrets",
		map[string]any{"nameArg": "--name"},
		map[string]any{"vaultArg": "--vault"},
	}
	if !reflect.DeepEqual(secret["args"], wantArgs) {
		t.Errorf("secret.args = %v, want %v", secret["args"], wantArgs)
	}
	extrasOnlyKeys(t, "secret method", secret, []string{"executable", "args"})

	for _, code := range []string{"0", "1", "2", "4", "6"} {
		if _, ok := doc["exitCodes"].(map[string]any)[code]; !ok {
			t.Errorf("exitCodes missing %s", code)
		}
	}

	// The extension manifest schema has no author field: the manager-wide
	// author must land in metadata, not at the top level.
	if !reflect.DeepEqual(doc["metadata"], map[string]any{"author": "Test Author"}) {
		t.Errorf("metadata = %v, want the author", doc["metadata"])
	}
}

func TestExtensionManifestAuthorHandling(t *testing.T) {
	t.Run("no author and no metadata writes no metadata", func(t *testing.T) {
		doc := extrasDoc(t, &ExtensionManifest{SchemaURI: ExtensionManifestSchemaURI, Type: "A/B", Version: "0.1.0"})
		if _, ok := doc["metadata"]; ok {
			t.Errorf("metadata present: %v", doc["metadata"])
		}
		if _, ok := doc["author"]; ok {
			t.Error("author must never be a top-level field")
		}
	})

	t.Run("author joins existing metadata without changing the map", func(t *testing.T) {
		metadata := map[string]any{"team": "platform"}
		doc := extrasDoc(t, ExtensionManifest{Type: "A/B", Version: "0.1.0", Author: "Me", Metadata: metadata})
		want := map[string]any{"team": "platform", "author": "Me"}
		if !reflect.DeepEqual(doc["metadata"], want) {
			t.Errorf("metadata = %v, want %v", doc["metadata"], want)
		}
		if len(metadata) != 1 {
			t.Errorf("the caller's metadata map was modified: %v", metadata)
		}
	})

	t.Run("an author entry in metadata wins", func(t *testing.T) {
		doc := extrasDoc(t, ExtensionManifest{Type: "A/B", Version: "0.1.0", Author: "Me", Metadata: map[string]any{"author": "Them"}})
		if got := doc["metadata"].(map[string]any)["author"]; got != "Them" {
			t.Errorf("metadata.author = %v, want Them", got)
		}
	})

	t.Run("config author is used before the manager default", func(t *testing.T) {
		m, _, _ := extrasManager(t, nil, WithAuthor("Manager Author"))
		cfg := extrasSecretConfig()
		cfg.Author = "Config Author"
		cfg.Metadata = map[string]any{"team": "platform"}
		MustRegisterSecretExtension(m, cfg, extrasVault)
		doc := extrasDoc(t, m.ExtensionManifests()[0])
		want := map[string]any{"team": "platform", "author": "Config Author"}
		if !reflect.DeepEqual(doc["metadata"], want) {
			t.Errorf("metadata = %v, want %v", doc["metadata"], want)
		}
	})
}

func TestSecretArgRoundTrip(t *testing.T) {
	args := []SecretArg{SecretStringArg("secret"), SecretNameArg("--name"), SecretVaultArg("--vault")}
	data, err := json.Marshal(args)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if got := string(data); got != `["secret",{"nameArg":"--name"},{"vaultArg":"--vault"}]` {
		t.Errorf("marshaled args = %s", got)
	}
	var back []SecretArg
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if !reflect.DeepEqual(back, args) {
		t.Errorf("round trip = %+v, want %+v", back, args)
	}

	for _, bad := range []string{`{"jsonInputArg":"--input"}`, `{"nameArg":"--name","vaultArg":"--vault"}`, `5`, `{}`} {
		var arg SecretArg
		if err := json.Unmarshal([]byte(bad), &arg); err == nil {
			t.Errorf("unmarshal %s: expected an error", bad)
		}
	}
}

func TestRegisterSecretExtensionValidation(t *testing.T) {
	valid := extrasSecretConfig()
	tests := []struct {
		name     string
		mutate   func(*ExtensionConfig)
		provider SecretProvider
		wantErr  string
	}{
		{"nil provider", func(*ExtensionConfig) {}, nil, "secret provider must not be nil"},
		{"bad type", func(c *ExtensionConfig) { c.Type = "NoSlash" }, extrasVault, "invalid extension type"},
		{"bad version", func(c *ExtensionConfig) { c.Version = "1.0" }, extrasVault, "invalid version"},
		{"bad tag", func(c *ExtensionConfig) { c.Tags = []string{"has space"} }, extrasVault, "invalid tag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _, _ := extrasManager(t, nil)
			cfg := valid
			tt.mutate(&cfg)
			err := RegisterSecretExtension(m, cfg, tt.provider)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want one containing %q", err, tt.wantErr)
			}
			if len(m.ExtensionTypes()) != 0 {
				t.Error("an invalid extension must not be registered")
			}
		})
	}

	t.Run("nil manager", func(t *testing.T) {
		if err := RegisterSecretExtension(nil, valid, extrasVault); err == nil {
			t.Error("expected an error")
		}
	})

	t.Run("duplicate type", func(t *testing.T) {
		m, _, _ := extrasManager(t, nil)
		MustRegisterSecretExtension(m, valid, extrasVault)
		if err := RegisterSecretExtension(m, valid, extrasVault); err == nil {
			t.Error("expected an error for a type registered twice")
		}
	})

	t.Run("type already used by a resource", func(t *testing.T) {
		m, _, _ := extrasManager(t, nil)
		MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{}))
		cfg := valid
		cfg.Type = "Test/KeyValue"
		if err := RegisterSecretExtension(m, cfg, extrasVault); err == nil {
			t.Error("expected an error for a type a resource already uses")
		}
	})

	t.Run("must variant panics", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("expected a panic")
			}
		}()
		m, _, _ := extrasManager(t, nil)
		MustRegisterSecretExtension(m, valid, nil)
	})
}

func TestRunSecret(t *testing.T) {
	failing := errors.New("vault is sealed")

	tests := []struct {
		name     string
		args     []string
		provider SecretProvider
		rules    []ExitCodeRule
		wantCode ExitCode
		wantOut  string
	}{
		{
			name:     "found prints the value as one line",
			args:     []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "token", "--vault", "prod"},
			provider: extrasVault, wantCode: ExitSuccess, wantOut: "s3cr3t-value\n",
		},
		{
			name:     "extension selector is optional with one extension",
			args:     []string{"secret", "--name", "token"},
			provider: extrasVault, wantCode: ExitSuccess, wantOut: "s3cr3t-value\n",
		},
		{
			name:     "not found prints nothing and succeeds",
			args:     []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "absent"},
			provider: extrasVault, wantCode: ExitSuccess, wantOut: "",
		},
		{
			name:     "unknown vault prints nothing and succeeds",
			args:     []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "token", "--vault", "dev"},
			provider: extrasVault, wantCode: ExitSuccess, wantOut: "",
		},
		{
			name:     "an empty secret is an empty line, not a missing secret",
			args:     []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "empty", "--vault", "prod"},
			provider: extrasVault, wantCode: ExitSuccess, wantOut: "\n",
		},
		{
			name:     "a line feed in the value is rejected",
			args:     []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "multiline", "--vault", "prod"},
			provider: extrasVault, wantCode: ExitResourceError, wantOut: "",
		},
		{
			name:     "a carriage return in the value is rejected",
			args:     []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "carriage", "--vault", "prod"},
			provider: extrasVault, wantCode: ExitResourceError, wantOut: "",
		},
		{
			name: "provider error maps through the exit code rules",
			args: []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "token"},
			provider: SecretProviderFunc(func(context.Context, string, string) (string, bool, error) {
				return "", false, failing
			}),
			rules:    []ExitCodeRule{RuleForSentinel(failing, ExitCode(42), "Vault is sealed")},
			wantCode: ExitCode(42), wantOut: "",
		},
		{
			name: "provider error without a rule is a resource error",
			args: []string{"secret", "--extension", "Test.Vault/Secrets", "--name", "token"},
			provider: SecretProviderFunc(func(context.Context, string, string) (string, bool, error) {
				return "", false, failing
			}),
			wantCode: ExitResourceError, wantOut: "",
		},
		{
			name:     "missing name is invalid input",
			args:     []string{"secret", "--extension", "Test.Vault/Secrets"},
			provider: extrasVault, wantCode: ExitInvalidInput, wantOut: "",
		},
		{
			name:     "unknown extension",
			args:     []string{"secret", "--extension", "No/Such", "--name", "token"},
			provider: extrasVault, wantCode: ExitError, wantOut: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			traces := extrasTraces(t)
			m, out, _ := extrasManager(t, nil)
			cfg := extrasSecretConfig()
			cfg.ExitCodes = tt.rules
			MustRegisterSecretExtension(m, cfg, tt.provider)

			if code := m.Run(tt.args); code != int(tt.wantCode) {
				t.Errorf("exit code = %d, want %d (traces: %s)", code, tt.wantCode, traces.String())
			}
			if got := out.String(); got != tt.wantOut {
				t.Errorf("stdout = %q, want %q", got, tt.wantOut)
			}
			// The secret value goes to stdout only, never to the traces.
			for _, secret := range []string{"s3cr3t-value", "line one", "line two"} {
				if strings.Contains(traces.String(), secret) {
					t.Errorf("traces leak the secret value: %s", traces.String())
				}
			}
		})
	}
}

func TestRunSecretPassesNameAndVault(t *testing.T) {
	var gotName, gotVault string
	provider := SecretProviderFunc(func(_ context.Context, name, vault string) (string, bool, error) {
		gotName, gotVault = name, vault
		return "v", true, nil
	})
	m, _, _ := extrasManager(t, nil)
	MustRegisterSecretExtension(m, extrasSecretConfig(), provider)

	if code := m.Run([]string{"secret", "--extension", "Test.Vault/Secrets", "--name", "scope/key", "--vault", "my vault"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if gotName != "scope/key" || gotVault != "my vault" {
		t.Errorf("provider got (%q, %q)", gotName, gotVault)
	}

	// Without --vault the provider sees an empty vault.
	if code := m.Run([]string{"secret", "--name", "key"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if gotName != "key" || gotVault != "" {
		t.Errorf("provider got (%q, %q), want an empty vault", gotName, gotVault)
	}
}

func TestSecretSelectorRequiredWithSeveralExtensions(t *testing.T) {
	m, out, errBuf := extrasManager(t, nil)
	MustRegisterSecretExtension(m, extrasSecretConfig(), extrasVault)
	second := extrasSecretConfig()
	second.Type = "Test.Vault/Other"
	MustRegisterSecretExtension(m, second, extrasMapVault{"prod": {"token": "other-value"}})

	if code := m.Run([]string{"secret", "--name", "token"}); code != int(ExitError) {
		t.Errorf("exit code = %d, want %d", code, ExitError)
	}
	if !strings.Contains(errBuf.String(), "Test.Vault/Other") {
		t.Errorf("stderr should list the registered extensions: %q", errBuf.String())
	}
	if code := m.Run([]string{"secret", "--extension", "Test.Vault/Other", "--name", "token"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if got := out.String(); got != "other-value\n" {
		t.Errorf("stdout = %q", got)
	}
}

func TestWriteManifestsIncludesEveryKind(t *testing.T) {
	m, _, _ := extrasManager(t, nil)
	MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{}))
	MustRegisterSecretExtension(m, extrasSecretConfig(), extrasVault)
	MustRegisterAction(m, MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, extrasEchoConfig()))
	MustRegisterExporter(m, ExporterConfig{Type: "Test/Everything", Version: "0.1.0"})

	dir := t.TempDir()
	if err := m.WriteManifests(dir); err != nil {
		t.Fatalf("WriteManifests: %v", err)
	}
	for _, name := range []string{
		"test.keyvalue.dsc.resource.json",
		"test.everything.dsc.resource.json",
		"test.vault.secrets.dsc.extension.json",
		"test.action.echo.dsc.action.json",
	} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("manifest file %s missing: %v", name, err)
		}
	}

	listDir := t.TempDir()
	if err := m.WriteManifestList(listDir, "bundle", ManifestOptions{}); err != nil {
		t.Fatalf("WriteManifestList: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(listDir, "bundle.dsc.manifests.json"))
	if err != nil {
		t.Fatalf("read manifest list: %v", err)
	}
	var list struct {
		Resources  []map[string]any `json:"resources"`
		Extensions []map[string]any `json:"extensions"`
		Actions    []map[string]any `json:"actions"`
	}
	if err := json.Unmarshal(data, &list); err != nil {
		t.Fatalf("decode manifest list: %v", err)
	}
	if len(list.Resources) != 2 || len(list.Extensions) != 1 || len(list.Actions) != 1 {
		t.Fatalf("manifest list holds %d resources, %d extensions, %d actions; want 2, 1, 1",
			len(list.Resources), len(list.Extensions), len(list.Actions))
	}
	if list.Resources[1]["kind"] != ManifestKindExporter {
		t.Errorf("second resource kind = %v, want the exporter", list.Resources[1]["kind"])
	}
	if list.Extensions[0]["type"] != "Test.Vault/Secrets" || list.Actions[0]["type"] != "Test.Action/Echo" {
		t.Errorf("extension/action = %v / %v", list.Extensions[0]["type"], list.Actions[0]["type"])
	}
}
