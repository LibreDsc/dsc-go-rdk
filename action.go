package dsc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
)

// ActionManifestSchemaURI is the bundled DSC v3 action manifest schema every
// generated action manifest declares.
const ActionManifestSchemaURI = "https://aka.ms/dsc/schemas/v3/bundled/action/manifest.json"

// ActionOperation names a configuration operation that invokes an action.
type ActionOperation string

// The configuration operations an action can take part in.
const (
	ActionOnGet    ActionOperation = "get"
	ActionOnSet    ActionOperation = "set"
	ActionOnTest   ActionOperation = "test"
	ActionOnExport ActionOperation = "export"
)

// ActionConfig declares an action's identity and behavior. An action is an
// imperative step in a configuration, such as restarting a service, as
// opposed to a resource that converges on a desired state (DSC 3.4+).
type ActionConfig struct {
	// Type is the fully-qualified action type name, e.g.
	// "MyOrg.Storage/Compact". Same format as a resource type.
	Type string

	// Version is the action's semantic version, e.g. "0.1.0".
	Version string

	// Description of the action, surfaced in the manifest.
	Description string

	// Tags for discovery; each must match ^\w+$.
	Tags []string

	// Author of the action. Empty falls back to the manager-wide author set
	// with [WithAuthor].
	Author string

	// Condition is an optional DSC expression; when it evaluates to false
	// the engine skips the action during discovery.
	Condition string

	// DeprecationMessage marks the action as deprecated.
	DeprecationMessage string

	// Operations lists the configuration operations that invoke the action.
	// Empty means set only, which is the engine's default.
	//
	// The engine invokes the action the same way for every listed operation
	// and fails a configuration operation the action does not list: a
	// configuration that contains a set-only action cannot be used with
	// `dsc config get` or `dsc config test`. Only list get, test, or export
	// when invoking the action is safe there.
	Operations []ActionOperation

	// InputSchemaOptions customizes the schema generated from the input
	// type; OutputSchemaOptions the one generated from the output type.
	InputSchemaOptions  SchemaOptions
	OutputSchemaOptions SchemaOptions

	// ExitCodes maps handler errors to custom exit codes, checked in order.
	ExitCodes []ExitCodeRule
}

// Invokable is the one mandatory capability of an action handler. In is the
// input struct (use struct{} for an action without input) and Out is the
// result the action reports back to the configuration (use struct{} for an
// action that reports nothing).
//
// Both must be struct types: their fields become the properties of the
// action's input and output schemas, following the same rules and struct
// tags as a resource state struct (see [GenerateSchema]).
type Invokable[In, Out any] interface {
	Invoke(ctx context.Context, input In) (Out, error)
}

// WhatIfInvokable adds what-if support to an action handler: InvokeWhatIf
// must return what Invoke would report, without changing anything. Without
// it, the engine refuses to run the action in what-if mode.
type WhatIfInvokable[In, Out any] interface {
	Invokable[In, Out]
	InvokeWhatIf(ctx context.Context, input In) (Out, error)
}

// ActionManifest is the *.dsc.action.json document that makes an action
// discoverable by the DSC engine.
type ActionManifest struct {
	SchemaURI           string              `json:"$schema"`
	Type                string              `json:"type"`
	Version             string              `json:"version"`
	Description         string              `json:"description,omitempty"`
	Author              string              `json:"author,omitempty"`
	Tags                []string            `json:"tags,omitempty"`
	Condition           string              `json:"condition,omitempty"`
	DeprecationMessage  string              `json:"deprecationMessage,omitempty"`
	Invoke              *ActionInvokeMethod `json:"invoke"`
	SupportedOperations []ActionOperation   `json:"supportedOperations,omitempty"`
	ExitCodes           map[string]string   `json:"exitCodes,omitempty"`
}

// ActionInvokeMethod describes how the engine invokes an action.
type ActionInvokeMethod struct {
	Executable   string        `json:"executable"`
	Args         []Arg         `json:"args,omitempty"`
	InputSchema  *ActionSchema `json:"inputSchema,omitempty"`
	OutputSchema *ActionSchema `json:"outputSchema,omitempty"`
}

// ActionSchema carries an embedded action input or output schema.
type ActionSchema struct {
	Embedded any `json:"embedded"`
}

// action is the type-erased view a Manager holds of an action.
type action interface {
	typeName() string
	buildManifest(executable string) *ActionManifest
	// run invokes the action and writes its result as one JSON line to out.
	// input is nil when the caller provided none.
	run(ctx context.Context, input json.RawMessage, whatIf bool, out io.Writer) error
	exitCodeFor(err error, fallback ExitCode) ExitCode
}

// Action binds a handler implementing [Invokable] to its [ActionConfig].
// Create with [NewAction] or [MustAction]; host it with [RegisterAction].
type Action[In, Out any] struct {
	cfg     ActionConfig
	handler Invokable[In, Out]
	whatIf  WhatIfInvokable[In, Out]
	// inputSchema is nil for an action without input (In has no
	// properties); outputSchema is nil for an action that reports nothing.
	inputSchema  any
	outputSchema any
}

// actionFlag selects the action in the action subcommand.
const actionFlag = "--action"

// NewAction validates cfg, generates the input and output schemas, and
// discovers the handler's capabilities. The what-if capability is detected
// by interface assertion on handler.
func NewAction[In, Out any](handler Invokable[In, Out], cfg ActionConfig) (*Action[In, Out], error) {
	if handler == nil {
		return nil, fmt.Errorf("dsc: handler must not be nil")
	}
	if err := validateIdentity("action", cfg.Type, cfg.Version, cfg.Tags); err != nil {
		return nil, err
	}
	seen := make(map[ActionOperation]bool, len(cfg.Operations))
	for _, op := range cfg.Operations {
		switch op {
		case ActionOnGet, ActionOnSet, ActionOnTest, ActionOnExport:
		default:
			return nil, fmt.Errorf("dsc: %s: invalid action operation %q: must be get, set, test, or export", cfg.Type, op)
		}
		if seen[op] {
			return nil, fmt.Errorf("dsc: %s: action operation %q is listed twice", cfg.Type, op)
		}
		seen[op] = true
	}

	a := &Action[In, Out]{cfg: cfg, handler: handler}
	a.whatIf, _ = handler.(WhatIfInvokable[In, Out])

	var err error
	if a.inputSchema, err = actionSchema[In](cfg.InputSchemaOptions, true); err != nil {
		return nil, fmt.Errorf("dsc: %s: input: %w", cfg.Type, err)
	}
	if a.outputSchema, err = actionSchema[Out](cfg.OutputSchemaOptions, false); err != nil {
		return nil, fmt.Errorf("dsc: %s: output: %w", cfg.Type, err)
	}
	return a, nil
}

// actionSchema generates the schema for an action input or output type. It
// returns nil for a struct without properties, which declares "no input" or
// "no output" to the engine.
//
// For an input type, every property of which is optional, the schema also
// accepts null: the engine validates a missing properties block of an action
// instance as null, so without this an instance would have to spell out
// "properties: {}" to run the action with its defaults. The caller's
// Overrides hook runs after that adjustment and can undo it.
func actionSchema[T any](opts SchemaOptions, input bool) (any, error) {
	var zero T
	t := reflect.TypeOf(zero)
	if t == nil {
		return nil, fmt.Errorf("type must be a struct, got an interface")
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil, fmt.Errorf("type must be a struct, got %s", t.Kind())
	}

	overrides := opts.Overrides
	opts.Overrides = func(schema map[string]any) {
		if _, hasRequired := schema["required"]; input && !hasRequired {
			schema["type"] = []string{"object", "null"}
		}
		if overrides != nil {
			overrides(schema)
		}
	}
	schema, err := GenerateSchemaForType(t, opts)
	if err != nil {
		return nil, err
	}
	if properties, ok := schema["properties"].(map[string]any); ok && len(properties) == 0 {
		return nil, nil
	}
	return schema, nil
}

// MustAction is [NewAction] but panics on configuration errors.
func MustAction[In, Out any](handler Invokable[In, Out], cfg ActionConfig) *Action[In, Out] {
	a, err := NewAction(handler, cfg)
	if err != nil {
		panic(err)
	}
	return a
}

// RegisterAction adds an action to the manager. The generated manifest makes
// the engine call `<exe> action --action <type>` with the input on stdin.
func RegisterAction[In, Out any](m *Manager, a *Action[In, Out]) error {
	if m == nil {
		return fmt.Errorf("dsc: manager must not be nil")
	}
	if a == nil || a.handler == nil {
		return fmt.Errorf("dsc: action must be created with NewAction")
	}
	return m.addAction(a)
}

// MustRegisterAction is [RegisterAction] but panics on duplicate
// registration.
func MustRegisterAction[In, Out any](m *Manager, a *Action[In, Out]) {
	if err := RegisterAction(m, a); err != nil {
		panic(err)
	}
}

// Config returns a copy of the action's configuration.
func (a *Action[In, Out]) Config() ActionConfig { return a.cfg }

// Manifest returns the action's manifest for a binary named executable.
func (a *Action[In, Out]) Manifest(executable string) *ActionManifest {
	return a.buildManifest(executable)
}

func (a *Action[In, Out]) typeName() string { return a.cfg.Type }

func (a *Action[In, Out]) exitCodeFor(err error, fallback ExitCode) ExitCode {
	return resolveExitCode(err, a.cfg.ExitCodes, fallback)
}

// buildManifest produces the action manifest for a binary named executable.
// The args carry no JSON input argument, so the engine writes the input to
// stdin: that keeps secrets out of the process command line and has no length
// limit.
func (a *Action[In, Out]) buildManifest(executable string) *ActionManifest {
	args := []Arg{StringArg(cmdAction), StringArg(actionFlag), StringArg(a.cfg.Type)}
	if a.whatIf != nil {
		// The whatIfArg entry both advertises what-if support and names the
		// flag the engine appends in what-if mode.
		args = append(args, WhatIfArg("--what-if"))
	}
	invoke := &ActionInvokeMethod{Executable: executable, Args: args}
	if a.inputSchema != nil {
		invoke.InputSchema = &ActionSchema{Embedded: a.inputSchema}
	}
	if a.outputSchema != nil {
		invoke.OutputSchema = &ActionSchema{Embedded: a.outputSchema}
	}
	return &ActionManifest{
		SchemaURI:           ActionManifestSchemaURI,
		Type:                a.cfg.Type,
		Version:             a.cfg.Version,
		Description:         a.cfg.Description,
		Author:              a.cfg.Author,
		Tags:                a.cfg.Tags,
		Condition:           a.cfg.Condition,
		DeprecationMessage:  a.cfg.DeprecationMessage,
		Invoke:              invoke,
		SupportedOperations: a.cfg.Operations,
		ExitCodes:           mergeExitCodes(a.cfg.ExitCodes),
	}
}

// run invokes the action. The result is one JSON line; an action that
// reports nothing writes nothing, which the engine reads as a null result.
func (a *Action[In, Out]) run(ctx context.Context, input json.RawMessage, whatIf bool, out io.Writer) error {
	var in In
	if len(input) > 0 {
		if a.inputSchema == nil {
			return NewExitCodeErrorf(ExitInvalidInput, "action %s takes no input", a.cfg.Type)
		}
		if err := json.Unmarshal(input, &in); err != nil {
			return NewExitCodeErrorf(ExitJSONError, "failed to parse input for action %s: %v", a.cfg.Type, err)
		}
	}

	var (
		result Out
		err    error
	)
	if whatIf {
		if a.whatIf == nil {
			return NewExitCodeErrorf(ExitError, "action %s does not implement what-if", a.cfg.Type)
		}
		result, err = a.whatIf.InvokeWhatIf(ctx, in)
	} else {
		result, err = a.handler.Invoke(ctx, in)
	}
	if err != nil {
		return err
	}
	if a.outputSchema == nil {
		return nil
	}
	return writeJSONLine(out, result)
}
