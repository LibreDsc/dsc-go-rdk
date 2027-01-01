package dsc

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// extrasEchoInput is the input of the test action. Name is required; the
// other properties are optional.
type extrasEchoInput struct {
	Name  string       `json:"name" description:"Who to greet."`
	Note  string       `json:"note,omitempty" description:"An optional note."`
	Token SecureString `json:"token,omitempty" description:"An optional secret."`
}

type extrasEchoOutput struct {
	Greeting string `json:"greeting" description:"The greeting."`
	Mode     string `json:"mode" description:"How the action ran."`
	HasToken bool   `json:"has_token,omitempty" description:"Whether a token was provided."`
}

// extrasEchoHandler implements Invokable only.
type extrasEchoHandler struct{ err error }

func (h extrasEchoHandler) Invoke(_ context.Context, in extrasEchoInput) (extrasEchoOutput, error) {
	if h.err != nil {
		return extrasEchoOutput{}, h.err
	}
	return extrasEchoOutput{Greeting: "hello " + in.Name, Mode: "actual", HasToken: !in.Token.IsEmpty()}, nil
}

// extrasEchoWhatIfHandler adds InvokeWhatIf.
type extrasEchoWhatIfHandler struct{ extrasEchoHandler }

func (h extrasEchoWhatIfHandler) InvokeWhatIf(_ context.Context, in extrasEchoInput) (extrasEchoOutput, error) {
	return extrasEchoOutput{Greeting: "hello " + in.Name, Mode: "whatIf"}, nil
}

func extrasEchoConfig() ActionConfig {
	return ActionConfig{
		Type:        "Test.Action/Echo",
		Version:     "0.1.0",
		Description: "Greets",
		Tags:        []string{"test"},
	}
}

// engineActionManifestFields are the top-level fields of the engine's action
// manifest, which rejects any other field; engineActionInvokeFields the ones
// of its invoke method.
var (
	engineActionManifestFields = []string{
		"$schema", "type", "version", "author", "condition", "deprecationMessage", "description",
		"tags", "invoke", "supportedOperations", "exitCodes",
	}
	engineActionInvokeFields = []string{"executable", "args", "inputSchema", "outputSchema", "requireSecurityContext"}
)

func TestActionManifest(t *testing.T) {
	m, _, _ := extrasManager(t, nil, WithAuthor("Test Author"))
	cfg := extrasEchoConfig()
	cfg.Condition = "[equals(1, 1)]"
	cfg.DeprecationMessage = "use Echo2"
	MustRegisterAction(m, MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoWhatIfHandler{}, cfg))

	manifests := m.ActionManifests()
	if len(manifests) != 1 {
		t.Fatalf("got %d action manifests, want 1", len(manifests))
	}
	doc := extrasDoc(t, manifests[0])
	extrasOnlyKeys(t, "action manifest", doc, engineActionManifestFields)

	if doc["$schema"] != ActionManifestSchemaURI {
		t.Errorf("$schema = %v", doc["$schema"])
	}
	if doc["type"] != "Test.Action/Echo" || doc["version"] != "0.1.0" || doc["description"] != "Greets" {
		t.Errorf("identity = %v / %v / %v", doc["type"], doc["version"], doc["description"])
	}
	if doc["author"] != "Test Author" {
		t.Errorf("author = %v, want the manager-wide author", doc["author"])
	}
	if doc["condition"] != "[equals(1, 1)]" || doc["deprecationMessage"] != "use Echo2" {
		t.Errorf("condition/deprecationMessage = %v / %v", doc["condition"], doc["deprecationMessage"])
	}
	// Empty Operations leaves the field out: the engine defaults to set.
	if _, ok := doc["supportedOperations"]; ok {
		t.Errorf("supportedOperations = %v, want it omitted", doc["supportedOperations"])
	}
	if _, ok := doc["exitCodes"].(map[string]any)["2"]; !ok {
		t.Error("exitCodes missing the defaults")
	}

	invoke := doc["invoke"].(map[string]any)
	extrasOnlyKeys(t, "invoke method", invoke, engineActionInvokeFields)
	if invoke["executable"] != "testhost" {
		t.Errorf("invoke.executable = %v", invoke["executable"])
	}
	// No JSON input argument: the engine then writes the input to stdin.
	wantArgs := []any{"action", "--action", "Test.Action/Echo", map[string]any{"whatIfArg": "--what-if"}}
	if !reflect.DeepEqual(invoke["args"], wantArgs) {
		t.Errorf("invoke.args = %v, want %v", invoke["args"], wantArgs)
	}

	input := invoke["inputSchema"].(map[string]any)["embedded"].(map[string]any)
	if input["type"] != "object" {
		t.Errorf("input schema type = %v, want object because name is required", input["type"])
	}
	if !reflect.DeepEqual(input["required"], []any{"name"}) {
		t.Errorf("input schema required = %v", input["required"])
	}
	if input["additionalProperties"] != false {
		t.Errorf("input schema additionalProperties = %v, want false", input["additionalProperties"])
	}
	properties := input["properties"].(map[string]any)
	if properties["name"].(map[string]any)["description"] != "Who to greet." {
		t.Errorf("name property = %v", properties["name"])
	}
	token := properties["token"].(map[string]any)
	if token["writeOnly"] != true || token["anyOf"] == nil {
		t.Errorf("token property = %v, want the secure string schema", token)
	}

	output := invoke["outputSchema"].(map[string]any)["embedded"].(map[string]any)
	if !reflect.DeepEqual(output["required"], []any{"greeting", "mode"}) {
		t.Errorf("output schema required = %v", output["required"])
	}
}

func TestActionManifestWithoutWhatIf(t *testing.T) {
	a := MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, extrasEchoConfig())
	doc := extrasDoc(t, a.Manifest("host"))
	args := doc["invoke"].(map[string]any)["args"]
	if !reflect.DeepEqual(args, []any{"action", "--action", "Test.Action/Echo"}) {
		t.Errorf("invoke.args = %v: a handler without InvokeWhatIf must not advertise whatIfArg", args)
	}
	if _, ok := doc["author"]; ok {
		t.Error("author must be omitted when neither the config nor the manager names one")
	}
}

func TestActionSupportedOperations(t *testing.T) {
	cfg := extrasEchoConfig()
	cfg.Operations = []ActionOperation{ActionOnGet, ActionOnSet, ActionOnTest, ActionOnExport}
	a := MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, cfg)
	doc := extrasDoc(t, a.Manifest("host"))
	if !reflect.DeepEqual(doc["supportedOperations"], []any{"get", "set", "test", "export"}) {
		t.Errorf("supportedOperations = %v", doc["supportedOperations"])
	}
	if got := a.Config().Type; got != "Test.Action/Echo" {
		t.Errorf("Config().Type = %q", got)
	}
}

// extrasNoInputHandler is an action without input and without output.
type extrasNoInputHandler struct{ calls *int }

func (h extrasNoInputHandler) Invoke(context.Context, struct{}) (struct{}, error) {
	*h.calls++
	return struct{}{}, nil
}

func TestActionWithoutInputOrOutput(t *testing.T) {
	calls := 0
	m, out, _ := extrasManager(t, nil)
	cfg := extrasEchoConfig()
	cfg.Type = "Test.Action/Ping"
	MustRegisterAction(m, MustAction[struct{}, struct{}](extrasNoInputHandler{calls: &calls}, cfg))

	invoke := extrasDoc(t, m.ActionManifests()[0])["invoke"].(map[string]any)
	if _, ok := invoke["inputSchema"]; ok {
		t.Error("an action whose input has no properties must not declare an input schema")
	}
	if _, ok := invoke["outputSchema"]; ok {
		t.Error("an action whose output has no properties must not declare an output schema")
	}

	// No input, no output: the engine reads empty stdout as a null result.
	if code := m.Run([]string{"action", "--action", "Test.Action/Ping"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if calls != 1 || out.Len() != 0 {
		t.Errorf("calls = %d, stdout = %q; want one call and no output", calls, out.String())
	}

	// The engine refuses input for an action without an input schema; so
	// does the binary when called directly.
	if code := m.Run([]string{"action", "--action", "Test.Action/Ping", "--input", `{"x":1}`}); code != int(ExitInvalidInput) {
		t.Errorf("exit code with input = %d, want %d", code, ExitInvalidInput)
	}
	if calls != 1 {
		t.Errorf("the handler ran for rejected input")
	}
}

// extrasOptionalInput has optional properties only.
type extrasOptionalInput struct {
	Prefix string `json:"prefix,omitempty"`
}

type extrasOptionalHandler struct{}

func (extrasOptionalHandler) Invoke(_ context.Context, in extrasOptionalInput) (extrasEchoOutput, error) {
	return extrasEchoOutput{Greeting: "prefix=" + in.Prefix, Mode: "actual"}, nil
}

func TestActionOptionalInputAcceptsMissingProperties(t *testing.T) {
	cfg := extrasEchoConfig()
	cfg.Type = "Test.Action/Optional"

	// The engine validates a missing properties block as null, so an input
	// without required properties must accept null as well as an object.
	a := MustAction[extrasOptionalInput, extrasEchoOutput](extrasOptionalHandler{}, cfg)
	input := extrasDoc(t, a.Manifest("host"))["invoke"].(map[string]any)["inputSchema"].(map[string]any)["embedded"].(map[string]any)
	if !reflect.DeepEqual(input["type"], []any{"object", "null"}) {
		t.Errorf("input schema type = %v, want [object null]", input["type"])
	}

	// The Overrides hook has the last word.
	cfg.InputSchemaOptions.Overrides = func(schema map[string]any) { schema["type"] = "object" }
	a = MustAction[extrasOptionalInput, extrasEchoOutput](extrasOptionalHandler{}, cfg)
	input = extrasDoc(t, a.Manifest("host"))["invoke"].(map[string]any)["inputSchema"].(map[string]any)["embedded"].(map[string]any)
	if input["type"] != "object" {
		t.Errorf("input schema type = %v, want the override", input["type"])
	}

	// Without input the handler gets the zero value.
	m, out, _ := extrasManager(t, nil)
	cfg.InputSchemaOptions = SchemaOptions{}
	MustRegisterAction(m, MustAction[extrasOptionalInput, extrasEchoOutput](extrasOptionalHandler{}, cfg))
	if code := m.Run([]string{"action", "--action", "Test.Action/Optional"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if got := strings.TrimSpace(out.String()); got != `{"greeting":"prefix=","mode":"actual"}` {
		t.Errorf("output = %s", got)
	}
}

func TestNewActionValidation(t *testing.T) {
	valid := extrasEchoConfig()
	tests := []struct {
		name    string
		mutate  func(*ActionConfig)
		wantErr string
	}{
		{"bad type", func(c *ActionConfig) { c.Type = "NoSlash" }, "invalid action type"},
		{"bad version", func(c *ActionConfig) { c.Version = "v1" }, "invalid version"},
		{"bad tag", func(c *ActionConfig) { c.Tags = []string{"a-b"} }, "invalid tag"},
		{"unknown operation", func(c *ActionConfig) { c.Operations = []ActionOperation{"delete"} }, "invalid action operation"},
		{"operation twice", func(c *ActionConfig) { c.Operations = []ActionOperation{ActionOnSet, ActionOnSet} }, "listed twice"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := valid
			tt.mutate(&cfg)
			_, err := NewAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, cfg)
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("error = %v, want one containing %q", err, tt.wantErr)
			}
		})
	}

	t.Run("nil handler", func(t *testing.T) {
		if _, err := NewAction[extrasEchoInput, extrasEchoOutput](nil, valid); err == nil {
			t.Error("expected an error")
		}
	})

	t.Run("input must be a struct", func(t *testing.T) {
		_, err := NewAction[string, extrasEchoOutput](extrasStringInputHandler{}, valid)
		if err == nil || !strings.Contains(err.Error(), "input") {
			t.Errorf("error = %v, want one about the input type", err)
		}
	})

	t.Run("output must be a struct", func(t *testing.T) {
		_, err := NewAction[extrasEchoInput, []string](extrasSliceOutputHandler{}, valid)
		if err == nil || !strings.Contains(err.Error(), "output") {
			t.Errorf("error = %v, want one about the output type", err)
		}
	})

	t.Run("must variant panics", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("expected a panic")
			}
		}()
		cfg := valid
		cfg.Version = "nope"
		MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, cfg)
	})
}

type extrasStringInputHandler struct{}

func (extrasStringInputHandler) Invoke(context.Context, string) (extrasEchoOutput, error) {
	return extrasEchoOutput{}, nil
}

type extrasSliceOutputHandler struct{}

func (extrasSliceOutputHandler) Invoke(context.Context, extrasEchoInput) ([]string, error) {
	return nil, nil
}

func TestRegisterActionValidation(t *testing.T) {
	a := MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, extrasEchoConfig())

	if err := RegisterAction(nil, a); err == nil {
		t.Error("nil manager: expected an error")
	}
	m, _, _ := extrasManager(t, nil)
	if err := RegisterAction[extrasEchoInput, extrasEchoOutput](m, nil); err == nil {
		t.Error("nil action: expected an error")
	}
	if err := RegisterAction(m, &Action[extrasEchoInput, extrasEchoOutput]{}); err == nil {
		t.Error("zero action: expected an error")
	}
	MustRegisterAction(m, a)
	if err := RegisterAction(m, a); err == nil {
		t.Error("duplicate type: expected an error")
	}
	if got := m.ActionTypes(); !reflect.DeepEqual(got, []string{"Test.Action/Echo"}) {
		t.Errorf("ActionTypes() = %v", got)
	}

	// A resource, an extension, and an action share one type namespace.
	MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{}))
	cfg := extrasEchoConfig()
	cfg.Type = "Test/KeyValue"
	if err := RegisterAction(m, MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, cfg)); err == nil {
		t.Error("type used by a resource: expected an error")
	}
}

func TestRunAction(t *testing.T) {
	failing := errors.New("backend unavailable")

	tests := []struct {
		name     string
		handler  Invokable[extrasEchoInput, extrasEchoOutput]
		args     []string
		stdin    string
		rules    []ExitCodeRule
		wantCode ExitCode
		wantOut  string
	}{
		{
			name:    "input flag",
			handler: extrasEchoHandler{},
			args:    []string{"action", "--action", "Test.Action/Echo", "--input", `{"name":"ada"}`},
			wantOut: `{"greeting":"hello ada","mode":"actual"}`,
		},
		{
			name:    "stdin, which is how the engine sends input",
			handler: extrasEchoHandler{},
			args:    []string{"action", "--action", "Test.Action/Echo"},
			stdin:   `{"name":"ada","note":"n"}`,
			wantOut: `{"greeting":"hello ada","mode":"actual"}`,
		},
		{
			name:    "secure string input as the engine's wrapper object",
			handler: extrasEchoHandler{},
			args:    []string{"action", "--action", "Test.Action/Echo"},
			stdin:   `{"name":"ada","token":{"secureString":"t0ken"}}`,
			wantOut: `{"greeting":"hello ada","mode":"actual","has_token":true}`,
		},
		{
			name:    "what-if calls InvokeWhatIf",
			handler: extrasEchoWhatIfHandler{},
			args:    []string{"action", "--action", "Test.Action/Echo", "--what-if", "--input", `{"name":"ada"}`},
			wantOut: `{"greeting":"hello ada","mode":"whatIf"}`,
		},
		{
			name:     "what-if without InvokeWhatIf",
			handler:  extrasEchoHandler{},
			args:     []string{"action", "--action", "Test.Action/Echo", "--what-if", "--input", `{"name":"ada"}`},
			wantCode: ExitError,
		},
		{
			name:     "input that is not JSON",
			handler:  extrasEchoHandler{},
			args:     []string{"action", "--action", "Test.Action/Echo", "--input", `{not json`},
			wantCode: ExitInvalidInput,
		},
		{
			name:     "input of the wrong shape",
			handler:  extrasEchoHandler{},
			args:     []string{"action", "--action", "Test.Action/Echo", "--input", `{"name":5}`},
			wantCode: ExitJSONError,
		},
		{
			name:     "handler error maps through the exit code rules",
			handler:  extrasEchoHandler{err: failing},
			args:     []string{"action", "--action", "Test.Action/Echo", "--input", `{"name":"ada"}`},
			rules:    []ExitCodeRule{RuleForSentinel(failing, ExitCode(21), "Backend unavailable")},
			wantCode: ExitCode(21),
		},
		{
			name:     "handler error without a rule is a resource error",
			handler:  extrasEchoHandler{err: failing},
			args:     []string{"action", "--action", "Test.Action/Echo", "--input", `{"name":"ada"}`},
			wantCode: ExitResourceError,
		},
		{
			name:     "unknown action",
			handler:  extrasEchoHandler{},
			args:     []string{"action", "--action", "No/Such"},
			wantCode: ExitError,
		},
		{
			name:     "missing action selector",
			handler:  extrasEchoHandler{},
			args:     []string{"action"},
			wantCode: ExitError,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			extrasTraces(t)
			var stdin []byte
			if tt.stdin != "" {
				stdin = []byte(tt.stdin)
			}
			m, out, _ := extrasManager(t, stdin)
			cfg := extrasEchoConfig()
			cfg.ExitCodes = tt.rules
			MustRegisterAction(m, MustAction[extrasEchoInput, extrasEchoOutput](tt.handler, cfg))

			if code := m.Run(tt.args); code != int(tt.wantCode) {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if got := strings.TrimSpace(out.String()); got != tt.wantOut {
				t.Errorf("stdout = %s, want %s", got, tt.wantOut)
			}
		})
	}
}

func TestActionExitCodesInManifest(t *testing.T) {
	cfg := extrasEchoConfig()
	cfg.ExitCodes = []ExitCodeRule{{Code: 21, Description: "Backend unavailable", Matches: func(error) bool { return false }}}
	doc := extrasDoc(t, MustAction[extrasEchoInput, extrasEchoOutput](extrasEchoHandler{}, cfg).Manifest("host"))
	if got := doc["exitCodes"].(map[string]any)["21"]; got != "Backend unavailable" {
		t.Errorf("exitCodes[21] = %v", got)
	}
}
