package dsc

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Manifest file name suffixes the DSC engine discovers.
const (
	resourceManifestSuffix  = ".dsc.resource.json"
	extensionManifestSuffix = ".dsc.extension.json"
	actionManifestSuffix    = ".dsc.action.json"
	manifestListSuffix      = ".dsc.manifests.json"
)

// manifestBaseName is the conventional file base name for a type name:
// lowercased, with '/' replaced by '.'.
func manifestBaseName(typeName string) string {
	return strings.ToLower(strings.ReplaceAll(typeName, "/", "."))
}

// ManifestFileName returns the conventional manifest file name for a
// resource type: lowercased, '/' replaced with '.', suffixed with
// ".dsc.resource.json" (e.g. "myorg.example.keyvalue.dsc.resource.json").
func ManifestFileName(resourceType string) string {
	return manifestBaseName(resourceType) + resourceManifestSuffix
}

// ExtensionManifestFileName returns the conventional manifest file name for
// an extension type, suffixed with ".dsc.extension.json".
func ExtensionManifestFileName(extensionType string) string {
	return manifestBaseName(extensionType) + extensionManifestSuffix
}

// ActionManifestFileName returns the conventional manifest file name for an
// action type, suffixed with ".dsc.action.json".
func ActionManifestFileName(actionType string) string {
	return manifestBaseName(actionType) + actionManifestSuffix
}

// ManifestListFileName returns the file name of a manifest list: name
// suffixed with ".dsc.manifests.json".
func ManifestListFileName(name string) string {
	return name + manifestListSuffix
}

// ManifestList is the *.dsc.manifests.json document: every manifest of a
// binary in one file (DSC 3.2+). Engines that predate actions ignore the
// actions list.
type ManifestList struct {
	Resources  []*Manifest          `json:"resources,omitempty"`
	Extensions []*ExtensionManifest `json:"extensions,omitempty"`
	Actions    []*ActionManifest    `json:"actions,omitempty"`
}

// writeManifestDocument writes one manifest document, pretty-printed, into
// dir under fileName. The directory is created if needed.
func writeManifestDocument(dir, fileName string, doc any) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("dsc: failed to create manifest directory: %w", err)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("dsc: failed to marshal %s: %w", fileName, err)
	}
	path := filepath.Join(dir, fileName)
	if err := os.WriteFile(path, append(data, '\n'), 0o644); err != nil {
		return fmt.Errorf("dsc: failed to write %s: %w", path, err)
	}
	return nil
}

// WriteManifestFile writes one resource manifest, pretty-printed, into dir
// using the conventional file name. The directory is created if needed.
func WriteManifestFile(m *Manifest, dir string) error {
	return writeManifestDocument(dir, ManifestFileName(m.Type), m)
}

// Manifest returns the resource's manifest for a single-resource binary
// named executable.
func (r *Resource[T]) Manifest(executable string) *Manifest {
	return r.buildManifest(executable, false, ManifestOptions{})
}

// WriteManifest writes the single-resource manifest file into dir.
func (r *Resource[T]) WriteManifest(dir, executable string) error {
	return WriteManifestFile(r.Manifest(executable), dir)
}
