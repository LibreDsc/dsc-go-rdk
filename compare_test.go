package dsc

import (
	"encoding/json"
	"reflect"
	"testing"
)

type cmpState struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"`
	Count int    `json:"count,omitempty"`
}

func TestCompareStatesSubsetSemantics(t *testing.T) {
	desired := map[string]any{"name": "a", "value": "x"}
	actual := cmpState{Name: "a", Value: "y", Count: 3}

	got := CompareStates(desired, actual)
	want := []string{"value"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CompareStates = %v, want %v", got, want)
	}
}

func TestCompareStatesRawInputAndCanonicalSkip(t *testing.T) {
	raw := json.RawMessage(`{"name":"a","_exist":false,"missing":"v"}`)
	actual := cmpState{Name: "a"}

	got := CompareStates(raw, actual)
	want := []string{"missing"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CompareStates = %v, want %v", got, want)
	}
}

func TestCompareStatesInDesiredState(t *testing.T) {
	desired := cmpState{Name: "a", Value: "x"}
	actual := cmpState{Name: "a", Value: "x", Count: 9}
	if diff := CompareStates(desired, actual); len(diff) != 0 {
		t.Errorf("expected no diff, got %v", diff)
	}
}

func TestCompareAllStatesBothDirections(t *testing.T) {
	before := cmpState{Name: "a", Value: "x"}
	after := cmpState{Name: "a", Count: 2}

	got := CompareAllStates(before, after)
	// value disappeared, count appeared
	want := []string{"count", "value"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("CompareAllStates = %v, want %v", got, want)
	}
}

func TestCompareAllStatesEqual(t *testing.T) {
	s := cmpState{Name: "a", Value: "x", Count: 1}
	if diff := CompareAllStates(s, s); len(diff) != 0 {
		t.Errorf("expected no diff, got %v", diff)
	}
}

type cmpSecret struct {
	Name  string       `json:"name"`
	Token SecureString `json:"token,omitempty"`
}

func TestCompareStatesSkipsSecureValues(t *testing.T) {
	actual := cmpSecret{Name: "a"} // a resource never returns the secret

	// A SecureString field marshals as the engine's wrapper and is skipped.
	if diff := CompareStates(cmpSecret{Name: "a", Token: "s3cr3t"}, actual); len(diff) != 0 {
		t.Errorf("struct with a secure string: diff = %v, want none", diff)
	}
	// The same through raw input, as the engine sends a secure parameter.
	for _, raw := range []string{
		`{"name":"a","token":{"secureString":"s3cr3t"}}`,
		`{"name":"a","token":{"secureObject":{"user":"u","password":"p"}}}`,
	} {
		if diff := CompareStates(json.RawMessage(raw), actual); len(diff) != 0 {
			t.Errorf("CompareStates(%s) = %v, want no diff", raw, diff)
		}
	}
	// Other properties are still compared next to a secure value.
	got := CompareStates(cmpSecret{Name: "b", Token: "s3cr3t"}, actual)
	if want := []string{"name"}; !reflect.DeepEqual(got, want) {
		t.Errorf("diff = %v, want %v", got, want)
	}
}

func TestCompareStatesComparesObjectsThatOnlyLookSecure(t *testing.T) {
	actual := map[string]any{"name": "a"}
	for _, raw := range []string{
		`{"name":"a","token":"plain"}`,                         // a plain string is an ordinary value
		`{"name":"a","token":{"secureString":"x","hint":"y"}}`, // more than the wrapper key
		`{"name":"a","token":{"value":"x"}}`,                   // a different key
		`{"name":"a","token":{}}`,                              // an empty object
		`{"name":"a","token":["secureString"]}`,                // not an object
	} {
		got := CompareStates(json.RawMessage(raw), actual)
		if want := []string{"token"}; !reflect.DeepEqual(got, want) {
			t.Errorf("CompareStates(%s) = %v, want %v", raw, got, want)
		}
	}
}
