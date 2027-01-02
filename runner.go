package dsc

import (
	"context"
	"encoding/json"
	"fmt"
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
	return writeState(out, actual, inputMetadata(input))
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
			DifferingProperties: synthesizedDiff(input, actual, r.schema),
		}
	default:
		return NewExitCodeErrorf(ExitError, "resource %s does not implement test", r.cfg.Type)
	}

	state, err := mergeInDesiredState(result.ActualState, result.InDesiredState())
	if err != nil {
		return err
	}
	echoMetadata(state, inputMetadata(input))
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

	// The after state echoes the input's _metadata in what-if mode too: the
	// engine reads the simulated state from the same output.
	metadata := inputMetadata(input)
	switch r.cfg.SetReturn {
	case SetReturnNone:
		return nil
	case SetReturnState:
		return writeState(out, result.AfterState, metadata)
	case SetReturnStateAndDiff:
		if err := writeState(out, result.AfterState, metadata); err != nil {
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

// synthesizedDiff is the comparison behind the synthesized test. Existence
// is settled first, because [CompareStates] skips canonical properties:
//
//   - desired absent, actually absent: in the desired state, whatever other
//     properties the caller specified;
//   - desired and actual existence disagree: "_exist" differs, and nothing
//     else is reported, since the properties of an instance that is or should
//     be absent carry no meaning;
//   - both present: the properties the caller specified are compared.
//
// An omitted _exist means the instance exists or should exist, on both
// sides, so a state type without the property is compared as before.
func synthesizedDiff(input json.RawMessage, actual any, schema any) []string {
	desiredExists, actualExists := existsIn(input), existsIn(actual)
	switch {
	case !desiredExists && !actualExists:
		return nil
	case desiredExists != actualExists:
		return []string{existProperty}
	}
	return withoutWriteOnly(CompareStates(input, actual), schema)
}

// existsIn reads the canonical _exist property of a state, which is a struct
// or raw JSON. Anything but an explicit false counts as existing.
func existsIn(state any) bool {
	props, ok := toJSONMap(state)
	if !ok {
		return true
	}
	raw, ok := props[existProperty]
	if !ok {
		return true
	}
	var exists bool
	if err := json.Unmarshal(raw, &exists); err != nil {
		return true
	}
	return exists
}

// withoutWriteOnly drops the properties the instance schema marks writeOnly
// from a list of differing properties. The actual state never carries a
// write-only property, so the synthesized test cannot compare it; the
// engine's synthetic test skips such properties the same way.
func withoutWriteOnly(differing []string, schema any) []string {
	if len(differing) == 0 {
		return differing
	}
	data, err := json.Marshal(schema)
	if err != nil {
		return differing
	}
	var doc struct {
		Properties map[string]struct {
			WriteOnly bool `json:"writeOnly"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return differing
	}
	kept := differing[:0:0]
	for _, name := range differing {
		if !doc.Properties[name].WriteOnly {
			kept = append(kept, name)
		}
	}
	return kept
}

// stateExists reports whether a state's JSON form claims existence: true
// unless it carries _exist:false.
func stateExists(state any) bool {
	m, ok := toJSONMap(state)
	if !ok {
		return true
	}
	raw, present := m[existProperty]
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
		messages, err := r.whatIfDel.DeleteWhatIf(ctx, instance)
		if err != nil {
			return err
		}
		// In what-if mode the engine parses stdout as a delete result
		// document and reports _metadata.whatIf as the prediction; an empty
		// object means the delete would change nothing.
		return writeJSONLine(out, deleteWhatIfResult(messages))
	}
	// Delete writes nothing to stdout.
	return r.deleter.Delete(ctx, instance)
}

func (r *Resource[T]) runExport(ctx context.Context, input json.RawMessage, out io.Writer) error {
	if r.porter == nil {
		return NewExitCodeErrorf(ExitError, "resource %s does not implement export", r.cfg.Type)
	}
	states, err := r.exportStates(ctx, input)
	if err != nil {
		return err
	}
	for _, state := range states {
		if err := writeJSONLine(out, state); err != nil {
			return err
		}
	}
	return nil
}

// deleteWhatIfResult builds the delete result document for what-if mode.
func deleteWhatIfResult(messages []string) map[string]any {
	if len(messages) == 0 {
		return map[string]any{}
	}
	return map[string]any{metadataProperty: map[string]any{"whatIf": messages}}
}

func (r *Resource[T]) exportable() bool { return r.porter != nil }

// exportStates runs Export and returns every instance as a JSON object. When
// the state type implements [ExportNamer], each object carries the canonical
// _name property; repeated names get a numeric suffix so the exported
// document never holds two instances with the same type and name.
func (r *Resource[T]) exportStates(ctx context.Context, filter json.RawMessage) ([]map[string]any, error) {
	if r.porter == nil {
		return nil, NewExitCodeErrorf(ExitError, "resource %s does not implement export", r.cfg.Type)
	}
	parsed, err := r.parseInstance(filter)
	if err != nil {
		return nil, err
	}
	instances, err := r.porter.Export(ctx, parsed)
	if err != nil {
		return nil, err
	}

	states := make([]map[string]any, 0, len(instances))
	names := newUniqueNames()
	for i := range instances {
		state, err := stateToMap(instances[i])
		if err != nil {
			return nil, err
		}
		if name := exportName(&instances[i]); name != "" {
			state[nameProperty] = escapeInstanceName(names.claim(name))
		}
		states = append(states, state)
	}
	return states, nil
}

// escapeInstanceName makes a name safe as the name of an instance in a
// configuration document. The engine evaluates a name that starts with "[" as
// an expression, so a literal name such as "[prod] etl" would make the whole
// exported document fail to parse when it is used. A doubled bracket marks a
// literal; the engine strips one of them again. The engine escapes exported
// property values itself, but not the name it takes from _name.
func escapeInstanceName(name string) string {
	// The expression grammar skips leading spaces and newlines.
	start := len(name) - len(strings.TrimLeft(name, " \n"))
	if !strings.HasPrefix(name[start:], "[") {
		return name
	}
	return name[:start] + "[" + name[start:]
}

// uniqueNames hands out instance names for one export. The engine rejects a
// configuration document that holds two instances of a type with the same
// name, so a repeated name gets a numeric suffix: "web", "web (2)", "web (3)".
type uniqueNames struct {
	used map[string]bool
	// next remembers, per base name, the first suffix not tried yet, so many
	// instances with one name stay linear.
	next map[string]int
}

func newUniqueNames() *uniqueNames {
	return &uniqueNames{used: make(map[string]bool), next: make(map[string]int)}
}

// claim returns base, or base with the lowest free numeric suffix when base
// is already taken, and marks the result as used.
func (u *uniqueNames) claim(base string) string {
	name := base
	if u.used[name] {
		n := max(u.next[base], 2)
		for {
			name = fmt.Sprintf("%s (%d)", base, n)
			n++
			if !u.used[name] {
				break
			}
		}
		u.next[base] = n
	}
	u.used[name] = true
	return name
}

// exportName returns the instance's [ExportNamer] name, checking both *T and
// T for the method. It returns "" when the type does not implement it.
func exportName[T any](instance *T) string {
	if namer, ok := any(instance).(ExportNamer); ok {
		return namer.ExportName()
	}
	if namer, ok := any(*instance).(ExportNamer); ok {
		return namer.ExportName()
	}
	return ""
}
