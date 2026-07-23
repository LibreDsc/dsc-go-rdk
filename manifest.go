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
	SchemaURI   string              `json:"$schema"`
	Type        string              `json:"type"`
	Version     string              `json:"version"`
	Description string              `json:"description,omitempty"`
	Tags        []string            `json:"tags,omitempty"`
	Get         *ManifestMethod     `json:"get,omitempty"`
	Set         *ManifestSetMethod  `json:"set,omitempty"`
	WhatIf      *ManifestSetMethod  `json:"whatIf,omitempty"`
	Test        *ManifestTestMethod `json:"test,omitempty"`
	Delete      *ManifestMethod     `json:"delete,omitempty"`
	Export      *ManifestMethod     `json:"export,omitempty"`
	ExitCodes   map[string]string   `json:"exitCodes,omitempty"`
	Schema      *ManifestSchema     `json:"schema,omitempty"`
}

// ManifestMethod describes how the engine invokes one operation.
type ManifestMethod struct {
	Executable string `json:"executable"`
	Args       []Arg  `json:"args,omitempty"`
}

// ManifestSetMethod is ManifestMethod plus the set-specific fields.
type ManifestSetMethod struct {
	Executable        string `json:"executable"`
	Args              []Arg  `json:"args,omitempty"`
	ImplementsPretest bool   `json:"implementsPretest,omitempty"`
	HandlesExist      bool   `json:"handlesExist,omitempty"`
	Return            string `json:"return,omitempty"`
}

// ManifestTestMethod is ManifestMethod plus the test return kind.
type ManifestTestMethod struct {
	Executable string `json:"executable"`
	Args       []Arg  `json:"args,omitempty"`
	Return     string `json:"return,omitempty"`
}

// ManifestSchema carries the embedded instance schema.
type ManifestSchema struct {
	Embedded any `json:"embedded"`
}

// Arg is one entry of a method's args array: either a plain string or a
// tagged object such as {"jsonInputArg": "--input", "mandatory": true}.
type Arg struct {
	str       string
	jsonInput *jsonInputArg
}

type jsonInputArg struct {
	JSONInputArg string `json:"jsonInputArg"`
	Mandatory    bool   `json:"mandatory,omitempty"`
}

// StringArg builds a plain string argument.
func StringArg(s string) Arg { return Arg{str: s} }

// JSONInputArg builds the argument object telling the engine to pass the
// instance JSON as the value of the named flag.
func JSONInputArg(name string, mandatory bool) Arg {
	return Arg{jsonInput: &jsonInputArg{JSONInputArg: name, Mandatory: mandatory}}
}

// MarshalJSON emits the string or the tagged object form.
func (a Arg) MarshalJSON() ([]byte, error) {
	if a.jsonInput != nil {
		return json.Marshal(a.jsonInput)
	}
	return json.Marshal(a.str)
}

// UnmarshalJSON accepts both forms, for round-tripping manifests.
func (a *Arg) UnmarshalJSON(data []byte) error {
	if len(data) > 0 && data[0] == '"' {
		a.jsonInput = nil
		return json.Unmarshal(data, &a.str)
	}
	var obj jsonInputArg
	if err := json.Unmarshal(data, &obj); err != nil {
		return fmt.Errorf("unsupported manifest arg %s: %w", string(data), err)
	}
	a.str = ""
	a.jsonInput = &obj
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
// --resource selector in multi-resource mode, extra flags, and the JSON
// input argument (skipped for withInput=false, e.g. schema).
func methodArgs(op operation, resourceType string, multi bool, withInput bool, mandatory bool, extra ...string) []Arg {
	args := []Arg{StringArg(string(op))}
	if multi {
		args = append(args, StringArg("--resource"), StringArg(resourceType))
	}
	for _, e := range extra {
		args = append(args, StringArg(e))
	}
	if withInput {
		args = append(args, JSONInputArg("--input", mandatory))
	}
	return args
}

// buildManifest produces the resource's manifest for a binary named
// executable. multi selects the multi-resource argument shape (a --resource
// selector in every args array).
func (r *Resource[T]) buildManifest(executable string, multi bool) *Manifest {
	m := &Manifest{
		SchemaURI:   ManifestSchemaURI,
		Type:        r.cfg.Type,
		Version:     r.cfg.Version,
		Description: r.cfg.Description,
		Tags:        r.cfg.Tags,
		ExitCodes:   mergeExitCodes(r.cfg.ExitCodes),
		Schema:      &ManifestSchema{Embedded: r.schema},
		Get: &ManifestMethod{
			Executable: executable,
			Args:       methodArgs(opGet, r.cfg.Type, multi, true, true),
		},
	}

	if r.settable() {
		m.Set = &ManifestSetMethod{
			Executable:        executable,
			Args:              methodArgs(opSet, r.cfg.Type, multi, true, true),
			ImplementsPretest: r.cfg.ImplementsPretest,
			HandlesExist:      r.cfg.HandlesExist,
			Return:            setReturnString(r.cfg.SetReturn),
		}
	}
	if r.whatIf != nil {
		// whatIf reuses the set operation with --what-if; its return field is
		// required by the manifest schema.
		ret := setReturnString(r.cfg.SetReturn)
		if ret == "" {
			ret = "state"
		}
		m.WhatIf = &ManifestSetMethod{
			Executable: executable,
			Args:       methodArgs(opSet, r.cfg.Type, multi, true, true, "--what-if"),
			Return:     ret,
		}
	}
	if r.hasTest() {
		m.Test = &ManifestTestMethod{
			Executable: executable,
			Args:       methodArgs(opTest, r.cfg.Type, multi, true, true),
			Return:     testReturnString(r.cfg.TestReturn),
		}
	}
	if r.deleter != nil {
		m.Delete = &ManifestMethod{
			Executable: executable,
			Args:       methodArgs(opDelete, r.cfg.Type, multi, true, true),
		}
	}
	if r.porter != nil {
		m.Export = &ManifestMethod{
			Executable: executable,
			Args:       methodArgs(opExport, r.cfg.Type, multi, true, false),
		}
	}
	return m
}
