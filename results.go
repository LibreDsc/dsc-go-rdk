package dsc

// SetResult is returned by [SettableWithDiff] handlers that compute their own
// change set. When a handler implements plain [Settable], the library builds
// this result itself by diffing a before-Get against the returned after state.
type SetResult[T any] struct {
	// AfterState is the resource state after the set operation.
	AfterState T

	// ChangedProperties lists the property names the set operation changed.
	// nil means the library should compute it (before-Get + CompareAllStates).
	ChangedProperties []string
}

// TestResult is returned by [Testable] handlers.
//
// Whether the instance is in the desired state is derived: it is true exactly
// when DifferingProperties is empty. Handlers never set it directly, which
// removes the possibility of the flag and the diff disagreeing.
type TestResult[T any] struct {
	// ActualState is the current state of the instance.
	ActualState T

	// DifferingProperties lists the property names that are out of desired
	// state. nil/empty means the instance is in the desired state.
	DifferingProperties []string
}

// InDesiredState reports whether the tested instance is in the desired state.
func (r TestResult[T]) InDesiredState() bool { return len(r.DifferingProperties) == 0 }

// SetReturnKind declares what a resource's set operation writes to stdout,
// mirroring the manifest set.return field.
type SetReturnKind int

const (
	// SetReturnNone writes nothing; the engine calls get afterwards to
	// determine the final state. This is the default.
	SetReturnNone SetReturnKind = iota

	// SetReturnState writes the post-set state as one JSON object.
	SetReturnState

	// SetReturnStateAndDiff writes two JSON lines: the post-set state, then
	// an array of changed property names.
	SetReturnStateAndDiff
)

// TestReturnKind declares what a resource's test operation writes to stdout,
// mirroring the manifest test.return field.
type TestReturnKind int

const (
	// TestReturnState writes the actual state (including _inDesiredState) as
	// one JSON object. This is the default.
	TestReturnState TestReturnKind = iota

	// TestReturnStateAndDiff additionally writes an array of the property
	// names that are out of desired state.
	TestReturnStateAndDiff
)
