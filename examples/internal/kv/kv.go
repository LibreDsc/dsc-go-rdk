// Package kv implements the example key-value DSC resource shared by the
// kvstore (single-resource) and multihost (multi-resource) example binaries.
// Instances live in a JSON file so the resource is runnable cross-platform
// with no external services.
package kv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	dsc "github.com/LibreDsc/dsc-go-rdk"
)

// KeyValue is the resource's instance state.
type KeyValue struct {
	dsc.ExistProperty
	Key   string `json:"key" description:"The key to manage."`
	Value string `json:"value,omitempty" description:"The value stored under the key."`
}

// Handler implements Gettable, Settable, Deletable, and Exportable over a
// JSON file. It deliberately implements no Testable so the example exercises
// the engine's synthetic test.
type Handler struct{}

// storePath returns the backing file: $KVSTORE_PATH or a fixed file in the
// OS temp directory.
func storePath() string {
	if p := os.Getenv("KVSTORE_PATH"); p != "" {
		return p
	}
	return filepath.Join(os.TempDir(), "dsc-go-rdk-kvstore.json")
}

func load() (map[string]string, error) {
	data, err := os.ReadFile(storePath())
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("failed to read store: %w", err)
	}
	store := map[string]string{}
	if err := json.Unmarshal(data, &store); err != nil {
		return nil, fmt.Errorf("store file is corrupt: %w", err)
	}
	return store, nil
}

func save(store map[string]string) error {
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(storePath(), data, 0o644)
}

// Get reads the value stored under in.Key, returning _exist:false when the
// key is absent.
func (Handler) Get(_ context.Context, in KeyValue) (KeyValue, error) {
	if in.Key == "" {
		return in, dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "key is required")
	}
	store, err := load()
	if err != nil {
		return in, err
	}
	value, ok := store[in.Key]
	if !ok {
		return dsc.NotFound(in, "LibreDsc.Example/KeyValue", in.Key)
	}
	return KeyValue{Key: in.Key, Value: value}, nil
}

// Set stores desired.Value under desired.Key, creating the key if needed.
func (Handler) Set(_ context.Context, desired KeyValue) (KeyValue, error) {
	if desired.Key == "" {
		return desired, dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "key is required")
	}
	store, err := load()
	if err != nil {
		return desired, err
	}
	store[desired.Key] = desired.Value
	if err := save(store); err != nil {
		return desired, err
	}
	dsc.Logger.Debugf("stored %s", desired.Key)
	return KeyValue{Key: desired.Key, Value: desired.Value}, nil
}

// Delete removes in.Key from the store; deleting an absent key succeeds.
func (Handler) Delete(_ context.Context, in KeyValue) error {
	if in.Key == "" {
		return dsc.NewExitCodeErrorf(dsc.ExitInvalidInput, "key is required")
	}
	store, err := load()
	if err != nil {
		return err
	}
	if _, ok := store[in.Key]; !ok {
		return nil // deleting an absent instance succeeds
	}
	delete(store, in.Key)
	return save(store)
}

// Export enumerates every key-value pair in the store as an instance.
func (Handler) Export(_ context.Context, _ KeyValue) ([]KeyValue, error) {
	store, err := load()
	if err != nil {
		return nil, err
	}
	instances := make([]KeyValue, 0, len(store))
	for key, value := range store {
		instances = append(instances, KeyValue{Key: key, Value: value})
	}
	return instances, nil
}

// Resource builds the configured example resource.
func Resource() *dsc.Resource[KeyValue] {
	return dsc.MustResource[KeyValue](Handler{}, dsc.ResourceConfig{
		Type:        "LibreDsc.Example/KeyValue",
		Version:     "0.1.0",
		Description: "Manages keys in a JSON-file-backed key-value store.",
		Tags:        []string{"example", "kv"},
		SetReturn:   dsc.SetReturnStateAndDiff,
	})
}
