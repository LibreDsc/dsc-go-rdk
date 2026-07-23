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

// mergeInDesiredState returns state as a JSON map with the canonical
// _inDesiredState property merged in — the engine expects test output to
// carry it inside the state object.
func mergeInDesiredState(state any, inDesiredState bool) (map[string]any, error) {
	data, err := json.Marshal(state)
	if err != nil {
		return nil, NewExitCodeErrorf(ExitJSONError, "failed to marshal state: %v", err)
	}
	var m map[string]any
	dec := newJSONDecoder(data)
	if err := dec.Decode(&m); err != nil {
		return nil, NewExitCodeErrorf(ExitJSONError, "failed to decode state object: %v", err)
	}
	m["_inDesiredState"] = inDesiredState
	return m, nil
}
