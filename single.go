package dsc

import "os"

// manager builds the one-entry Manager backing a single-resource binary.
func (r *Resource[T]) manager(executable string) *Manager {
	m := NewManager(executable, WithDescription(r.cfg.Description))
	m.single = true
	MustRegister(m, r)
	return m
}

// Run executes the single-resource CLI over args (typically os.Args[1:]) and
// returns the process exit code. executable is the binary name written into
// the generated manifest; [ExecutableName] is a convenient default.
func (r *Resource[T]) Run(executable string, args []string) int {
	return r.manager(executable).Run(args)
}

// Main runs the single-resource CLI over os.Args and exits the process with
// the resulting code.
func (r *Resource[T]) Main(executable string) {
	os.Exit(r.Run(executable, os.Args[1:]))
}
