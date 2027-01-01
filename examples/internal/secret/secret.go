// Package secret implements the example secret DSC resource hosted by the
// multihost example binary. It shows how to model a property that carries a
// secret: the value is a [dsc.SecureString], so it can come from a secureString
// parameter, is never returned, and is redacted by the engine.
//
// Secrets live in a JSON file so the resource is runnable cross-platform with
// no external services. That file holds them in plain text: it is an example,
// not a vault.
package secret

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	dsc "github.com/LibreDsc/dsc-go-rdk"
)

const resourceType = "LibreDsc.Example/Secret"

// Secret is the resource's instance state.
type Secret struct {
	dsc.ExistProperty
	Name    string           `json:"name" description:"The name of the secret."`
	Value   dsc.SecureString `json:"value,omitempty" description:"The secret value: a string or a secureString parameter. Never returned."`
	Version int              `json:"version,omitempty" dsc:"readOnly" description:"How many times the value has been written."`
}

// ExportName names an exported instance after the secret.
func (s Secret) ExportName() string { return s.Name }

// entry is one stored secret.
type entry struct {
	Value   string `json:"value"`
	Version int    `json:"version"`
}

// Handler implements every capability over a JSON file.
//
// It implements Testable because the engine cannot test this resource on its
// own: a write-only property is never part of the actual state, so the
// engine's synthetic test skips it and would never notice a changed value.
// The handler can compare the desired value with the stored one without
// returning either.
type Handler struct{}

// storePath returns the backing file: $SECRETSTORE_PATH or a fixed file in
// the OS temp directory.
func storePath() string {
	if p := os.Getenv("SECRETSTORE_PATH"); p != "" {
		return p
	}
	return filepath.Join(os.TempDir(), "dsc-go-rdk-secretstore.json")
}

func load() (map[string]entry, error) {
	data, err := os.ReadFile(storePath())
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]entry{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read store: %w", err)
	}
	store := map[string]entry{}
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, fmt.Errorf("store file is corrupt: %w", err)
	}
	return store, nil
}

func save(store map[string]entry) error {
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(storePath(), data, 0o600)
}

func requireName(in Secret) error {
	if in.Name == "" {
		return dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "name is required")
	}
	return nil
}

// state is the public view of a stored secret: everything but the value.
func state(name string, stored entry) Secret {
	return Secret{Name: name, Version: stored.Version}
}

// Get reports whether the secret exists and how often it was written. The
// value itself never leaves the store.
func (Handler) Get(_ context.Context, in Secret) (Secret, error) {
	if err := requireName(in); err != nil {
		return in, err
	}
	store, err := load()
	if err != nil {
		return in, err
	}
	stored, ok := store[in.Name]
	if !ok {
		return dsc.NotFound(Secret{Name: in.Name}, resourceType, in.Name)
	}
	return state(in.Name, stored), nil
}

// Test compares the desired value with the stored one.
func (h Handler) Test(ctx context.Context, desired Secret) (dsc.TestResult[Secret], error) {
	actual, err := h.Get(ctx, desired)
	if err != nil {
		return dsc.TestResult[Secret]{}, err
	}
	result := dsc.TestResult[Secret]{ActualState: actual}
	switch {
	case !desired.ShouldExist() && !actual.ShouldExist():
		// absent, as desired
	case desired.ShouldExist() != actual.ShouldExist():
		// The library's comparison skips canonical properties, so a custom
		// test reports existence drift itself.
		result.DifferingProperties = []string{"_exist"}
	case !desired.Value.IsEmpty():
		store, err := load()
		if err != nil {
			return dsc.TestResult[Secret]{}, err
		}
		if store[desired.Name].Value != desired.Value.Value() {
			result.DifferingProperties = []string{"value"}
		}
	}
	return result, nil
}

// Set creates the secret or replaces its value. Writing the value it already
// has changes nothing, so the version only counts real changes.
func (h Handler) Set(ctx context.Context, desired Secret) (Secret, error) {
	if err := requireName(desired); err != nil {
		return desired, err
	}
	store, err := load()
	if err != nil {
		return desired, err
	}
	next, changed, err := plan(store, desired)
	if err != nil {
		return desired, err
	}
	if changed {
		store[desired.Name] = next
		if err := save(store); err != nil {
			return desired, err
		}
		// %v prints a placeholder for a SecureString, never the secret.
		dsc.Logger.Debugf("stored %s (value %v)", desired.Name, desired.Value)
	}
	return h.Get(ctx, desired)
}

// SetWhatIf predicts the state Set would produce without writing anything.
func (Handler) SetWhatIf(_ context.Context, desired Secret) (Secret, error) {
	if err := requireName(desired); err != nil {
		return desired, err
	}
	store, err := load()
	if err != nil {
		return desired, err
	}
	next, _, err := plan(store, desired)
	if err != nil {
		return desired, err
	}
	return state(desired.Name, next), nil
}

// plan works out the entry Set would store and whether it differs from the
// current one. Set and SetWhatIf share it, so the prediction cannot drift
// from what Set does.
func plan(store map[string]entry, desired Secret) (next entry, changed bool, err error) {
	current, exists := store[desired.Name]
	switch {
	case !exists && desired.Value.IsEmpty():
		return entry{}, false, dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "value is required to create secret %s", desired.Name)
	case !exists:
		return entry{Value: desired.Value.Value(), Version: 1}, true, nil
	case desired.Value.IsEmpty() || desired.Value.Value() == current.Value:
		return current, false, nil
	default:
		return entry{Value: desired.Value.Value(), Version: current.Version + 1}, true, nil
	}
}

// Delete removes the secret; deleting an absent secret succeeds.
func (Handler) Delete(_ context.Context, in Secret) error {
	if err := requireName(in); err != nil {
		return err
	}
	store, err := load()
	if err != nil {
		return err
	}
	if _, ok := store[in.Name]; !ok {
		return nil
	}
	delete(store, in.Name)
	return save(store)
}

// DeleteWhatIf reports what Delete would do without touching the store.
func (Handler) DeleteWhatIf(_ context.Context, in Secret) ([]string, error) {
	if err := requireName(in); err != nil {
		return nil, err
	}
	store, err := load()
	if err != nil {
		return nil, err
	}
	stored, ok := store[in.Name]
	if !ok {
		return nil, nil
	}
	return []string{fmt.Sprintf("Would delete secret %q (version %d)", in.Name, stored.Version)}, nil
}

// Export lists every secret by name and version, in name order. Values are
// not exported.
func (Handler) Export(_ context.Context, _ Secret) ([]Secret, error) {
	store, err := load()
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(store))
	for name := range store {
		names = append(names, name)
	}
	sort.Strings(names)
	instances := make([]Secret, 0, len(names))
	for _, name := range names {
		instances = append(instances, state(name, store[name]))
	}
	return instances, nil
}

// Resource builds the configured example resource.
func Resource() *dsc.Resource[Secret] {
	return dsc.MustResource[Secret](Handler{}, dsc.ResourceConfig{
		Type:        resourceType,
		Version:     "0.1.0",
		Description: "Manages secrets in a JSON-file-backed store (example only: values are kept in plain text).",
		Tags:        []string{"example", "secret"},
		SetReturn:   dsc.SetReturnStateAndDiff,
		// The handler's own list of differing properties is the answer; with
		// the default the engine would recompute it from the states.
		TestReturn: dsc.TestReturnStateAndDiff,
		// Export returns everything; the engine applies any export filter.
		ExportFilter: dsc.ExportFilterEngine,
	})
}
