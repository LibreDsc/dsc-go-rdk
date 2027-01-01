// Command extras demonstrates the manifest kinds a binary can host next to
// ordinary resources:
//
//   - a secret extension, which answers the secret() configuration function;
//   - an action, an imperative step with what-if support;
//   - an exporter, one resource whose export returns instances of all the
//     others.
//
// Build it, run `extras manifest --out-dir .`, and point DSC_RESOURCE_PATH at
// the folder. State lives in a JSON file ($EXTRAS_STORE_PATH, default: a file
// in the OS temp directory), so the example needs no external services.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	dsc "github.com/LibreDsc/dsc-go-rdk"
)

// store is the example's persistent state.
type store struct {
	Settings    map[string]string `json:"settings"`
	Credentials map[string]string `json:"credentials"`
}

func storePath() string {
	if p := os.Getenv("EXTRAS_STORE_PATH"); p != "" {
		return p
	}
	return filepath.Join(os.TempDir(), "dsc-go-rdk-extras.json")
}

func load() (*store, error) {
	s := &store{Settings: map[string]string{}, Credentials: map[string]string{}}
	data, err := os.ReadFile(storePath())
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read store: %w", err)
	}
	if err := json.Unmarshal(data, s); err != nil {
		return nil, fmt.Errorf("store file is corrupt: %w", err)
	}
	if s.Settings == nil {
		s.Settings = map[string]string{}
	}
	if s.Credentials == nil {
		s.Credentials = map[string]string{}
	}
	return s, nil
}

func (s *store) save() error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(storePath(), data, 0o600)
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// ---------------------------------------------------------------------------
// Resource: Setting — a plain name/value pair.
// ---------------------------------------------------------------------------

// Setting is the instance state of LibreDsc.Example/Setting.
type Setting struct {
	dsc.ExistProperty
	Name  string `json:"name" description:"The name of the setting."`
	Value string `json:"value,omitempty" description:"The value of the setting."`
}

type settingHandler struct{}

func (settingHandler) Get(_ context.Context, in Setting) (Setting, error) {
	if in.Name == "" {
		return in, dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "name is required")
	}
	s, err := load()
	if err != nil {
		return in, err
	}
	value, ok := s.Settings[in.Name]
	if !ok {
		return dsc.NotFound(Setting{Name: in.Name}, "LibreDsc.Example/Setting", in.Name)
	}
	state := Setting{Name: in.Name, Value: value}
	state.SetExist(true)
	return state, nil
}

func (h settingHandler) Set(ctx context.Context, desired Setting) (Setting, error) {
	if desired.Name == "" {
		return desired, dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "name is required")
	}
	s, err := load()
	if err != nil {
		return desired, err
	}
	s.Settings[desired.Name] = desired.Value
	if err := s.save(); err != nil {
		return desired, err
	}
	return h.Get(ctx, desired)
}

func (settingHandler) Delete(_ context.Context, in Setting) error {
	s, err := load()
	if err != nil {
		return err
	}
	delete(s.Settings, in.Name)
	return s.save()
}

func (settingHandler) Export(_ context.Context, _ Setting) ([]Setting, error) {
	s, err := load()
	if err != nil {
		return nil, err
	}
	var all []Setting
	for _, name := range sortedKeys(s.Settings) {
		state := Setting{Name: name, Value: s.Settings[name]}
		state.SetExist(true)
		all = append(all, state)
	}
	return all, nil
}

// ---------------------------------------------------------------------------
// Resource: Credential — carries a secret in a SecureString property.
// ---------------------------------------------------------------------------

// Credential is the instance state of LibreDsc.Example/Credential. Token is
// a dsc.SecureString: a configuration can pass it straight from a
// secureString parameter or the secret() function, and the engine shows it
// as <secureValue> in results.
type Credential struct {
	dsc.ExistProperty
	Name     string           `json:"name" description:"The name of the credential."`
	Token    dsc.SecureString `json:"token,omitempty" description:"The access token. Never returned."`
	TokenSet bool             `json:"token_set,omitempty" description:"Whether a token is stored (read-only)."`
}

// ExportName names exported instances after the credential, so an export
// reads "credential ci" instead of "Credential-0".
func (c Credential) ExportName() string { return "credential " + c.Name }

type credentialHandler struct{}

func (credentialHandler) Get(_ context.Context, in Credential) (Credential, error) {
	if in.Name == "" {
		return in, dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "name is required")
	}
	s, err := load()
	if err != nil {
		return in, err
	}
	token, ok := s.Credentials[in.Name]
	if !ok {
		return dsc.NotFound(Credential{Name: in.Name}, "LibreDsc.Example/Credential", in.Name)
	}
	state := Credential{Name: in.Name, TokenSet: token != ""}
	state.SetExist(true)
	return state, nil
}

func (h credentialHandler) Set(ctx context.Context, desired Credential) (Credential, error) {
	if desired.Name == "" {
		return desired, dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "name is required")
	}
	s, err := load()
	if err != nil {
		return desired, err
	}
	if !desired.Token.IsEmpty() || s.Credentials[desired.Name] == "" {
		s.Credentials[desired.Name] = desired.Token.Value()
	}
	if err := s.save(); err != nil {
		return desired, err
	}
	return h.Get(ctx, desired)
}

func (credentialHandler) Delete(_ context.Context, in Credential) error {
	s, err := load()
	if err != nil {
		return err
	}
	delete(s.Credentials, in.Name)
	return s.save()
}

func (credentialHandler) Export(_ context.Context, _ Credential) ([]Credential, error) {
	s, err := load()
	if err != nil {
		return nil, err
	}
	var all []Credential
	for _, name := range sortedKeys(s.Credentials) {
		state := Credential{Name: name, TokenSet: s.Credentials[name] != ""}
		state.SetExist(true)
		all = append(all, state)
	}
	return all, nil
}

// ---------------------------------------------------------------------------
// Secret extension: answers secret('name'[, 'vault']) from a fixed map.
// ---------------------------------------------------------------------------

// vaults is the example's secret store: vault name -> secret name -> value.
var vaults = map[string]map[string]string{
	"prod": {
		"api-token": "prod-token-0123456789",
		"login":     `{"user":"svc-prod","password":"prod-password"}`,
	},
	"dev": {
		"api-token": "dev-token-abcdefghij",
		"motd":      "first line\nsecond line",
	},
}

// getSecret looks the secret up in the named vault, or in every vault when
// the configuration did not name one.
func getSecret(_ context.Context, name, vault string) (string, bool, error) {
	if vault != "" {
		value, ok := vaults[vault][name]
		return value, ok, nil
	}
	names := make([]string, 0, len(vaults))
	for vaultName := range vaults {
		names = append(names, vaultName)
	}
	sort.Strings(names)
	for _, vaultName := range names {
		if value, ok := vaults[vaultName][name]; ok {
			return value, true, nil
		}
	}
	return "", false, nil
}

// ---------------------------------------------------------------------------
// Action: upper-cases the value of a setting.
// ---------------------------------------------------------------------------

// UppercaseInput is the input of the LibreDsc.Example.Action/Uppercase action.
type UppercaseInput struct {
	Name string `json:"name" description:"The name of the setting to upper-case."`
}

// UppercaseOutput is what the action reports back to the configuration.
type UppercaseOutput struct {
	Name    string `json:"name" description:"The name of the setting."`
	Before  string `json:"before" description:"The value before the action."`
	After   string `json:"after" description:"The value after the action."`
	Changed bool   `json:"changed" description:"Whether the action changed the value."`
}

type uppercaseHandler struct{}

// plan computes what the action does without applying it.
func (uppercaseHandler) plan(in UppercaseInput) (*store, UppercaseOutput, error) {
	s, err := load()
	if err != nil {
		return nil, UppercaseOutput{}, err
	}
	before, ok := s.Settings[in.Name]
	if !ok {
		return nil, UppercaseOutput{}, dsc.NewNotFoundError("LibreDsc.Example/Setting", in.Name)
	}
	after := strings.ToUpper(before)
	return s, UppercaseOutput{Name: in.Name, Before: before, After: after, Changed: before != after}, nil
}

func (h uppercaseHandler) Invoke(_ context.Context, in UppercaseInput) (UppercaseOutput, error) {
	s, out, err := h.plan(in)
	if err != nil {
		return out, err
	}
	s.Settings[in.Name] = out.After
	return out, s.save()
}

// InvokeWhatIf reports what Invoke would do and changes nothing.
func (h uppercaseHandler) InvokeWhatIf(_ context.Context, in UppercaseInput) (UppercaseOutput, error) {
	_, out, err := h.plan(in)
	return out, err
}

// ---------------------------------------------------------------------------
// Action: counts settings. Read-only, so it is safe in every operation.
// ---------------------------------------------------------------------------

// CountInput is the input of the LibreDsc.Example.Action/CountSettings
// action. Every property is optional, so an instance may leave out its
// properties altogether.
type CountInput struct {
	Prefix string `json:"prefix,omitempty" description:"Only count settings whose name starts with this prefix."`
}

// CountOutput is what the action reports back to the configuration.
type CountOutput struct {
	Count int      `json:"count" description:"The number of matching settings."`
	Names []string `json:"names" description:"The names of the matching settings."`
}

type countHandler struct{}

func (countHandler) Invoke(_ context.Context, in CountInput) (CountOutput, error) {
	s, err := load()
	if err != nil {
		return CountOutput{}, err
	}
	out := CountOutput{Names: []string{}}
	for _, name := range sortedKeys(s.Settings) {
		if strings.HasPrefix(name, in.Prefix) {
			out.Names = append(out.Names, name)
		}
	}
	out.Count = len(out.Names)
	return out, nil
}

// InvokeWhatIf is Invoke: counting changes nothing.
func (h countHandler) InvokeWhatIf(ctx context.Context, in CountInput) (CountOutput, error) {
	return h.Invoke(ctx, in)
}

func main() {
	m := dsc.NewManager("extras",
		dsc.WithDescription("Example DSC host with a secret extension, an action, and an exporter"),
		dsc.WithAuthor("LibreDsc"))

	dsc.MustRegister(m, dsc.MustResource[Setting](settingHandler{}, dsc.ResourceConfig{
		Type:        "LibreDsc.Example/Setting",
		Version:     "0.1.0",
		Description: "Manages name/value settings in a JSON file.",
		Tags:        []string{"example"},
		SetReturn:   dsc.SetReturnStateAndDiff,
	}))
	dsc.MustRegister(m, dsc.MustResource[Credential](credentialHandler{}, dsc.ResourceConfig{
		Type:        "LibreDsc.Example/Credential",
		Version:     "0.1.0",
		Description: "Manages credentials whose token is a secure string.",
		Tags:        []string{"example"},
		SetReturn:   dsc.SetReturnStateAndDiff,
	}))

	dsc.MustRegisterSecretExtension(m, dsc.ExtensionConfig{
		Type:        "LibreDsc.Example/Vault",
		Version:     "0.1.0",
		Description: "Retrieves example secrets for the secret() function.",
		Tags:        []string{"example"},
	}, dsc.SecretProviderFunc(getSecret))

	dsc.MustRegisterAction(m, dsc.MustAction[UppercaseInput, UppercaseOutput](uppercaseHandler{}, dsc.ActionConfig{
		Type:        "LibreDsc.Example.Action/Uppercase",
		Version:     "0.1.0",
		Description: "Upper-cases the value of a setting.",
		Tags:        []string{"example"},
	}))

	dsc.MustRegisterAction(m, dsc.MustAction[CountInput, CountOutput](countHandler{}, dsc.ActionConfig{
		Type:        "LibreDsc.Example.Action/CountSettings",
		Version:     "0.1.0",
		Description: "Counts the settings in the store.",
		Tags:        []string{"example"},
		// The engine fails a configuration operation that an action in the
		// document does not list. This one only reads, so it can take part
		// in get and test as well as set.
		Operations: []dsc.ActionOperation{dsc.ActionOnGet, dsc.ActionOnSet, dsc.ActionOnTest},
	}))

	dsc.MustRegisterExporter(m, dsc.ExporterConfig{
		Type:        "LibreDsc.Example/Everything",
		Version:     "0.1.0",
		Description: "Exports every resource this binary manages.",
		Tags:        []string{"example"},
		// Credentials are left out unless asked for by name: an exported
		// credential has no token, so it cannot be applied as it is.
		Exclude: []string{"LibreDsc.Example/Credential"},
	})

	m.Main()
}
