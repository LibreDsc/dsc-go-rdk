package dsc

import (
	"encoding/json"
	"sort"
	"strings"
)

// CompareStates compares a desired state against an actual state and returns
// the names of properties that differ. Only keys present in desired are
// checked — keys absent from desired but present in actual are ignored. This
// matches Test semantics, where the user only specifies the subset of
// properties they care about. Canonical properties (leading underscore) are
// skipped. Both values may be structs or raw JSON maps.
//
// A desired property that holds a secure value is skipped as well: the
// engine's secure wrapper object, which is also how a [SecureString] field
// marshals, has no counterpart in an actual state that never returns the
// secret. The engine's own test skips secure values the same way. A handler
// that can verify a secret compares it itself and adds the property name to
// the result.
func CompareStates(desired, actual any) []string {
	desiredMap, ok1 := toJSONMap(desired)
	actualMap, ok2 := toJSONMap(actual)
	if !ok1 || !ok2 {
		return nil
	}

	var differing []string
	for key, desiredVal := range desiredMap {
		if strings.HasPrefix(key, "_") || isSecureValue(desiredVal) {
			continue
		}
		actualVal, ok := actualMap[key]
		if !ok || string(desiredVal) != string(actualVal) {
			differing = append(differing, key)
		}
	}
	sort.Strings(differing)
	return differing
}

// CompareAllStates compares two full states and returns every property name
// that differs, including properties absent in before but present in after
// (newly-set optional fields) and vice versa. Canonical properties (leading
// underscore) are skipped. Use this to build changedProperties from a
// before/after pair around Set.
func CompareAllStates(before, after any) []string {
	beforeMap, ok1 := toJSONMap(before)
	afterMap, ok2 := toJSONMap(after)
	if !ok1 || !ok2 {
		return nil
	}

	seen := make(map[string]bool)
	var differing []string

	for key, beforeVal := range beforeMap {
		if strings.HasPrefix(key, "_") {
			continue
		}
		seen[key] = true
		afterVal, ok := afterMap[key]
		if !ok || string(beforeVal) != string(afterVal) {
			differing = append(differing, key)
		}
	}
	for key := range afterMap {
		if strings.HasPrefix(key, "_") || seen[key] {
			continue
		}
		differing = append(differing, key)
	}
	sort.Strings(differing)
	return differing
}

// isSecureValue reports whether a raw JSON value is the engine's secure
// wrapper: an object whose only key is secureString or secureObject.
func isSecureValue(raw json.RawMessage) bool {
	trimmed := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(trimmed, "{") {
		return false
	}
	var wrapper map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wrapper); err != nil || len(wrapper) != 1 {
		return false
	}
	for key := range wrapper {
		return key == secureStringKey || key == secureObjectKey
	}
	return false
}

// toJSONMap round-trips a value through JSON into a map of raw property
// values. Values that are already raw JSON ([]byte / json.RawMessage) are
// unmarshaled directly.
func toJSONMap(v any) (map[string]json.RawMessage, bool) {
	var data []byte
	switch t := v.(type) {
	case json.RawMessage:
		data = t
	case []byte:
		data = t
	default:
		var err error
		data, err = json.Marshal(v)
		if err != nil {
			return nil, false
		}
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, false
	}
	return m, true
}
