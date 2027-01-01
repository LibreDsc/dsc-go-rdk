package dsc

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

const testSecret = "s3cr3t-canary"

func TestSecureStringUnmarshal(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"plain string", `"` + testSecret + `"`, testSecret},
		{"secure wrapper", `{"secureString":"` + testSecret + `"}`, testSecret},
		{"wrapper with whitespace", " {\n  \"secureString\": \"" + testSecret + "\"\n} ", testSecret},
		{"empty string", `""`, ""},
		{"empty wrapper value", `{"secureString":""}`, ""},
		{"null", `null`, ""},
		{"escaped characters", `{"secureString":"a\"b\\c\u00e9"}`, "a\"b\\c\u00e9"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Start from a stale value: every accepted input must overwrite it.
			got := SecureString("stale")
			if err := json.Unmarshal([]byte(tt.input), &got); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got.Value() != tt.want {
				t.Errorf("Value() = %q, want %q", got.Value(), tt.want)
			}
			if got.IsEmpty() != (tt.want == "") {
				t.Errorf("IsEmpty() = %v for %q", got.IsEmpty(), tt.want)
			}
		})
	}
}

func TestSecureStringUnmarshalRejectsOtherShapes(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"number", `42`},
		{"boolean", `true`},
		{"array", `["` + testSecret + `"]`},
		{"empty object", `{}`},
		{"other key", `{"value":"` + testSecret + `"}`},
		{"secure object wrapper", `{"secureObject":{"token":"` + testSecret + `"}}`},
		{"extra key next to the wrapper key", `{"secureString":"` + testSecret + `","hint":"x"}`},
		{"wrapper value is a number", `{"secureString":42}`},
		{"wrapper value is an object", `{"secureString":{"nested":"` + testSecret + `"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got SecureString
			err := json.Unmarshal([]byte(tt.input), &got)
			if err == nil {
				t.Fatalf("Unmarshal(%s) succeeded with %q, want an error", tt.input, got.Value())
			}
			// The error is logged and shown to the user: it must describe the
			// shape without repeating the rejected value.
			if strings.Contains(err.Error(), testSecret) {
				t.Errorf("error leaks the rejected value: %v", err)
			}
		})
	}
}

type secureHolder struct {
	Name     string        `json:"name"`
	Token    SecureString  `json:"token,omitempty"`
	Always   SecureString  `json:"always"`
	Optional *SecureString `json:"optional,omitempty"`
}

func TestSecureStringInStruct(t *testing.T) {
	for _, input := range []string{
		`{"name":"n","token":"` + testSecret + `","always":"a"}`,
		`{"name":"n","token":{"secureString":"` + testSecret + `"},"always":{"secureString":"a"}}`,
	} {
		var got secureHolder
		if err := json.Unmarshal([]byte(input), &got); err != nil {
			t.Fatalf("Unmarshal(%s): %v", input, err)
		}
		if got.Token.Value() != testSecret || got.Always.Value() != "a" || got.Optional != nil {
			t.Errorf("Unmarshal(%s) = %#v", input, got)
		}
	}

	var absent secureHolder
	if err := json.Unmarshal([]byte(`{"name":"n"}`), &absent); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !absent.Token.IsEmpty() {
		t.Errorf("absent property must stay empty, got %q", absent.Token.Value())
	}
}

func TestSecureStringMarshal(t *testing.T) {
	data, err := json.Marshal(SecureString(testSecret))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	// Output always uses the engine's wrapper form, which the engine redacts
	// in results and traces.
	if want := `{"secureString":"` + testSecret + `"}`; string(data) != want {
		t.Errorf("Marshal = %s, want %s", data, want)
	}

	// omitempty drops an empty secret; a field without omitempty still uses
	// the wrapper form, and a nil pointer is dropped.
	holder, err := json.Marshal(secureHolder{Name: "n"})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if want := `{"name":"n","always":{"secureString":""}}`; string(holder) != want {
		t.Errorf("Marshal(holder) = %s, want %s", holder, want)
	}

	optional := SecureString(testSecret)
	holder, err = json.Marshal(secureHolder{Name: "n", Token: testSecret, Optional: &optional})
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	want := `{"name":"n","token":{"secureString":"` + testSecret + `"},"always":{"secureString":""},"optional":{"secureString":"` + testSecret + `"}}`
	if string(holder) != want {
		t.Errorf("Marshal(holder) = %s, want %s", holder, want)
	}
}

func TestSecureStringRoundTrip(t *testing.T) {
	data, err := json.Marshal(SecureString(testSecret))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var back SecureString
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if back != testSecret {
		t.Errorf("round trip = %q", back.Value())
	}
}

func TestSecureStringFormattingIsRedacted(t *testing.T) {
	secret := SecureString(testSecret)
	holder := secureHolder{Name: "n", Token: secret}

	// Every verb, including ones that do not fit a string, must print the
	// placeholder: a secret ends up in a log line through whatever format the
	// caller happened to use.
	for _, verb := range []string{"%s", "%v", "%+v", "%#v", "%q", "%x", "%X", "%d", "%t", "%20s", "%-20v"} {
		for name, value := range map[string]any{
			"value":     secret,
			"pointer":   &secret,
			"struct":    holder,
			"slice":     []SecureString{secret},
			"map":       map[string]SecureString{"k": secret},
			"interface": any(secret),
		} {
			if got := fmt.Sprintf(verb, value); strings.Contains(got, testSecret) {
				t.Errorf("Sprintf(%q, %s) leaks the secret: %q", verb, name, got)
			}
		}
	}
	for name, got := range map[string]string{
		"Sprint":     fmt.Sprint(secret),
		"Sprintln":   fmt.Sprintln("token", secret),
		"Errorf":     fmt.Errorf("token %v rejected", secret).Error(),
		"String()":   secret.String(),
		"GoString()": secret.GoString(),
	} {
		if strings.Contains(got, testSecret) {
			t.Errorf("%s leaks the secret: %q", name, got)
		}
	}

	if got := fmt.Sprintf("%s", secret); got != redactedSecureValue {
		t.Errorf("%%s = %q, want %q", got, redactedSecureValue)
	}
	if got := fmt.Sprintf("%#v", secret); got != `dsc.SecureString("<secureValue>")` {
		t.Errorf("%%#v = %q", got)
	}
	// An empty secret prints as nothing, so "not set" stays visible in logs.
	if got := SecureString("").String(); got != "" {
		t.Errorf("empty String() = %q, want empty", got)
	}
	// Value is the one deliberate way to read the secret.
	if secret.Value() != testSecret {
		t.Errorf("Value() = %q", secret.Value())
	}
}

func TestSecureStringSchema(t *testing.T) {
	schema := mustSchema[secureHolder](t, SchemaOptions{})
	props := schema["properties"].(map[string]any)

	token := props["token"].(map[string]any)
	if token["writeOnly"] != true {
		t.Errorf("token.writeOnly = %v, want true", token["writeOnly"])
	}
	if _, typed := token["type"]; typed {
		t.Errorf("a secure string has two input forms and must not pin one type: %v", token)
	}
	alternatives, ok := token["anyOf"].([]any)
	if !ok || len(alternatives) != 2 {
		t.Fatalf("token.anyOf = %v, want the plain and the wrapper form", token["anyOf"])
	}
	if plain := alternatives[0].(map[string]any); plain["type"] != "string" {
		t.Errorf("first alternative = %v, want a plain string", plain)
	}
	wrapper := alternatives[1].(map[string]any)
	if wrapper["type"] != "object" || wrapper["additionalProperties"] != false {
		t.Errorf("wrapper alternative = %v", wrapper)
	}
	if !reflect.DeepEqual(wrapper["required"], []string{"secureString"}) {
		t.Errorf("wrapper.required = %v", wrapper["required"])
	}
	inner := wrapper["properties"].(map[string]any)["secureString"].(map[string]any)
	if inner["type"] != "string" {
		t.Errorf("wrapper secureString property = %v", inner)
	}

	// The usual rules decide whether the property is required, and a pointer
	// gets the same fragment.
	if !reflect.DeepEqual(schema["required"], []string{"always", "name"}) {
		t.Errorf("required = %v", schema["required"])
	}
	if optional := props["optional"].(map[string]any); optional["writeOnly"] != true || optional["anyOf"] == nil {
		t.Errorf("pointer to a secure string = %v", optional)
	}

	// Each generated schema gets its own fragment: annotating one property
	// must not change another.
	token["description"] = "changed"
	if always := props["always"].(map[string]any); always["description"] != nil {
		t.Errorf("secure string fragments are shared between properties: %v", always)
	}
}

func TestSecureStringSchemaTagRules(t *testing.T) {
	type described struct {
		Token  SecureString   `json:"token,omitempty" description:"The token." dsc:"writeOnly"`
		Tokens []SecureString `json:"tokens,omitempty"`
	}
	schema := mustSchema[described](t, SchemaOptions{})
	props := schema["properties"].(map[string]any)
	token := props["token"].(map[string]any)
	if token["description"] != "The token." || token["writeOnly"] != true {
		t.Errorf("token = %v", token)
	}
	tokens := props["tokens"].(map[string]any)
	if tokens["type"] != "array" || tokens["items"].(map[string]any)["writeOnly"] != true {
		t.Errorf("list of secure strings = %v", tokens)
	}

	type readOnlySecret struct {
		Token SecureString `json:"token,omitempty" dsc:"readOnly"`
	}
	if _, err := GenerateSchema[readOnlySecret](SchemaOptions{}); err == nil || !strings.Contains(err.Error(), "SecureString") {
		t.Errorf("readOnly on a secure string: err = %v, want an error naming SecureString", err)
	}

	type enumSecret struct {
		Token SecureString `json:"token,omitempty" enum:"a,b"`
	}
	if _, err := GenerateSchema[enumSecret](SchemaOptions{}); err == nil || !strings.Contains(err.Error(), "SecureString") {
		t.Errorf("enum on a secure string: err = %v, want an error naming SecureString", err)
	}
}

// secretState is a state with a write-only secret, as a credential-style
// resource declares it.
type secretState struct {
	ExistProperty
	Name  string       `json:"name"`
	Token SecureString `json:"token,omitempty"`
}

// secretHandler records the secret it was asked to store and never returns it.
type secretHandler struct{ stored map[string]string }

func (h *secretHandler) Get(_ context.Context, in secretState) (secretState, error) {
	if _, ok := h.stored[in.Name]; !ok {
		return NotFound(secretState{Name: in.Name}, "Test/Secret", in.Name)
	}
	return secretState{Name: in.Name}, nil
}

func (h *secretHandler) Set(ctx context.Context, desired secretState) (secretState, error) {
	h.stored[desired.Name] = desired.Token.Value()
	return h.Get(ctx, desired)
}

func TestSecureStringThroughResource(t *testing.T) {
	for name, input := range map[string]string{
		"plain":   `{"name":"api","token":"` + testSecret + `"}`,
		"wrapper": `{"name":"api","token":{"secureString":"` + testSecret + `"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			h := &secretHandler{stored: map[string]string{}}
			r, err := NewResource[secretState](h, ResourceConfig{Type: "Test/Secret", Version: "0.1.0", SetReturn: SetReturnStateAndDiff})
			if err != nil {
				t.Fatalf("NewResource: %v", err)
			}
			out, err := runAny(t, r, opSet, input, false)
			if err != nil {
				t.Fatalf("set: %v", err)
			}
			if h.stored["api"] != testSecret {
				t.Errorf("handler received %q, want the secret", h.stored["api"])
			}
			if strings.Contains(out, testSecret) {
				t.Errorf("set output leaks the secret: %s", out)
			}
		})
	}
}

// writeOnlyState has a secret and a plain write-only flag next to an ordinary
// property.
type writeOnlyState struct {
	ExistProperty
	Name  string       `json:"name"`
	Value string       `json:"value,omitempty"`
	Token SecureString `json:"token,omitempty"`
	Force bool         `json:"force,omitempty" dsc:"writeOnly"`
}

type writeOnlyHandler struct{ value string }

func (h writeOnlyHandler) Get(_ context.Context, in writeOnlyState) (writeOnlyState, error) {
	return writeOnlyState{Name: in.Name, Value: h.value}, nil
}

// The library-synthesized test must judge write-only properties the way the
// engine's synthetic test does: they are never part of the actual state, so
// they cannot make an instance differ.
func TestSynthesizedTestSkipsWriteOnlyProperties(t *testing.T) {
	r, err := NewResource[writeOnlyState](writeOnlyHandler{value: "v"}, ResourceConfig{
		Type: "Test/WriteOnly", Version: "0.1.0", SynthesizeTest: true, TestReturn: TestReturnStateAndDiff,
	})
	if err != nil {
		t.Fatalf("NewResource: %v", err)
	}
	tests := []struct {
		name     string
		input    string
		wantDiff string
	}{
		{"plain secret", `{"name":"n","value":"v","token":"` + testSecret + `"}`, `[]`},
		{"wrapped secret", `{"name":"n","value":"v","token":{"secureString":"` + testSecret + `"}}`, `[]`},
		{"write-only flag", `{"name":"n","value":"v","force":true}`, `[]`},
		{"ordinary drift is still reported", `{"name":"n","value":"other","token":"` + testSecret + `","force":true}`, `["value"]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := runAny(t, r, opTest, tt.input, false)
			if err != nil {
				t.Fatalf("test: %v", err)
			}
			got := lines(out)
			if len(got) != 2 {
				t.Fatalf("expected 2 lines, got %q", out)
			}
			if got[1] != tt.wantDiff {
				t.Errorf("differing properties = %s, want %s", got[1], tt.wantDiff)
			}
			wantInDesiredState := tt.wantDiff == `[]`
			if strings.Contains(got[0], `"_inDesiredState":true`) != wantInDesiredState {
				t.Errorf("state line = %s, want _inDesiredState=%v", got[0], wantInDesiredState)
			}
			if strings.Contains(out, testSecret) {
				t.Errorf("test output leaks the secret: %s", out)
			}
		})
	}
}

func TestWithoutWriteOnly(t *testing.T) {
	schema := map[string]any{"properties": map[string]any{
		"token": map[string]any{"writeOnly": true},
		"value": map[string]any{"type": "string"},
		"off":   map[string]any{"writeOnly": false},
	}}
	got := withoutWriteOnly([]string{"off", "token", "unknown", "value"}, schema)
	if want := []string{"off", "unknown", "value"}; !reflect.DeepEqual(got, want) {
		t.Errorf("withoutWriteOnly = %v, want %v", got, want)
	}
	// A schema override of any JSON-marshalable type works the same.
	raw := json.RawMessage(`{"properties":{"token":{"writeOnly":true}}}`)
	if got := withoutWriteOnly([]string{"token", "value"}, raw); !reflect.DeepEqual(got, []string{"value"}) {
		t.Errorf("withoutWriteOnly with a raw schema = %v", got)
	}
	// Nothing to filter, or a schema that says nothing: the list is returned as is.
	if got := withoutWriteOnly(nil, schema); got != nil {
		t.Errorf("withoutWriteOnly(nil) = %v", got)
	}
	if got := withoutWriteOnly([]string{"a"}, "not a schema"); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("withoutWriteOnly with an unusable schema = %v", got)
	}
}
