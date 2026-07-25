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
//	<exe> manifest [--resource <type>] [--out-dir <dir>]
//
// In single-resource mode (a Manager built by [Resource.Run]) the --resource
// selector is optional.
type Manager struct {
	executable  string
	description string
	resources   map[string]resource
	order       []string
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

// NewManager creates a multi-resource host. executable is the binary name
// written into generated manifests (e.g. "dsc-databricks").
func NewManager(executable string, opts ...ManagerOption) *Manager {
	m := &Manager{
		executable: executable,
		resources:  make(map[string]resource),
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
	name := r.typeName()
	if _, exists := m.resources[name]; exists {
		return fmt.Errorf("dsc: resource type %s registered twice", name)
	}
	m.resources[name] = r
	m.order = append(m.order, name)
	return nil
}

// MustRegister is [Register] but panics on duplicate registration.
func MustRegister[T any](m *Manager, r *Resource[T]) {
	if err := Register(m, r); err != nil {
		panic(err)
	}
}

// ResourceTypes lists the registered resource type names in registration
// order.
func (m *Manager) ResourceTypes() []string {
	return append([]string(nil), m.order...)
}

// Manifests returns the manifest for every registered resource, in
// registration order.
func (m *Manager) Manifests() []*Manifest {
	manifests := make([]*Manifest, 0, len(m.order))
	for _, name := range m.order {
		manifests = append(manifests, m.resources[name].buildManifest(m.executable, !m.single))
	}
	return manifests
}

// WriteManifests writes every resource's manifest file into dir.
func (m *Manager) WriteManifests(dir string) error {
	for _, manifest := range m.Manifests() {
		if err := WriteManifestFile(manifest, dir); err != nil {
			return err
		}
	}
	return nil
}

// Main runs the CLI over os.Args and exits the process with the resulting
// code.
func (m *Manager) Main() {
	os.Exit(m.Run(os.Args[1:]))
}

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
	var resourceType, input, outDir string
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
	}
	if err := fs.Parse(args[1:]); err != nil {
		return int(ExitError)
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(m.stderr, "unexpected argument %q\n", fs.Arg(0))
		return int(ExitError)
	}

	if op == opManifest {
		return m.runManifest(resourceType, outDir)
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

// runManifest prints manifests to stdout (one JSON line each) or writes
// manifest files when outDir is given.
func (m *Manager) runManifest(resourceType, outDir string) int {
	var manifests []*Manifest
	if resourceType != "" {
		res, code := m.lookup(resourceType)
		if res == nil {
			return code
		}
		manifests = []*Manifest{res.buildManifest(m.executable, !m.single)}
	} else {
		manifests = m.Manifests()
	}

	if outDir != "" {
		for _, manifest := range manifests {
			if err := WriteManifestFile(manifest, outDir); err != nil {
				Logger.Error(err.Error())
				return int(ExitError)
			}
		}
		return int(ExitSuccess)
	}
	for _, manifest := range manifests {
		if err := writeJSONLine(m.stdout, manifest); err != nil {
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
	fmt.Fprintf(m.stderr, "  %s manifest [--resource <type>] [--out-dir <dir>]\n", name)
	if !m.single {
		fmt.Fprintf(m.stderr, "\nRegistered resources:\n")
		for _, t := range m.order {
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
