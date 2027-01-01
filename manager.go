package dsc

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Manager hosts one or more resources behind the DSC protocol CLI:
//
//	<exe> get|set|test|delete|export|schema --resource <type> [--input <json>] [--what-if]
//	<exe> manifest [--resource <type>] [--out-dir <dir>] [--list-name <name>]
//	<exe> secret [--extension <type>] --name <name> [--vault <vault>]
//	<exe> action --action <type> [--input <json>] [--what-if]
//
// In single-resource mode (a Manager built by [Resource.Run]) the --resource
// selector is optional.
type Manager struct {
	executable  string
	description string
	author      string
	resources   map[string]resource
	order       []string
	extensions  map[string]extension
	extOrder    []string
	actions     map[string]action
	actOrder    []string
	single      bool

	// test seams; default to the real process streams.
	stdout io.Writer
	stderr io.Writer
	stdin  func() []byte
}

// ManagerOption customizes a Manager.
type ManagerOption func(*Manager)

// WithDescription sets the binary description shown in usage output.
func WithDescription(description string) ManagerOption {
	return func(m *Manager) { m.description = description }
}

// WithAuthor sets the author written to every generated manifest that does
// not name its own (see ResourceConfig.Author).
func WithAuthor(author string) ManagerOption {
	return func(m *Manager) { m.author = author }
}

// ManifestOptions selects optional manifest features that need a newer DSC
// engine than the default manifests do. It has no options yet; it exists so
// that such features can be added without changing the manifest functions.
type ManifestOptions struct{}

// NewManager creates a multi-resource host. executable is the binary name
// written into generated manifests (e.g. "dsc-databricks").
func NewManager(executable string, opts ...ManagerOption) *Manager {
	m := &Manager{
		executable: executable,
		resources:  make(map[string]resource),
		extensions: make(map[string]extension),
		actions:    make(map[string]action),
		stdout:     os.Stdout,
		stderr:     os.Stderr,
		stdin:      stdinInput,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Register adds a resource to the manager. It is a package-level function
// because Go methods cannot introduce type parameters.
func Register[T any](m *Manager, r *Resource[T]) error {
	return m.addResource(r)
}

// MustRegister is [Register] but panics on duplicate registration.
func MustRegister[T any](m *Manager, r *Resource[T]) {
	if err := Register(m, r); err != nil {
		panic(err)
	}
}

// addResource registers any implementation of the type-erased resource view.
func (m *Manager) addResource(r resource) error {
	name := r.typeName()
	if err := m.checkTypeFree(name); err != nil {
		return err
	}
	m.resources[name] = r
	m.order = append(m.order, name)
	return nil
}

// addExtension registers an extension.
func (m *Manager) addExtension(e extension) error {
	name := e.typeName()
	if err := m.checkTypeFree(name); err != nil {
		return err
	}
	m.extensions[name] = e
	m.extOrder = append(m.extOrder, name)
	return nil
}

// addAction registers an action.
func (m *Manager) addAction(a action) error {
	name := a.typeName()
	if err := m.checkTypeFree(name); err != nil {
		return err
	}
	m.actions[name] = a
	m.actOrder = append(m.actOrder, name)
	return nil
}

// checkTypeFree rejects a type name that a resource, extension, or action
// already uses: the engine treats them as one namespace.
func (m *Manager) checkTypeFree(name string) error {
	if _, exists := m.resources[name]; exists {
		return fmt.Errorf("dsc: resource type %s registered twice", name)
	}
	if _, exists := m.extensions[name]; exists {
		return fmt.Errorf("dsc: type %s is already registered as an extension", name)
	}
	if _, exists := m.actions[name]; exists {
		return fmt.Errorf("dsc: type %s is already registered as an action", name)
	}
	return nil
}

// ResourceTypes lists the registered resource type names in registration
// order.
func (m *Manager) ResourceTypes() []string {
	return append([]string(nil), m.order...)
}

// ExtensionTypes lists the registered extension type names in registration
// order.
func (m *Manager) ExtensionTypes() []string {
	return append([]string(nil), m.extOrder...)
}

// ActionTypes lists the registered action type names in registration order.
func (m *Manager) ActionTypes() []string {
	return append([]string(nil), m.actOrder...)
}

// Manifests returns the manifest for every registered resource, in
// registration order, with the default [ManifestOptions].
func (m *Manager) Manifests() []*Manifest {
	return m.ManifestsWith(ManifestOptions{})
}

// ManifestsWith returns the manifest for every registered resource, in
// registration order.
func (m *Manager) ManifestsWith(opts ManifestOptions) []*Manifest {
	manifests := make([]*Manifest, 0, len(m.order))
	for _, name := range m.order {
		manifests = append(manifests, m.resourceManifest(m.resources[name], opts))
	}
	return manifests
}

// resourceManifest builds one resource manifest and applies manager-wide
// defaults.
func (m *Manager) resourceManifest(r resource, opts ManifestOptions) *Manifest {
	manifest := r.buildManifest(m.executable, !m.single, opts)
	if manifest.Author == "" {
		manifest.Author = m.author
	}
	return manifest
}

// ExtensionManifests returns the manifest for every registered extension, in
// registration order.
func (m *Manager) ExtensionManifests() []*ExtensionManifest {
	manifests := make([]*ExtensionManifest, 0, len(m.extOrder))
	for _, name := range m.extOrder {
		manifest := m.extensions[name].buildManifest(m.executable)
		if manifest.Author == "" {
			manifest.Author = m.author
		}
		manifests = append(manifests, manifest)
	}
	return manifests
}

// ActionManifests returns the manifest for every registered action, in
// registration order.
func (m *Manager) ActionManifests() []*ActionManifest {
	manifests := make([]*ActionManifest, 0, len(m.actOrder))
	for _, name := range m.actOrder {
		manifest := m.actions[name].buildManifest(m.executable)
		if manifest.Author == "" {
			manifest.Author = m.author
		}
		manifests = append(manifests, manifest)
	}
	return manifests
}

// ManifestList returns every manifest of the binary as one manifest list
// document (the *.dsc.manifests.json format, DSC 3.2+).
func (m *Manager) ManifestList(opts ManifestOptions) *ManifestList {
	return &ManifestList{
		Resources:  m.ManifestsWith(opts),
		Extensions: m.ExtensionManifests(),
		Actions:    m.ActionManifests(),
	}
}

// WriteManifests writes one manifest file per resource, extension, and
// action into dir, with the default [ManifestOptions].
func (m *Manager) WriteManifests(dir string) error {
	return m.WriteManifestsWith(dir, ManifestOptions{})
}

// WriteManifestsWith writes one manifest file per resource, extension, and
// action into dir.
func (m *Manager) WriteManifestsWith(dir string, opts ManifestOptions) error {
	for _, manifest := range m.ManifestsWith(opts) {
		if err := WriteManifestFile(manifest, dir); err != nil {
			return err
		}
	}
	for _, manifest := range m.ExtensionManifests() {
		if err := writeManifestDocument(dir, ExtensionManifestFileName(manifest.Type), manifest); err != nil {
			return err
		}
	}
	for _, manifest := range m.ActionManifests() {
		if err := writeManifestDocument(dir, ActionManifestFileName(manifest.Type), manifest); err != nil {
			return err
		}
	}
	return nil
}

// WriteManifestList writes every manifest of the binary into dir as a single
// manifest list file named <name>.dsc.manifests.json.
func (m *Manager) WriteManifestList(dir, name string, opts ManifestOptions) error {
	return writeManifestDocument(dir, ManifestListFileName(name), m.ManifestList(opts))
}

// Main runs the CLI over os.Args and exits the process with the resulting
// code.
func (m *Manager) Main() {
	os.Exit(m.Run(os.Args[1:]))
}

// Protocol subcommands that are not resource operations.
const (
	cmdSecret = "secret"
	cmdAction = "action"
)

// Run parses args (typically os.Args[1:]), executes one operation, and
// returns the process exit code. Protocol output goes to stdout; traces and
// usage go to stderr.
func (m *Manager) Run(args []string) int {
	if len(args) == 0 {
		m.usage()
		return int(ExitError)
	}

	sub := args[0]
	switch sub {
	case "help", "-h", "--help", "-help":
		m.usage()
		return int(ExitSuccess)
	case cmdSecret:
		return m.runSecret(args[1:])
	case cmdAction:
		return m.runAction(args[1:])
	}

	op := operation(sub)
	switch op {
	case opGet, opSet, opTest, opDelete, opExport, opSchema, opManifest:
	default:
		fmt.Fprintf(m.stderr, "unknown command %q\n\n", sub)
		m.usage()
		return int(ExitError)
	}

	fs := flag.NewFlagSet(sub, flag.ContinueOnError)
	fs.SetOutput(m.stderr)
	var resourceType, input, outDir, listName string
	var whatIf bool
	fs.StringVar(&resourceType, "resource", "", "resource type name")
	fs.StringVar(&resourceType, "r", "", "resource type name (shorthand)")
	if op != opSchema && op != opManifest {
		fs.StringVar(&input, "input", "", "JSON instance input")
		fs.StringVar(&input, "i", "", "JSON instance input (shorthand)")
	}
	if op == opSet || op == opDelete {
		fs.BoolVar(&whatIf, "what-if", false, "simulate the operation without applying it")
	}
	if op == opManifest {
		fs.StringVar(&outDir, "out-dir", "", "write manifest files into this directory instead of stdout")
		fs.StringVar(&listName, "list-name", "", "with --out-dir: write one <name>.dsc.manifests.json manifest list instead of one file per manifest")
	}
	if err := fs.Parse(args[1:]); err != nil {
		return int(ExitError)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(m.stderr, "unexpected argument %q\n", fs.Arg(0))
		return int(ExitError)
	}

	if op == opManifest {
		return m.runManifest(resourceType, outDir, listName, ManifestOptions{})
	}

	res, code := m.lookup(resourceType)
	if res == nil {
		return code
	}

	if op == opSchema {
		if err := writeJSONLine(m.stdout, res.schemaDocument()); err != nil {
			Logger.Error(err.Error())
			return int(ExitJSONError)
		}
		return int(ExitSuccess)
	}

	raw, err := resolveInput(input, m.stdin(), op != opExport)
	if err != nil {
		Logger.Error(err.Error())
		return int(resolveExitCode(err, nil, ExitInvalidInput))
	}

	return m.execute(context.Background(), res, op, raw, whatIf)
}

// RunOperation executes one operation programmatically — the embedding hook
// for applications with their own CLI layer (e.g. a Cobra command tree).
// input may be nil for export. Protocol output goes to stdout.
func (m *Manager) RunOperation(ctx context.Context, op string, resourceType string, input []byte, whatIf bool) int {
	res, code := m.lookup(resourceType)
	if res == nil {
		return code
	}
	switch operation(op) {
	case opSchema:
		if err := writeJSONLine(m.stdout, res.schemaDocument()); err != nil {
			Logger.Error(err.Error())
			return int(ExitJSONError)
		}
		return int(ExitSuccess)
	case opGet, opSet, opTest, opDelete, opExport:
		raw, err := resolveInput(string(input), nil, operation(op) != opExport)
		if err != nil {
			Logger.Error(err.Error())
			return int(resolveExitCode(err, nil, ExitInvalidInput))
		}
		return m.execute(ctx, res, operation(op), raw, whatIf)
	default:
		Logger.Errorf("unknown operation %q", op)
		return int(ExitError)
	}
}

// execute runs a resolved operation and converts errors to exit codes.
func (m *Manager) execute(ctx context.Context, res resource, op operation, input json.RawMessage, whatIf bool) int {
	Logger.Debugf("running %s for %s", op, res.typeName())
	if err := res.run(ctx, op, input, whatIf, m.stdout); err != nil {
		Logger.Error(err.Error())
		return int(res.exitCodeFor(err, ExitResourceError))
	}
	return int(ExitSuccess)
}

// lookup resolves the target resource. In single-resource mode the selector
// is optional; when given it must match. Returns (nil, exitCode) on failure.
func (m *Manager) lookup(resourceType string) (resource, int) {
	if m.single && resourceType == "" {
		return m.resources[m.order[0]], 0
	}
	if resourceType == "" {
		fmt.Fprintf(m.stderr, "missing --resource; registered types: %s\n", strings.Join(m.sortedTypes(), ", "))
		return nil, int(ExitError)
	}
	res, ok := m.resources[resourceType]
	if !ok {
		fmt.Fprintf(m.stderr, "unknown resource type %q; registered types: %s\n", resourceType, strings.Join(m.sortedTypes(), ", "))
		return nil, int(ExitError)
	}
	return res, 0
}

func (m *Manager) sortedTypes() []string {
	types := append([]string(nil), m.order...)
	sort.Strings(types)
	return types
}

// runSecret answers the engine's secret() function for a secret extension:
// the secret value on one stdout line, or nothing when it does not exist.
func (m *Manager) runSecret(args []string) int {
	fs := flag.NewFlagSet(cmdSecret, flag.ContinueOnError)
	fs.SetOutput(m.stderr)
	var extensionType, name, vault string
	fs.StringVar(&extensionType, "extension", "", "extension type name")
	fs.StringVar(&name, "name", "", "name of the secret to retrieve")
	fs.StringVar(&vault, "vault", "", "vault to retrieve the secret from")
	if err := fs.Parse(args); err != nil {
		return int(ExitError)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(m.stderr, "unexpected argument %q\n", fs.Arg(0))
		return int(ExitError)
	}

	ext, code := m.lookupExtension(extensionType)
	if ext == nil {
		return code
	}
	if name == "" {
		Logger.Error("missing --name: the name of the secret to retrieve")
		return int(ExitInvalidInput)
	}
	Logger.Debugf("running secret for %s", ext.typeName())
	if err := ext.runSecret(context.Background(), name, vault, m.stdout); err != nil {
		// A secret provider must not echo details that could contain the secret.
		Logger.Error(err.Error())
		return int(ext.exitCodeFor(err, ExitResourceError))
	}
	return int(ExitSuccess)
}

// lookupExtension resolves the target extension; the selector is optional
// when exactly one extension is registered.
func (m *Manager) lookupExtension(extensionType string) (extension, int) {
	if extensionType == "" && len(m.extOrder) == 1 {
		return m.extensions[m.extOrder[0]], 0
	}
	ext, ok := m.extensions[extensionType]
	if !ok {
		fmt.Fprintf(m.stderr, "unknown or missing --extension %q; registered extensions: %s\n", extensionType, strings.Join(m.extOrder, ", "))
		return nil, int(ExitError)
	}
	return ext, 0
}

// runAction invokes an action: input arrives through --input or stdin, the
// result is one JSON line on stdout (or nothing).
func (m *Manager) runAction(args []string) int {
	fs := flag.NewFlagSet(cmdAction, flag.ContinueOnError)
	fs.SetOutput(m.stderr)
	var actionType, input string
	var whatIf bool
	fs.StringVar(&actionType, "action", "", "action type name")
	fs.StringVar(&input, "input", "", "JSON action input")
	fs.StringVar(&input, "i", "", "JSON action input (shorthand)")
	fs.BoolVar(&whatIf, "what-if", false, "simulate the action without applying it")
	if err := fs.Parse(args); err != nil {
		return int(ExitError)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(m.stderr, "unexpected argument %q\n", fs.Arg(0))
		return int(ExitError)
	}

	act, ok := m.actions[actionType]
	if !ok {
		fmt.Fprintf(m.stderr, "unknown or missing --action %q; registered actions: %s\n", actionType, strings.Join(m.actOrder, ", "))
		return int(ExitError)
	}
	raw, err := resolveInput(input, m.stdin(), false)
	if err != nil {
		Logger.Error(err.Error())
		return int(resolveExitCode(err, nil, ExitInvalidInput))
	}
	Logger.Debugf("running action %s", act.typeName())
	if err := act.run(context.Background(), raw, whatIf, m.stdout); err != nil {
		Logger.Error(err.Error())
		return int(act.exitCodeFor(err, ExitResourceError))
	}
	return int(ExitSuccess)
}

// runManifest prints manifests to stdout (one JSON line each) or writes
// manifest files when outDir is given.
func (m *Manager) runManifest(resourceType, outDir, listName string, opts ManifestOptions) int {
	if listName != "" {
		if outDir == "" || resourceType != "" {
			fmt.Fprintln(m.stderr, "--list-name requires --out-dir and cannot be combined with --resource")
			return int(ExitError)
		}
		if err := m.WriteManifestList(outDir, listName, opts); err != nil {
			Logger.Error(err.Error())
			return int(ExitError)
		}
		return int(ExitSuccess)
	}

	if resourceType != "" {
		res, code := m.lookup(resourceType)
		if res == nil {
			return code
		}
		manifest := m.resourceManifest(res, opts)
		if outDir != "" {
			if err := WriteManifestFile(manifest, outDir); err != nil {
				Logger.Error(err.Error())
				return int(ExitError)
			}
			return int(ExitSuccess)
		}
		if err := writeJSONLine(m.stdout, manifest); err != nil {
			Logger.Error(err.Error())
			return int(ExitJSONError)
		}
		return int(ExitSuccess)
	}

	if outDir != "" {
		if err := m.WriteManifestsWith(outDir, opts); err != nil {
			Logger.Error(err.Error())
			return int(ExitError)
		}
		return int(ExitSuccess)
	}

	var docs []any
	for _, manifest := range m.ManifestsWith(opts) {
		docs = append(docs, manifest)
	}
	for _, manifest := range m.ExtensionManifests() {
		docs = append(docs, manifest)
	}
	for _, manifest := range m.ActionManifests() {
		docs = append(docs, manifest)
	}
	for _, doc := range docs {
		if err := writeJSONLine(m.stdout, doc); err != nil {
			Logger.Error(err.Error())
			return int(ExitJSONError)
		}
	}
	return int(ExitSuccess)
}

func (m *Manager) usage() {
	name := m.executable
	if name == "" {
		name = "resource"
	}
	fmt.Fprintf(m.stderr, "%s - Microsoft DSC command-based resource", name)
	if m.description != "" {
		fmt.Fprintf(m.stderr, ": %s", m.description)
	}
	fmt.Fprint(m.stderr, "\n\nUsage:\n")
	selector := ""
	if !m.single {
		selector = " --resource <type>"
	}
	fmt.Fprintf(m.stderr, "  %s get|set|test|delete|export%s [--input <json>]\n", name, selector)
	fmt.Fprintf(m.stderr, "  %s set|delete%s --what-if [--input <json>]\n", name, selector)
	fmt.Fprintf(m.stderr, "  %s schema%s\n", name, selector)
	fmt.Fprintf(m.stderr, "  %s manifest [--resource <type>] [--out-dir <dir>] [--list-name <name>]\n", name)
	if len(m.extOrder) > 0 {
		fmt.Fprintf(m.stderr, "  %s secret [--extension <type>] --name <name> [--vault <vault>]\n", name)
	}
	if len(m.actOrder) > 0 {
		fmt.Fprintf(m.stderr, "  %s action --action <type> [--input <json>] [--what-if]\n", name)
	}
	if !m.single {
		fmt.Fprintf(m.stderr, "\nRegistered resources:\n")
		for _, t := range m.order {
			fmt.Fprintf(m.stderr, "  %s\n", t)
		}
	}
	if len(m.extOrder) > 0 {
		fmt.Fprintf(m.stderr, "\nRegistered extensions:\n")
		for _, t := range m.extOrder {
			fmt.Fprintf(m.stderr, "  %s\n", t)
		}
	}
	if len(m.actOrder) > 0 {
		fmt.Fprintf(m.stderr, "\nRegistered actions:\n")
		for _, t := range m.actOrder {
			fmt.Fprintf(m.stderr, "  %s\n", t)
		}
	}
	fmt.Fprintln(m.stderr, "\nInput is read from --input or piped stdin. Output follows the DSC v3 JSON protocol.")
}

// ExecutableName returns the running binary's base name without a .exe
// suffix — a convenient default executable name for manifests.
func ExecutableName() string {
	name := filepath.Base(os.Args[0])
	return strings.TrimSuffix(name, ".exe")
}
