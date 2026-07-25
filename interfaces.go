package dsc

import "context"

// Gettable is the one mandatory capability: retrieve the current state of an
// instance. For a missing instance, return the input with _exist:false (see
// [NotFound]) rather than an error.
type Gettable[T any] interface {
	Get(ctx context.Context, instance T) (T, error)
}

// Settable applies the desired state and returns the resulting state. The
// library takes care of output framing for the resource's [SetReturnKind],
// including computing changed properties for [SetReturnStateAndDiff] by
// diffing a before-Get against the returned state.
type Settable[T any] interface {
	Set(ctx context.Context, desired T) (T, error)
}

// SettableWithDiff is an escape hatch for handlers that want to compute the
// changed-property list themselves instead of letting the library diff
// before/after states. When implemented, the runner prefers it over
// [Settable].
type SettableWithDiff[T any] interface {
	SetWithDiff(ctx context.Context, desired T) (SetResult[T], error)
}

// WhatIfSettable adds native what-if support to a settable handler:
// SetWhatIf must return the state that Set would produce, without changing
// anything. The manifest advertises it with a whatIfArg entry in the set
// args, so the engine invokes `set --what-if` directly. Resources without it
// still work under `dsc config set --what-if` via the engine's synthetic
// what-if.
type WhatIfSettable[T any] interface {
	Settable[T]
	SetWhatIf(ctx context.Context, desired T) (T, error)
}

// Testable checks whether an instance is in the desired state. Resources
// without it either rely on the engine's synthetic test (default) or on the
// library's synthesized test (ResourceConfig.SynthesizeTest).
type Testable[T any] interface {
	Test(ctx context.Context, desired T) (TestResult[T], error)
}

// Deletable removes an instance. Deleting an absent instance must succeed
// (no error).
type Deletable[T any] interface {
	Delete(ctx context.Context, instance T) error
}

// WhatIfDeletable adds native what-if support to a deletable handler:
// DeleteWhatIf must verify that Delete would succeed for the instance,
// without changing anything. The manifest advertises it with a whatIfArg
// entry in the delete args; the runner then answers `delete --what-if` with
// an empty result document. Resources without it still work under
// `dsc config set --what-if` via the engine's synthetic what-if (a test
// invocation).
type WhatIfDeletable[T any] interface {
	Deletable[T]
	DeleteWhatIf(ctx context.Context, instance T) error
}

// Exportable enumerates all instances of the resource. filter is the parsed
// input when the caller provided one, and the zero value otherwise.
type Exportable[T any] interface {
	Export(ctx context.Context, filter T) ([]T, error)
}
