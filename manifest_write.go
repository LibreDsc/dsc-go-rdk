package dsc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ManifestFileName returns the conventional manifest file name for a
// resource type: lowercased, '/' replaced with '.', suffixed with
// ".dsc.resource.json" (e.g. "myorg.example.keyvalue.dsc.resource.json").
func ManifestFileName(resourceType string) string {
	name := strings.ToLower(strings.ReplaceAll(resourceType, "/", "."))
	return name + ".dsc.resource.json"
}

// WriteManifestFile writes one manifest, pretty-printed, into dir using the
// conventional file name. The directory is created if needed.
func WriteManifestFile(m *Manifest, dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("dsc: failed to create manifest directory: %w", err)
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return fmt.Errorf("dsc: failed to marshal manifest for %s: %w", m.Type, err)
	}
	path := filepath.Join(dir, ManifestFileName(m.Type))
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("dsc: failed to write %s: %w", path, err)
	}
	return nil
}

// Manifest returns the resource's manifest for a single-resource binary
// named executable.
func (r *Resource[T]) Manifest(executable string) *Manifest {
	return r.buildManifest(executable, false)
}

// WriteManifest writes the single-resource manifest file into dir.
func (r *Resource[T]) WriteManifest(dir, executable string) error {
	return WriteManifestFile(r.Manifest(executable), dir)
}
