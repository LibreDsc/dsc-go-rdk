package dsc

import (
	"encoding/json"
	"fmt"
)

// ManifestSchemaURI is the bundled DSC v3 resource manifest schema every
// generated manifest declares.
const ManifestSchemaURI = "https://aka.ms/dsc/schemas/v3/bundled/resource/manifest.json"

// Manifest is the *.dsc.resource.json document that makes a resource
// discoverable by the DSC engine.
type Manifest struct {
	SchemaURI          string             `json:"$schema"`
	Type               string             `json:"type"`
	Version            string             `json:"version"`
	Kind               string             `json:"kind,omitempty"`
	Description        string             `json:"description,omitempty"`
	Author             string             `json:"author,omitempty"`
	Tags               []string           `json:"tags,omitempty"`
	Condition          string             `json:"condition,omitempty"`
	DeprecationMessage string             `json:"deprecationMessage,omitempty"`
	Get                *ManifestMethod    `json:"get,omitempty"`
	Set                *ManifestSetMethod `json:"set,omitempty"`
	// WhatIf is the deprecated dedicated what-if method. The engine warns
	// when it is used; generated manifests advertise what-if support through
	// a [WhatIfArg] in the set (and delete) args instead. The field remains
	// so hand-written manifests still round-trip.
	WhatIf    *ManifestSetMethod    `json:"whatIf,omitempty"`
	Test      *ManifestTestMethod   `json:"test,omitempty"`
	Delete    *ManifestDeleteMethod `json:"delete,omitempty"`
	Export    *ManifestExportMethod `json:"export,omitempty"`
	ExitCodes map[string]string     `json:"exitCodes,omitempty"`
	Schema    *ManifestSchema       `json:"schema,omitempty"`
	Metadata  map[string]any        `json:"metadata,omitempty"`
}

// ManifestKindExporter is the manifest kind of an exporter resource.
const ManifestKindExporter = "exporter"

// InputStdin is the manifest input kind generated manifests use: the engine
// writes the instance JSON to the command's stdin. Unlike a JSON input
// argument, it keeps secrets out of the process command line and has no
// length limit.
const InputStdin = "stdin"

// ManifestMethod describes how the engine invokes one operation.
type ManifestMethod struct {
	Executable string `json:"executable"`
	Args       []Arg  `json:"args,omitempty"`
	Input      string `json:"input,omitempty"`
}

// ManifestSetMethod is ManifestMethod plus the set-specific fields.
type ManifestSetMethod struct {
	Executable        string `json:"executable"`
	Args              []Arg  `json:"args,omitempty"`
	Input             string `json:"input,omitempty"`
	ImplementsPretest bool   `json:"implementsPretest,omitempty"`
	HandlesExist      bool   `json:"handlesExist,omitempty"`
	Return            string `json:"return,omitempty"`
	// WhatIfReturn overrides Return when the engine runs set in what-if mode
	// (manifest key "whatIfReturns"). Generated manifests leave it empty:
	// what-if output has the same shape as regular set output, and the engine
	// falls back to Return.
	WhatIfReturn string `json:"whatIfReturns,omitempty"`
}

// ManifestTestMethod is ManifestMethod plus the test return kind.
type ManifestTestMethod struct {
	Executable string `json:"executable"`
	Args       []Arg  `json:"args,omitempty"`
	Input      string `json:"input,omitempty"`
	Return     string `json:"return,omitempty"`
}

// ManifestDeleteMethod is ManifestMethod plus the delete-specific fields.
type ManifestDeleteMethod struct {
	Executable string `json:"executable"`
	Args       []Arg  `json:"args,omitempty"`
	Input      string `json:"input,omitempty"`
}

// ManifestExportMethod is ManifestMethod plus the export filtering
// declaration (DSC 3.3+). SupportsFiltering and Schema are mutually
// exclusive.
type ManifestExportMethod struct {
	Executable        string          `json:"executable"`
	Args              []Arg           `json:"args,omitempty"`
	Input             string          `json:"input,omitempty"`
	SupportsFiltering *bool           `json:"supportsFiltering,omitempty"`
	Schema            *ManifestSchema `json:"schema,omitempty"`
}

// ManifestSchema carries the embedded instance schema.
type ManifestSchema struct {
	Embedded any `json:"embedded"`
}

// Arg is one entry of a method's args array: either a plain string or a
// tagged object such as {"jsonInputArg": "--input", "mandatory": true} or
// {"whatIfArg": "--what-if"}.
type Arg struct {
	str       string
	jsonInput *jsonInputArg
	whatIf    *whatIfArg
}

type jsonInputArg struct {
	JSONInputArg string `json:"jsonInputArg"`
	Mandatory    bool   `json:"mandatory,omitempty"`
}

type whatIfArg struct {
	WhatIfArg string `json:"whatIfArg"`
}

// StringArg builds a plain string argument.
func StringArg(s string) Arg { return Arg{str: s} }

// JSONInputArg builds the argument object telling the engine to pass the
// instance JSON as the value of the named flag.
func JSONInputArg(name string, mandatory bool) Arg {
	return Arg{jsonInput: &jsonInputArg{JSONInputArg: name, Mandatory: mandatory}}
}

// WhatIfArg builds the argument object telling the engine the operation
// natively supports what-if mode: the engine appends the named flag when it
// invokes the operation under `dsc config set --what-if`.
func WhatIfArg(name string) Arg {
	return Arg{whatIf: &whatIfArg{WhatIfArg: name}}
}

// MarshalJSON emits the string or the tagged object form.
func (a Arg) MarshalJSON() ([]byte, error) {
	switch {
	case a.jsonInput != nil:
		return json.Marshal(a.jsonInput)
	case a.whatIf != nil:
		return json.Marshal(a.whatIf)
	default:
		return json.Marshal(a.str)
	}
}

// UnmarshalJSON accepts all forms, for round-tripping manifests.
func (a *Arg) UnmarshalJSON(data []byte) error {
	*a = Arg{}
	if len(data) > 0 && data[0] == '"' {
		return json.Unmarshal(data, &a.str)
	}
	var probe struct {
		JSONInputArg *string `json:"jsonInputArg"`
		Mandatory    bool    `json:"mandatory"`
		WhatIfArg    *string `json:"whatIfArg"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return fmt.Errorf("unsupported manifest arg %s: %w", string(data), err)
	}
	switch {
	case probe.JSONInputArg != nil:
		a.jsonInput = &jsonInputArg{JSONInputArg: *probe.JSONInputArg, Mandatory: probe.Mandatory}
	case probe.WhatIfArg != nil:
		a.whatIf = &whatIfArg{WhatIfArg: *probe.WhatIfArg}
	default:
		return fmt.Errorf("unsupported manifest arg %s", string(data))
	}
	return nil
}

func setReturnString(k SetReturnKind) string {
	switch k {
	case SetReturnState:
		return "state"
	case SetReturnStateAndDiff:
		return "stateAndDiff"
	default:
		return ""
	}
}

func testReturnString(k TestReturnKind) string {
	if k == TestReturnStateAndDiff {
		return "stateAndDiff"
	}
	return "state"
}

// methodArgs builds the args array for one operation: the subcommand, the
// --resource selector in multi-resource mode, and extra flags. The instance
// JSON is not an argument: it arrives on stdin (see [InputStdin]).
func methodArgs(op operation, resourceType string, multi bool, extra ...string) []Arg {
	args := []Arg{StringArg(string(op))}
	if multi {
		args = append(args, StringArg("--resource"), StringArg(resourceType))
	}
	for _, e := range extra {
		args = append(args, StringArg(e))
	}
	return args
}

// buildManifest produces the resource's manifest for a binary named
// executable. multi selects the multi-resource argument shape (a --resource
// selector in every args array).
func (r *Resource[T]) buildManifest(executable string, multi bool, _ ManifestOptions) *Manifest {
	m := &Manifest{
		SchemaURI:          ManifestSchemaURI,
		Type:               r.cfg.Type,
		Version:            r.cfg.Version,
		Description:        r.cfg.Description,
		Author:             r.cfg.Author,
		Tags:               r.cfg.Tags,
		Condition:          r.cfg.Condition,
		DeprecationMessage: r.cfg.DeprecationMessage,
		ExitCodes:          mergeExitCodes(r.cfg.ExitCodes),
		Schema:             &ManifestSchema{Embedded: r.schema},
		Metadata:           r.cfg.Metadata,
		Get: &ManifestMethod{
			Executable: executable,
			Args:       methodArgs(opGet, r.cfg.Type, multi),
			Input:      InputStdin,
		},
	}
	if r.settable() {
		setArgs := methodArgs(opSet, r.cfg.Type, multi)
		if r.whatIf != nil {
			// The whatIfArg entry both advertises native what-if capability
			// and names the flag the engine appends in what-if mode. It
			// replaces the deprecated dedicated whatIf method.
			setArgs = append(setArgs, WhatIfArg("--what-if"))
		}
		m.Set = &ManifestSetMethod{
			Executable:        executable,
			Args:              setArgs,
			Input:             InputStdin,
			ImplementsPretest: r.cfg.ImplementsPretest,
			HandlesExist:      r.cfg.HandlesExist,
			Return:            setReturnString(r.cfg.SetReturn),
		}
	}
	if r.hasTest() {
		m.Test = &ManifestTestMethod{
			Executable: executable,
			Args:       methodArgs(opTest, r.cfg.Type, multi),
			Input:      InputStdin,
			Return:     testReturnString(r.cfg.TestReturn),
		}
	}
	if r.deleter != nil {
		deleteArgs := methodArgs(opDelete, r.cfg.Type, multi)
		if r.whatIfDel != nil {
			deleteArgs = append(deleteArgs, WhatIfArg("--what-if"))
		}
		m.Delete = &ManifestDeleteMethod{
			Executable: executable,
			Args:       deleteArgs,
			Input:      InputStdin,
		}
	}
	if r.porter != nil {
		export := &ManifestExportMethod{
			Executable: executable,
			Args:       methodArgs(opExport, r.cfg.Type, multi),
			Input:      InputStdin,
		}
		switch {
		case r.cfg.ExportSchema != nil:
			export.Schema = &ManifestSchema{Embedded: r.cfg.ExportSchema}
		case r.cfg.ExportFilter == ExportFilterEngine:
			no := false
			export.SupportsFiltering = &no
		case r.cfg.ExportFilter == ExportFilterNative:
			yes := true
			export.SupportsFiltering = &yes
		}
		m.Export = export
	}
	return m
}
