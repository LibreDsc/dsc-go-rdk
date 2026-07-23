package dsc

import (
	"fmt"
	"io"
	"os"
)

// stdinInput returns the piped stdin contents, or nil when stdin is a
// terminal (no piped data).
func stdinInput() []byte {
	stat, err := os.Stdin.Stat()
	if err != nil || (stat.Mode()&os.ModeCharDevice) != 0 {
		return nil
	}
	data, err := io.ReadAll(os.Stdin)
	if err != nil {
		return nil
	}
	return data
}

// resolveInput picks the operation input: the --input flag value when given,
// otherwise piped stdin data. required marks operations that cannot run
// without input (get/set/test/delete); export treats missing input as an
// empty filter. Missing or malformed input maps to ExitInvalidInput.
func resolveInput(inputFlag string, stdin []byte, required bool) ([]byte, error) {
	data := []byte(inputFlag)
	if len(data) == 0 {
		data = stdin
	}
	if len(data) == 0 {
		if required {
			return nil, NewExitCodeErrorf(ExitInvalidInput, "no input provided: use --input or pipe JSON to stdin")
		}
		return nil, nil
	}
	if !isJSON(data) {
		return nil, NewExitCodeErrorf(ExitInvalidInput, "input is not valid JSON")
	}
	return data, nil
}

func isJSON(data []byte) bool {
	var v any
	return jsonUnmarshalStrictNumbers(data, &v) == nil
}

// jsonUnmarshalStrictNumbers is json.Unmarshal with UseNumber, so validity
// checks don't lose integer precision.
func jsonUnmarshalStrictNumbers(data []byte, v any) error {
	dec := newJSONDecoder(data)
	if err := dec.Decode(v); err != nil {
		return err
	}
	// Reject trailing garbage after the first JSON value.
	if _, err := dec.Token(); err != io.EOF {
		return fmt.Errorf("unexpected trailing data after JSON value")
	}
	return nil
}
