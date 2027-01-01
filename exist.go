package dsc

// Canonical DSC properties. Their names start with an underscore and the
// engine gives each a fixed meaning. The library handles them as follows:
//
//   - _exist: model it by embedding [ExistProperty] in the state struct.
//   - _inDesiredState: added to test output by the library, derived from
//     [TestResult], and declared in the generated schema of every resource
//     that has a test operation, as the engine requires.
//   - _name: added to export output by the library when the state type
//     implements [ExportNamer], and declared in its generated schema; the
//     engine uses it as the name of the exported instance.
//   - _metadata: passed through by the library. When the input instance
//     carries _metadata (the engine sends the metadata field of a
//     configuration instance this way to every resource whose schema accepts
//     it), get, test, and set return the same value in their state. Without
//     the echo the engine would compare the desired _metadata against a state
//     that lacks it and report the instance as never in the desired state. A
//     state type that declares its own _metadata property keeps its values;
//     the input's other keys are added next to them. Delete answers what-if
//     with its own _metadata.whatIf (see [WhatIfDeletable]), and export never
//     carries it.
const (
	existProperty          = "_exist"
	inDesiredStateProperty = "_inDesiredState"
	nameProperty           = "_name"
	metadataProperty       = "_metadata"
)

// ExistProperty models the canonical DSC _exist property. Embed it in a state
// struct to declare that instances can be created and removed:
//
//	type KeyValue struct {
//	    dsc.ExistProperty
//	    Key string `json:"key"`
//	}
//
// The schema generator flattens the embedded struct into an "_exist" boolean
// property with default true. An omitted _exist means the instance should
// exist ([ExistProperty.ShouldExist] encodes that default).
type ExistProperty struct {
	Exist *bool `json:"_exist,omitempty"`
}

// ShouldExist reports the desired existence, defaulting to true when _exist
// was not specified.
func (e *ExistProperty) ShouldExist() bool { return e.Exist == nil || *e.Exist }

// SetExist sets the _exist property explicitly.
func (e *ExistProperty) SetExist(v bool) { e.Exist = &v }

// existSetter is implemented by any struct embedding ExistProperty; used by
// NotFound to flag absence without reflection.
type existSetter interface{ SetExist(bool) }

// NotFound is the conventional Get return for a missing instance. If T (via
// pointer) embeds [ExistProperty], it returns the instance with _exist:false
// and no error — the DSC convention for "not present". Otherwise it returns
// a [NotFoundError] carrying the resource identifiers.
func NotFound[T any](instance T, resourceType string, identifiers ...string) (T, error) {
	if setter, ok := any(&instance).(existSetter); ok {
		setter.SetExist(false)
		return instance, nil
	}
	return instance, NewNotFoundError(resourceType, identifiers...)
}
