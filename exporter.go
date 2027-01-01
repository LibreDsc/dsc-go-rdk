package dsc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// ExporterConfig declares an exporter resource: a resource of kind
// "exporter" whose export operation returns complete instances of the other
// resources registered on the same manager, so one command exports
// everything the binary can manage (DSC 3.1+).
//
// The export input is optional: {"types": ["Owner/Name", "Owner/Prefix*"]}
// limits the export to the matching resource types.
type ExporterConfig struct {
	// Type is the fully-qualified exporter type name, e.g.
	// "MyOrg.Storage/All". Same format as a resource type.
	Type string

	// Version is the exporter's semantic version, e.g. "0.1.0".
	Version string

	// Description of the exporter, surfaced in the manifest.
	Description string

	// Tags for discovery; each must match ^\w+$.
	Tags []string

	// Author of the exporter. Empty falls back to the manager-wide author
	// set with [WithAuthor].
	Author string

	// Exclude lists resource types the exporter skips unless the input names
	// them explicitly, for example types whose export needs a filter or is
	// expensive. Entries compare case-insensitively and may use * wildcards.
	Exclude []string

	// ExitCodes maps export errors to custom exit codes, checked in order.
	// The errors are the ones the exported resources return, so pass the
	// rules those resources use.
	ExitCodes []ExitCodeRule
}

// exporterInput is the export input of an exporter resource.
type exporterInput struct {
	Types []string `json:"types,omitempty" description:"Limits the export to these resource types. Names compare case-insensitively and may use * wildcards, such as \"MyOrg.Storage/*\". A type named without a wildcard is exported even when the exporter excludes it by default, and its failure fails the export."`
}

// exportedInstance is one line of an exporter's output: a complete resource
// instance as it appears in a configuration document.
type exportedInstance struct {
	Type       string         `json:"type"`
	Name       string         `json:"name"`
	Properties map[string]any `json:"properties"`
}

// exporter is a resource of kind "exporter" over the other resources of a
// manager. It implements the type-erased resource view, so it is hosted,
// selected, and listed like any other resource.
type exporter struct {
	cfg     ExporterConfig
	manager *Manager
	schema  map[string]any
}

// RegisterExporter adds an exporter resource to the manager. It covers every
// exportable resource registered on the manager, including ones registered
// after it.
func RegisterExporter(m *Manager, cfg ExporterConfig) error {
	if m == nil {
		return fmt.Errorf("dsc: manager must not be nil")
	}
	if err := validateIdentity("exporter", cfg.Type, cfg.Version, cfg.Tags); err != nil {
		return err
	}
	for _, pattern := range cfg.Exclude {
		if strings.TrimSpace(pattern) == "" {
			return fmt.Errorf("dsc: %s: Exclude must not contain an empty entry", cfg.Type)
		}
	}
	schema, err := GenerateSchema[exporterInput](SchemaOptions{
		SchemaDescription: "Input for the export operation of the " + cfg.Type + " exporter.",
	})
	if err != nil {
		return fmt.Errorf("dsc: %s: %w", cfg.Type, err)
	}
	return m.addResource(&exporter{cfg: cfg, manager: m, schema: schema})
}

// MustRegisterExporter is [RegisterExporter] but panics on configuration
// errors.
func MustRegisterExporter(m *Manager, cfg ExporterConfig) {
	if err := RegisterExporter(m, cfg); err != nil {
		panic(err)
	}
}

func (e *exporter) typeName() string    { return e.cfg.Type }
func (e *exporter) schemaDocument() any { return e.schema }

// exportable is false: an exporter returns instances of other resources, not
// of itself, so exporters never cover each other.
func (e *exporter) exportable() bool { return false }

func (e *exporter) exportStates(context.Context, json.RawMessage) ([]map[string]any, error) {
	return nil, NewExitCodeErrorf(ExitError, "exporter %s has no instances of its own", e.cfg.Type)
}

func (e *exporter) exitCodeFor(err error, fallback ExitCode) ExitCode {
	return resolveExitCode(err, e.cfg.ExitCodes, fallback)
}

// buildManifest produces the exporter's manifest: kind "exporter" with only
// the export operation, and the export input schema as the instance schema
// (the engine validates export input against it).
func (e *exporter) buildManifest(executable string, multi bool, _ ManifestOptions) *Manifest {
	return &Manifest{
		SchemaURI:   ManifestSchemaURI,
		Type:        e.cfg.Type,
		Version:     e.cfg.Version,
		Kind:        ManifestKindExporter,
		Description: e.cfg.Description,
		Author:      e.cfg.Author,
		Tags:        e.cfg.Tags,
		Export: &ManifestExportMethod{
			Executable: executable,
			Args:       methodArgs(opExport, e.cfg.Type, multi),
			Input:      InputStdin,
		},
		ExitCodes: mergeExitCodes(e.cfg.ExitCodes),
		Schema:    &ManifestSchema{Embedded: e.schema},
	}
}

func (e *exporter) run(ctx context.Context, op operation, input json.RawMessage, _ bool, out io.Writer) error {
	switch op {
	case opSchema:
		return writeJSONLine(out, e.schema)
	case opExport:
		return e.runExport(ctx, input, out)
	default:
		return NewExitCodeErrorf(ExitError, "exporter %s only implements export", e.cfg.Type)
	}
}

// runExport writes one complete resource instance per line for every
// selected resource.
func (e *exporter) runExport(ctx context.Context, input json.RawMessage, out io.Writer) error {
	var filter exporterInput
	if len(input) > 0 {
		if err := json.Unmarshal(input, &filter); err != nil {
			return NewExitCodeErrorf(ExitJSONError, "failed to parse input as %s export input: %v", e.cfg.Type, err)
		}
	}
	selected, err := e.selectResources(filter.Types)
	if err != nil {
		return err
	}

	for _, sel := range selected {
		resourceType := sel.res.typeName()
		states, err := sel.res.exportStates(ctx, nil)
		if err != nil {
			if sel.explicit {
				return fmt.Errorf("export of %s failed: %w", resourceType, err)
			}
			// One unavailable API must not sink the export of everything else.
			Logger.Warnf("skipping %s: export failed: %v", resourceType, err)
			continue
		}
		Logger.Debugf("exported %d instance(s) of %s", len(states), resourceType)

		names := make(map[string]bool, len(states))
		for i, state := range states {
			name, _ := state["_name"].(string)
			delete(state, "_name")
			if name == "" {
				name = fmt.Sprintf("%s-%d", shortTypeName(resourceType), i)
			}
			name = uniqueName(name, names)
			instance := exportedInstance{
				Type: resourceType,
				// exportStates already escaped a name that reads as an expression.
				Name:       name,
				Properties: escapeExpressions(state).(map[string]any),
			}
			if err := writeJSONLine(out, instance); err != nil {
				return err
			}
		}
	}
	return nil
}

// selection is one resource an exporter run covers.
type selection struct {
	res resource
	// explicit is true when the input named the type without a wildcard.
	explicit bool
}

// selectResources resolves the requested type patterns to resources, in
// registration order. Without patterns it selects every exportable resource
// the exporter does not exclude. A type named without a wildcard is selected
// even when excluded; a wildcard never overrides the exclusions.
func (e *exporter) selectResources(patterns []string) ([]selection, error) {
	matched := make([]bool, len(patterns))
	var selected []selection

	for _, name := range e.manager.order {
		res := e.manager.resources[name]
		if !res.exportable() {
			continue
		}
		if len(patterns) == 0 {
			if !e.excluded(name) {
				selected = append(selected, selection{res: res})
			}
			continue
		}

		explicit, byWildcard := false, false
		for i, pattern := range patterns {
			if !wildcardMatch(pattern, name) {
				continue
			}
			matched[i] = true
			if strings.Contains(pattern, "*") {
				byWildcard = true
			} else {
				explicit = true
			}
		}
		if explicit || (byWildcard && !e.excluded(name)) {
			selected = append(selected, selection{res: res, explicit: explicit})
		}
	}

	// A pattern that selects nothing is almost certainly a mistake: report
	// it instead of returning a silently smaller export.
	for i, pattern := range patterns {
		if matched[i] {
			continue
		}
		if res, ok := e.lookupResource(pattern); ok && !res.exportable() {
			return nil, NewExitCodeErrorf(ExitInvalidInput, "%s cannot be exported by %s: it does not implement export", res.typeName(), e.cfg.Type)
		}
		return nil, NewExitCodeErrorf(ExitInvalidInput, "no exportable resource type matches %q; exportable types: %s", pattern, strings.Join(e.exportableTypes(), ", "))
	}
	return selected, nil
}

// excluded reports whether the exporter skips the type by default.
func (e *exporter) excluded(resourceType string) bool {
	for _, pattern := range e.cfg.Exclude {
		if wildcardMatch(pattern, resourceType) {
			return true
		}
	}
	return false
}

// lookupResource finds a registered resource by name, ignoring case.
func (e *exporter) lookupResource(resourceType string) (resource, bool) {
	for _, name := range e.manager.order {
		if strings.EqualFold(name, resourceType) {
			return e.manager.resources[name], true
		}
	}
	return nil, false
}

// exportableTypes lists the resource types the exporter can cover, in
// registration order.
func (e *exporter) exportableTypes() []string {
	var types []string
	for _, name := range e.manager.order {
		if e.manager.resources[name].exportable() {
			types = append(types, name)
		}
	}
	return types
}

// shortTypeName is the part of a type name after the slash, which the engine
// also uses for generated instance names.
func shortTypeName(resourceType string) string {
	if i := strings.LastIndex(resourceType, "/"); i >= 0 {
		return resourceType[i+1:]
	}
	return resourceType
}

// uniqueName returns name, or name with a numeric suffix when taken already
// holds it, and records the result. Instances of one type in a configuration
// document must have distinct names.
func uniqueName(name string, taken map[string]bool) string {
	candidate := name
	for n := 2; taken[candidate]; n++ {
		candidate = fmt.Sprintf("%s (%d)", name, n)
	}
	taken[candidate] = true
	return candidate
}

// wildcardMatch reports whether text matches pattern, where * matches any
// run of characters, ignoring case.
func wildcardMatch(pattern, text string) bool {
	p := []rune(strings.ToLower(pattern))
	t := []rune(strings.ToLower(text))
	pi, ti := 0, 0
	star, starText := -1, 0
	for ti < len(t) {
		switch {
		case pi < len(p) && p[pi] == '*':
			star, starText = pi, ti
			pi++
		case pi < len(p) && p[pi] == t[ti]:
			pi++
			ti++
		case star >= 0:
			// Backtrack: let the last * take one more character.
			starText++
			pi, ti = star+1, starText
		default:
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}

// escapeExpressions returns value with every string that a configuration
// document would read as an expression escaped, recursing into objects and
// arrays. The engine does this for the output of an ordinary export, but
// takes the instances of an exporter as they are.
func escapeExpressions(value any) any {
	switch v := value.(type) {
	case string:
		return escapeExpression(v)
	case map[string]any:
		escaped := make(map[string]any, len(v))
		for key, item := range v {
			escaped[key] = escapeExpressions(item)
		}
		return escaped
	case []any:
		escaped := make([]any, len(v))
		for i, item := range v {
			escaped[i] = escapeExpressions(item)
		}
		return escaped
	default:
		return value
	}
}

// escapeExpression escapes a string that starts with [ and ends with ]: a
// configuration document evaluates such a string as an expression unless it
// starts with [[.
func escapeExpression(s string) string {
	if strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]") {
		return "[" + s
	}
	return s
}
