package dsc

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// ExitCode is a DSC resource process exit code. Zero is success; any other
// value is a failure. The constants below follow the numbering used by the
// DSC engine itself and are advertised in generated manifests.
type ExitCode int

const (
	// ExitSuccess indicates the operation completed successfully.
	ExitSuccess ExitCode = 0

	// ExitError indicates a general (framework or usage) error.
	ExitError ExitCode = 1

	// ExitResourceError indicates the resource handler returned an error.
	ExitResourceError ExitCode = 2

	// ExitJSONError indicates a JSON serialization or deserialization error.
	ExitJSONError ExitCode = 3

	// ExitInvalidInput indicates the operation input was missing or not valid JSON.
	ExitInvalidInput ExitCode = 4

	// ExitSchemaValidation indicates a schema validation error.
	ExitSchemaValidation ExitCode = 5

	// ExitNotFound indicates the requested instance was not found.
	ExitNotFound ExitCode = 6
)

// defaultExitCodes returns the exit code descriptions advertised in every
// generated manifest, before resource-specific rules are merged in.
func defaultExitCodes() map[string]string {
	return map[string]string{
		"0": "Success",
		"1": "Error",
		"2": "Resource error",
		"3": "JSON serialization error",
		"4": "Invalid input",
		"5": "Schema validation error",
		"6": "Resource not found",
	}
}

// ExitCodeError wraps an error with an explicit exit code. Returning one
// from a handler overrides all other exit code resolution.
type ExitCodeError struct {
	Err  error
	Code ExitCode
}

// Error returns the wrapped error's message.
func (e *ExitCodeError) Error() string { return e.Err.Error() }

// Unwrap returns the wrapped error, supporting errors.Is and errors.As.
func (e *ExitCodeError) Unwrap() error { return e.Err }

// NewExitCodeError creates an error that carries a specific exit code.
func NewExitCodeError(code ExitCode, err error) *ExitCodeError {
	return &ExitCodeError{Code: code, Err: err}
}

// NewExitCodeErrorf creates a formatted error that carries a specific exit code.
func NewExitCodeErrorf(code ExitCode, format string, args ...any) *ExitCodeError {
	return &ExitCodeError{Code: code, Err: fmt.Errorf(format, args...)}
}

// NotFoundError indicates a resource instance does not exist. Handlers whose
// state struct embeds [ExistProperty] should usually prefer returning the
// instance with _exist:false (see [NotFound]); NotFoundError is for the cases
// where an error is the right answer, and maps to [ExitNotFound].
type NotFoundError struct {
	ResourceType string
	Identifiers  []string
}

// Error returns "<type> not found", listing identifiers when present.
func (e *NotFoundError) Error() string {
	if len(e.Identifiers) == 0 {
		return fmt.Sprintf("%s not found", e.ResourceType)
	}
	return fmt.Sprintf("%s not found: %s", e.ResourceType, strings.Join(e.Identifiers, ", "))
}

// NewNotFoundError creates a NotFoundError for the given resource type and
// identifying values.
func NewNotFoundError(resourceType string, identifiers ...string) *NotFoundError {
	return &NotFoundError{ResourceType: resourceType, Identifiers: identifiers}
}

// ExitCodeRule maps errors matching a predicate to an exit code. Rules are
// evaluated in declaration order; put the most specific rules first.
type ExitCodeRule struct {
	Code        ExitCode
	Description string
	Matches     func(error) bool
}

// RuleForError builds an ExitCodeRule matching any error that unwraps to
// type E (via errors.As).
func RuleForError[E error](code ExitCode, description string) ExitCodeRule {
	return ExitCodeRule{
		Code:        code,
		Description: description,
		Matches: func(err error) bool {
			var target E
			return errors.As(err, &target)
		},
	}
}

// RuleForSentinel builds an ExitCodeRule matching any error that unwraps to
// the given sentinel (via errors.Is).
func RuleForSentinel(target error, code ExitCode, description string) ExitCodeRule {
	return ExitCodeRule{
		Code:        code,
		Description: description,
		Matches:     func(err error) bool { return errors.Is(err, target) },
	}
}

// resolveExitCode maps an error from a handler to a process exit code.
// Precedence: explicit *ExitCodeError, then resource rules in declaration
// order, then built-in error types, then the fallback code.
func resolveExitCode(err error, rules []ExitCodeRule, fallback ExitCode) ExitCode {
	if err == nil {
		return ExitSuccess
	}
	var ece *ExitCodeError
	if errors.As(err, &ece) {
		return ece.Code
	}
	for _, r := range rules {
		if r.Matches != nil && r.Matches(err) {
			return r.Code
		}
	}
	var nfe *NotFoundError
	if errors.As(err, &nfe) {
		return ExitNotFound
	}
	var syn *json.SyntaxError
	var typ *json.UnmarshalTypeError
	if errors.As(err, &syn) || errors.As(err, &typ) {
		return ExitJSONError
	}
	return fallback
}

// mergeExitCodes returns the manifest exitCodes map: defaults overlaid with
// resource-specific rule descriptions.
func mergeExitCodes(rules []ExitCodeRule) map[string]string {
	codes := defaultExitCodes()
	for _, r := range rules {
		if r.Description != "" {
			codes[strconv.Itoa(int(r.Code))] = r.Description
		}
	}
	return codes
}
