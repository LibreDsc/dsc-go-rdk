package dsc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
	"regexp"
)

// resourceTypeRegex is the DSC fully-qualified type name format:
// <owner>[.<group>][.<area>]/<name>.
var resourceTypeRegex = regexp.MustCompile(`^\w+(\.\w+){0,2}/\w+$`)

// semverRegex accepts semantic versions with optional pre-release and build
// metadata.
var semverRegex = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// tagRegex is the manifest schema's constraint on tag values.
var tagRegex = regexp.MustCompile(`^\w+$`)

// ResourceConfig declares a resource's identity and behavior — the Go
// analogue of OpenDsc's [DscResource(...)] attribute.
type ResourceConfig struct {
	// Type is the fully-qualified resource type name, e.g.
	// "MyOrg.Storage/KeyValue". Format: <owner>[.<group>][.<area>]/<name>.
	Type string

	// Version is the resource's semantic version, e.g. "0.1.0".
	Version string

	// Description of the resource, surfaced in the manifest.
	Description string

	// Tags for resource discovery; each must match ^\w+$.
	Tags []string

	// SetReturn declares what the set operation writes to stdout.
	// Default SetReturnNone: write nothing, the engine gets the final state
	// itself.
	SetReturn SetReturnKind

	// TestReturn declares what the test operation writes to stdout.
	TestReturn TestReturnKind

	// HandlesExist marks that Set itself interprets _exist:false as removal,
	// instead of the engine routing removals to delete.
	HandlesExist bool

	// ImplementsPretest marks that Set validates state itself, so the engine
	// skips its pre-set test.
	ImplementsPretest bool

	// SynthesizeTest makes the library implement the test operation (Get +
	// [CompareStates]) and advertise it in the manifest even though the
	// handler has no [Testable]. Without it, resources lacking Testable omit
	// test from the manifest and the engine synthesizes the test itself.
	//
	// The synthesized test settles existence before it compares properties:
	// when _exist disagrees between the desired and the actual state, only
	// "_exist" is reported as differing, and an instance that is absent and
	// should be absent is in the desired state.
	SynthesizeTest bool

	// SchemaOptions customizes the generated instance schema.
	SchemaOptions SchemaOptions

	// Schema, when non-nil, replaces the generated instance schema entirely
	// (any JSON-marshalable schema document). Mutually exclusive with
	// SchemaOptions. The document must then declare the canonical properties
	// the resource returns itself: _exist, _name for an [ExportNamer], and
	// _inDesiredState when the resource has a test operation.
	Schema any

	// ExitCodes maps handler errors to custom exit codes, checked in order.
	ExitCodes []ExitCodeRule

	// Author of the resource, surfaced in the manifest. Empty falls back to
	// the manager-wide author set with [WithAuthor].
	Author string

	// DeprecationMessage marks the resource as deprecated. The engine shows
	// the message as a warning whenever the resource is used (DSC 3.2+).
	DeprecationMessage string

	// Condition is an optional DSC expression, such as
	// "[equals(context().os.family, 'Windows')]". When it evaluates to
	// false, the engine skips the resource during discovery (DSC 3.2+).
	Condition string

	// Metadata is free-form data written to the manifest's metadata field.
	Metadata map[string]any

	// ExportFilter declares who filters export results when the caller
	// provides input for the export operation. See [ExportFilterKind].
	ExportFilter ExportFilterKind

	// ExportSchema, when non-nil, is the JSON Schema (any JSON-marshalable
	// document) the engine validates export input against, instead of the
	// instance schema. Use it when Export accepts a filter whose shape
	// differs from a full instance, for example one without the required
	// properties. Implies native filtering; not valid with
	// [ExportFilterEngine]. Requires DSC 3.3+.
	ExportSchema any
}

// ExportFilterKind declares how input for the export operation is handled,
// mirroring the manifest export.supportsFiltering field (DSC 3.3+; older
// engines ignore the field and pass the input through).
type ExportFilterKind int

const (
	// ExportFilterDefault writes no declaration. The engine validates the
	// input against the instance schema and passes it to Export.
	ExportFilterDefault ExportFilterKind = iota

	// ExportFilterEngine declares supportsFiltering:false. Export returns
	// every instance and the engine filters them against the input itself:
	// properties combine with AND, strings compare case-insensitively with
	// * wildcards, and an array of filter objects combines with OR. Choose
	// this when Export ignores its filter argument.
	ExportFilterEngine

	// ExportFilterNative declares supportsFiltering:true. Export receives
	// the input and applies it itself.
	ExportFilterNative
)

// Resource binds a handler implementing capability interfaces over state
// struct T to its ResourceConfig. Create with [NewResource] or
// [MustResource]; host it with [Resource.Main] (single-resource binary) or
// [Register] on a [Manager] (multi-resource binary).
type Resource[T any] struct {
	cfg       ResourceConfig
	getter    Gettable[T]
	setter    Settable[T]
	diffSet   SettableWithDiff[T]
	whatIf    WhatIfSettable[T]
	tester    Testable[T]
	deleter   Deletable[T]
	whatIfDel WhatIfDeletable[T]
	porter    Exportable[T]
	schema    any
}

// NewResource validates cfg, generates the instance schema, and discovers
// the handler's capabilities. Gettable is required — the DSC manifest schema
// mandates a get method for ordinary resources; the remaining capabilities
// are detected by interface assertion on handler.
func NewResource[T any](handler Gettable[T], cfg ResourceConfig) (*Resource[T], error) {
	if handler == nil {
		return nil, fmt.Errorf("dsc: handler must not be nil")
	}
	if !resourceTypeRegex.MatchString(cfg.Type) {
		return nil, fmt.Errorf("dsc: invalid resource type %q: must match <owner>[.<group>][.<area>]/<name>", cfg.Type)
	}
	if !semverRegex.MatchString(cfg.Version) {
		return nil, fmt.Errorf("dsc: invalid version %q: must be a semantic version", cfg.Version)
	}
	for _, tag := range cfg.Tags {
		if !tagRegex.MatchString(tag) {
			return nil, fmt.Errorf("dsc: invalid tag %q: must match ^\\w+$", tag)
		}
	}

	r := &Resource[T]{cfg: cfg, getter: handler}
	r.setter, _ = handler.(Settable[T])
	r.diffSet, _ = handler.(SettableWithDiff[T])
	r.whatIf, _ = handler.(WhatIfSettable[T])
	r.tester, _ = handler.(Testable[T])
	r.deleter, _ = handler.(Deletable[T])
	r.whatIfDel, _ = handler.(WhatIfDeletable[T])
	r.porter, _ = handler.(Exportable[T])

	if cfg.SetReturn != SetReturnNone && !r.settable() {
		return nil, fmt.Errorf("dsc: %s: SetReturn is declared but the handler implements neither Settable nor SettableWithDiff", cfg.Type)
	}
	if (cfg.HandlesExist || cfg.ImplementsPretest) && !r.settable() {
		return nil, fmt.Errorf("dsc: %s: HandlesExist/ImplementsPretest require a settable handler", cfg.Type)
	}
	if r.whatIf != nil && cfg.SetReturn == SetReturnNone {
		return nil, fmt.Errorf("dsc: %s: WhatIfSettable requires SetReturn (in what-if mode the engine reads the simulated state from set's declared return kind)", cfg.Type)
	}
	if cfg.SynthesizeTest && r.tester != nil {
		return nil, fmt.Errorf("dsc: %s: SynthesizeTest conflicts with the handler's own Testable implementation", cfg.Type)
	}
	if (cfg.ExportFilter != ExportFilterDefault || cfg.ExportSchema != nil) && r.porter == nil {
		return nil, fmt.Errorf("dsc: %s: ExportFilter/ExportSchema require an Exportable handler", cfg.Type)
	}
	if cfg.ExportSchema != nil && cfg.ExportFilter == ExportFilterEngine {
		return nil, fmt.Errorf("dsc: %s: ExportSchema describes input for native filtering and conflicts with ExportFilterEngine", cfg.Type)
	}

	if cfg.Schema != nil {
		if cfg.SchemaOptions.Descriptions != nil || cfg.SchemaOptions.SchemaDescription != "" ||
			cfg.SchemaOptions.AllowAdditionalProperties || cfg.SchemaOptions.Overrides != nil {
			return nil, fmt.Errorf("dsc: %s: Schema override and SchemaOptions are mutually exclusive", cfg.Type)
		}
		r.schema = cfg.Schema
	} else {
		var zero T
		schema, err := generateSchema(reflect.TypeOf(zero), cfg.SchemaOptions, r.hasTest())
		if err != nil {
			return nil, fmt.Errorf("dsc: %s: %w", cfg.Type, err)
		}
		r.schema = schema
	}

	return r, nil
}

// MustResource is [NewResource] but panics on configuration errors. Intended
// for package-level or main() construction where a config error is a bug.
func MustResource[T any](handler Gettable[T], cfg ResourceConfig) *Resource[T] {
	r, err := NewResource(handler, cfg)
	if err != nil {
		panic(err)
	}
	return r
}

// Config returns a copy of the resource's configuration.
func (r *Resource[T]) Config() ResourceConfig { return r.cfg }

// settable reports whether the handler can apply state through any of the
// set-capable interfaces.
func (r *Resource[T]) settable() bool { return r.setter != nil || r.diffSet != nil }

// hasTest reports whether the manifest should advertise a test method.
func (r *Resource[T]) hasTest() bool { return r.tester != nil || r.cfg.SynthesizeTest }

// operation is one of the protocol subcommands.
type operation string

const (
	opGet      operation = "get"
	opSet      operation = "set"
	opTest     operation = "test"
	opDelete   operation = "delete"
	opExport   operation = "export"
	opSchema   operation = "schema"
	opManifest operation = "manifest"
)

// resource is the type-erased view a Manager holds. All T-specific JSON
// plumbing stays inside Resource[T]'s methods, where T is statically known.
type resource interface {
	typeName() string
	buildManifest(executable string, multi bool, opts ManifestOptions) *Manifest
	schemaDocument() any
	run(ctx context.Context, op operation, input json.RawMessage, whatIf bool, out io.Writer) error
	exitCodeFor(err error, fallback ExitCode) ExitCode
	// exportable reports whether the resource implements export.
	exportable() bool
	// exportStates runs Export and returns every instance as a JSON object,
	// including the canonical _name property when the state type provides one.
	exportStates(ctx context.Context, filter json.RawMessage) ([]map[string]any, error)
}

func (r *Resource[T]) typeName() string    { return r.cfg.Type }
func (r *Resource[T]) schemaDocument() any { return r.schema }

func (r *Resource[T]) exitCodeFor(err error, fallback ExitCode) ExitCode {
	return resolveExitCode(err, r.cfg.ExitCodes, fallback)
}
