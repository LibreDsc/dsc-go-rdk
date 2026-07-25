package dsc

import (
	"context"
	"encoding/json"
	"io"
	"sort"
	"strings"
)

// run executes one protocol operation for this resource, writing protocol
// output to out. input is the validated raw JSON instance (nil only for
// export without a filter). Returned errors carry exit codes resolvable via
// exitCodeFor.
func (r *Resource[T]) run(ctx context.Context, op operation, input json.RawMessage, whatIf bool, out io.Writer) error {
	switch op {
	case opSchema:
		return writeJSONLine(out, r.schema)
	case opGet:
		return r.runGet(ctx, input, out)
	case opTest:
		return r.runTest(ctx, input, out)
	case opSet:
		return r.runSet(ctx, input, whatIf, out)
	case opDelete:
		return r.runDelete(ctx, input, whatIf, out)
	case opExport:
		return r.runExport(ctx, input, out)
	default:
		return NewExitCodeErrorf(ExitError, "unknown operation %q", op)
	}
}

// parseInstance decodes the raw input into T. Decode failures map to the
// JSON error exit code.
func (r *Resource[T]) parseInstance(input json.RawMessage) (T, error) {
	var instance T
	if len(input) == 0 {
		return instance, nil
	}
	if err := json.Unmarshal(input, &instance); err != nil {
		return instance, NewExitCodeErrorf(ExitJSONError, "failed to parse input as %s state: %v", r.cfg.Type, err)
	}
	return instance, nil
}

func (r *Resource[T]) runGet(ctx context.Context, input json.RawMessage, out io.Writer) error {
	instance, err := r.parseInstance(input)
	if err != nil {
		return err
	}
	actual, err := r.getter.Get(ctx, instance)
	if err != nil {
		return err
	}
	return writeJSONLine(out, actual)
}

func (r *Resource[T]) runTest(ctx context.Context, input json.RawMessage, out io.Writer) error {
	desired, err := r.parseInstance(input)
	if err != nil {
		return err
	}

	var result TestResult[T]
	switch {
	case r.tester != nil:
		result, err = r.tester.Test(ctx, desired)
		if err != nil {
			return err
		}
	case r.cfg.SynthesizeTest:
		actual, err := r.getter.Get(ctx, desired)
		if err != nil {
			return err
		}
		// Diff against the raw input map so properties the caller did not
		// specify are never compared, regardless of omitempty tagging.
		result = TestResult[T]{
			ActualState:         actual,
			DifferingProperties: CompareStates(input, actual),
		}
	default:
		return NewExitCodeErrorf(ExitError, "resource %s does not implement test", r.cfg.Type)
	}

	state, err := mergeInDesiredState(result.ActualState, result.InDesiredState())
	if err != nil {
		return err
	}
	if err := writeJSONLine(out, state); err != nil {
		return err
	}
	if r.cfg.TestReturn == TestReturnStateAndDiff {
		return writeStringArrayLine(out, result.DifferingProperties)
	}
	return nil
}

func (r *Resource[T]) runSet(ctx context.Context, input json.RawMessage, whatIf bool, out io.Writer) error {
	if !r.settable() {
		return NewExitCodeErrorf(ExitError, "resource %s does not implement set", r.cfg.Type)
	}
	desired, err := r.parseInstance(input)
	if err != nil {
		return err
	}

	var result SetResult[T]
	switch {
	case whatIf:
		if r.whatIf == nil {
			return NewExitCodeErrorf(ExitError, "resource %s does not implement what-if", r.cfg.Type)
		}
		after, err := r.whatIf.SetWhatIf(ctx, desired)
		if err != nil {
			return err
		}
		result = SetResult[T]{AfterState: after}
	case r.diffSet != nil:
		result, err = r.diffSet.SetWithDiff(ctx, desired)
		if err != nil {
			return err
		}
	default:
		result, err = r.applySet(ctx, desired)
		if err != nil {
			return err
		}
	}

	switch r.cfg.SetReturn {
	case SetReturnNone:
		return nil
	case SetReturnState:
		return writeJSONLine(out, result.AfterState)
	case SetReturnStateAndDiff:
		if err := writeJSONLine(out, result.AfterState); err != nil {
			return err
		}
		changed := result.ChangedProperties
		if changed == nil {
			changed = r.changedProperties(ctx, desired, result.AfterState, whatIf)
		}
		return writeStringArrayLine(out, changed)
	default:
		return NewExitCodeErrorf(ExitError, "invalid SetReturn kind %d", r.cfg.SetReturn)
	}
}

// applySet runs a plain Settable handler, capturing a before state first when
// the return kind needs a diff.
func (r *Resource[T]) applySet(ctx context.Context, desired T) (SetResult[T], error) {
	var before *T
	if r.cfg.SetReturn == SetReturnStateAndDiff {
		b, err := r.getter.Get(ctx, desired)
		// A failed before-Get or an _exist:false state (instance absent) is
		// not usable as a baseline: the diff falls back to "every property
		// changed". An absent instance's Get conventionally echoes the input,
		// which would otherwise produce an empty diff for a create.
		if err == nil && stateExists(b) {
			before = &b
		}
	}
	after, err := r.setter.Set(ctx, desired)
	if err != nil {
		return SetResult[T]{}, err
	}
	result := SetResult[T]{AfterState: after}
	if r.cfg.SetReturn == SetReturnStateAndDiff {
		if before != nil {
			result.ChangedProperties = CompareAllStates(*before, after)
		} else {
			result.ChangedProperties = propertyNames(after)
		}
	}
	return result, nil
}

// changedProperties computes a diff for handlers (SettableWithDiff/SetWhatIf)
// that returned a nil ChangedProperties: current state vs the returned after
// state. In what-if mode the current state is what Get reports now.
func (r *Resource[T]) changedProperties(ctx context.Context, desired, after T, whatIf bool) []string {
	current, err := r.getter.Get(ctx, desired)
	if err != nil || !stateExists(current) {
		return propertyNames(after)
	}
	_ = whatIf
	return CompareAllStates(current, after)
}

// stateExists reports whether a state's JSON form claims existence: true
// unless it carries _exist:false.
func stateExists(state any) bool {
	m, ok := toJSONMap(state)
	if !ok {
		return true
	}
	raw, present := m["_exist"]
	return !present || strings.TrimSpace(string(raw)) != "false"
}

// propertyNames lists every non-canonical property present in the state's
// JSON form — the "everything changed" diff.
func propertyNames(state any) []string {
	m, ok := toJSONMap(state)
	if !ok {
		return []string{}
	}
	names := make([]string, 0, len(m))
	for key := range m {
		if strings.HasPrefix(key, "_") {
			continue
		}
		names = append(names, key)
	}
	sort.Strings(names)
	return names
}

func (r *Resource[T]) runDelete(ctx context.Context, input json.RawMessage, whatIf bool, out io.Writer) error {
	if r.deleter == nil {
		return NewExitCodeErrorf(ExitError, "resource %s does not implement delete", r.cfg.Type)
	}
	instance, err := r.parseInstance(input)
	if err != nil {
		return err
	}
	if whatIf {
		if r.whatIfDel == nil {
			return NewExitCodeErrorf(ExitError, "resource %s does not implement what-if delete", r.cfg.Type)
		}
		if err := r.whatIfDel.DeleteWhatIf(ctx, instance); err != nil {
			return err
		}
		// In what-if mode the engine parses stdout as a delete result
		// document; an empty object means the delete would succeed.
		return writeJSONLine(out, struct{}{})
	}
	// Delete writes nothing to stdout.
	return r.deleter.Delete(ctx, instance)
}

func (r *Resource[T]) runExport(ctx context.Context, input json.RawMessage, out io.Writer) error {
	if r.porter == nil {
		return NewExitCodeErrorf(ExitError, "resource %s does not implement export", r.cfg.Type)
	}
	filter, err := r.parseInstance(input)
	if err != nil {
		return err
	}
	instances, err := r.porter.Export(ctx, filter)
	if err != nil {
		return err
	}
	for _, instance := range instances {
		if err := writeJSONLine(out, instance); err != nil {
			return err
		}
	}
	return nil
}
