package dsc

import (
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

type customErr struct{ msg string }

func (e *customErr) Error() string { return e.msg }

var errSentinel = errors.New("sentinel")

func TestResolveExitCodeExplicitWinsOverRules(t *testing.T) {
	rules := []ExitCodeRule{RuleForError[*customErr](10, "custom")}
	err := NewExitCodeError(ExitSchemaValidation, &customErr{"x"})
	if code := resolveExitCode(err, rules, ExitResourceError); code != ExitSchemaValidation {
		t.Errorf("code = %d, want %d", code, ExitSchemaValidation)
	}
}

func TestResolveExitCodeRuleOrder(t *testing.T) {
	rules := []ExitCodeRule{
		RuleForSentinel(errSentinel, 20, "sentinel"),
		RuleForError[*customErr](10, "custom"),
	}
	err := fmt.Errorf("wrap: %w", &customErr{"x"})
	if code := resolveExitCode(err, rules, ExitResourceError); code != 10 {
		t.Errorf("code = %d, want 10", code)
	}
	if code := resolveExitCode(fmt.Errorf("w: %w", errSentinel), rules, ExitResourceError); code != 20 {
		t.Errorf("code = %d, want 20", code)
	}
}

func TestResolveExitCodeBuiltins(t *testing.T) {
	if code := resolveExitCode(NewNotFoundError("X/Y", "id"), nil, ExitResourceError); code != ExitNotFound {
		t.Errorf("not found code = %d, want %d", code, ExitNotFound)
	}
	var jsonErr error = &json.SyntaxError{}
	if code := resolveExitCode(fmt.Errorf("w: %w", jsonErr), nil, ExitResourceError); code != ExitJSONError {
		t.Errorf("json code = %d, want %d", code, ExitJSONError)
	}
	if code := resolveExitCode(errors.New("plain"), nil, ExitResourceError); code != ExitResourceError {
		t.Errorf("fallback code = %d, want %d", code, ExitResourceError)
	}
	if code := resolveExitCode(nil, nil, ExitResourceError); code != ExitSuccess {
		t.Errorf("nil code = %d, want 0", code)
	}
}

func TestMergeExitCodes(t *testing.T) {
	rules := []ExitCodeRule{{Code: 42, Description: "Answer missing"}}
	codes := mergeExitCodes(rules)
	if codes["42"] != "Answer missing" {
		t.Errorf("codes[42] = %q", codes["42"])
	}
	if codes["0"] != "Success" {
		t.Errorf("codes[0] = %q", codes["0"])
	}
}
