package dsc

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// secureStringKey is the single key of the wrapper object the DSC engine uses
// to transport secure string values; secureObjectKey is its counterpart for
// secure objects.
const (
	secureStringKey = "secureString"
	secureObjectKey = "secureObject"
)

// redactedSecureValue is what the engine prints in place of a secure value;
// [SecureString.String] uses the same text.
const redactedSecureValue = "<secureValue>"

// SecureString is a string property that carries a secret, such as a token
// or password. Use it instead of string for write-only secret properties:
//
//	type Credential struct {
//	    Name  string           `json:"name"`
//	    Token dsc.SecureString `json:"token,omitempty" description:"Access token."`
//	}
//
// Input may be a plain JSON string or the engine's secure wrapper object,
// {"secureString": "..."}, which is what a configuration passes when the
// value comes from a secureString parameter or the secret() function. Output
// always uses the wrapper form, so the engine redacts the value in results
// and trace messages. The generated schema accepts both input forms and marks
// the property writeOnly.
//
// Read the secret with [SecureString.Value]. Formatting a SecureString with
// the fmt package prints a redacted placeholder whatever the verb, also when
// it is an exported field of a struct being printed.
type SecureString string

// Value returns the secret.
func (s SecureString) Value() string { return string(s) }

// IsEmpty reports whether no secret was provided.
func (s SecureString) IsEmpty() bool { return s == "" }

// String returns a redacted placeholder so a secret is not logged by accident.
func (s SecureString) String() string {
	if s == "" {
		return ""
	}
	return redactedSecureValue
}

// GoString returns a redacted placeholder for the %#v verb.
func (s SecureString) GoString() string { return fmt.Sprintf("dsc.SecureString(%q)", s.String()) }

// Format implements [fmt.Formatter] so that every verb prints the redacted
// placeholder. String alone does not cover it: for a verb that does not fit a
// string, such as %d, fmt reports the mismatch together with the raw value.
func (s SecureString) Format(f fmt.State, verb rune) {
	if verb == 'v' && f.Flag('#') {
		fmt.Fprint(f, s.GoString())
		return
	}
	fmt.Fprintf(f, fmt.FormatString(f, verb), s.String())
}

// MarshalJSON emits the engine's secure wrapper object.
func (s SecureString) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]string{secureStringKey: string(s)})
}

// UnmarshalJSON accepts a plain string, the secure wrapper object, or null.
func (s *SecureString) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*s = ""
		return nil
	}
	if data[0] == '"' {
		var plain string
		if err := json.Unmarshal(data, &plain); err != nil {
			return err
		}
		*s = SecureString(plain)
		return nil
	}
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(data, &wrapper); err != nil {
		return fmt.Errorf("secure string must be a string or a {%q: ...} object", secureStringKey)
	}
	raw, ok := wrapper[secureStringKey]
	if !ok || len(wrapper) != 1 {
		return fmt.Errorf("secure string object must have exactly one %q property", secureStringKey)
	}
	var value string
	if err := json.Unmarshal(raw, &value); err != nil {
		return fmt.Errorf("%q must be a string", secureStringKey)
	}
	*s = SecureString(value)
	return nil
}

// secureStringSchema is the JSON Schema fragment for a [SecureString]
// property: either input form, never returned.
func secureStringSchema() map[string]any {
	return map[string]any{
		"writeOnly": true,
		"anyOf": []any{
			map[string]any{"type": "string"},
			map[string]any{
				"type": "object",
				"properties": map[string]any{
					secureStringKey: map[string]any{"type": "string"},
				},
				"required":             []string{secureStringKey},
				"additionalProperties": false,
			},
		},
	}
}
