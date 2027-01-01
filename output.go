package dsc

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

func newJSONDecoder(data []byte) *json.Decoder {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	return dec
}

// writeJSONLine writes v as one compact JSON line — the framing every DSC
// stdout message uses.
func writeJSONLine(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return NewExitCodeErrorf(ExitJSONError, "failed to marshal output: %v", err)
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

// writeStringArrayLine writes a JSON array of strings, normalizing nil to []
// (the engine expects an array, never null).
func writeStringArrayLine(w io.Writer, values []string) error {
	if values == nil {
		values = []string{}
	}
	return writeJSONLine(w, values)
}

// stateToMap converts a state to its JSON object form, keeping integer
// precision. A state that marshals to JSON null yields an empty object.
func stateToMap(state any) (map[string]any, error) {
	data, err := json.Marshal(state)
	if err != nil {
		return nil, NewExitCodeErrorf(ExitJSONError, "failed to marshal state: %v", err)
	}
	var m map[string]any
	if err := newJSONDecoder(data).Decode(&m); err != nil {
		return nil, NewExitCodeErrorf(ExitJSONError, "failed to decode state object: %v", err)
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

// mergeInDesiredState returns state as a JSON map with the canonical
// _inDesiredState property merged in — the engine expects test output to
// carry it inside the state object.
func mergeInDesiredState(state any, inDesiredState bool) (map[string]any, error) {
	m, err := stateToMap(state)
	if err != nil {
		return nil, err
	}
	m[inDesiredStateProperty] = inDesiredState
	return m, nil
}

// inputMetadata returns the canonical _metadata value of an input instance,
// or nil when the input carries none.
func inputMetadata(input json.RawMessage) json.RawMessage {
	if len(input) == 0 {
		return nil
	}
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(input, &probe); err != nil {
		return nil
	}
	metadata := bytes.TrimSpace(probe[metadataProperty])
	if len(metadata) == 0 || bytes.Equal(metadata, []byte("null")) {
		return nil
	}
	return metadata
}

// echoMetadata adds the input's _metadata to an output state (see the
// canonical property notes in exist.go). A state without _metadata receives
// the input value unchanged. A state that already has a _metadata object
// keeps every key it set and gains the input keys it lacks.
func echoMetadata(state map[string]any, metadata json.RawMessage) {
	if metadata == nil {
		return
	}
	own, present := state[metadataProperty]
	if !present || own == nil {
		state[metadataProperty] = metadata
		return
	}
	ownObject, ok := own.(map[string]any)
	if !ok {
		return
	}
	var echoed map[string]any
	if err := newJSONDecoder(metadata).Decode(&echoed); err != nil {
		return
	}
	for key, value := range echoed {
		if _, set := ownObject[key]; !set {
			ownObject[key] = value
		}
	}
}

// writeState writes a get or set state line. Without input metadata the
// state is marshaled as is, which keeps the struct's property order; with it
// the state is written in object form with _metadata echoed.
func writeState(w io.Writer, state any, metadata json.RawMessage) error {
	if metadata == nil {
		return writeJSONLine(w, state)
	}
	m, err := stateToMap(state)
	if err != nil {
		return err
	}
	echoMetadata(m, metadata)
	return writeJSONLine(w, m)
}
