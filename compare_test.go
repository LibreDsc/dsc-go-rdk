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
