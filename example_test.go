package dsc_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"

	dsc "github.com/LibreDsc/dsc-go-rdk"
)

// Site is the example state struct: the instance schema is generated from
// its fields and tags.
type Site struct {
	dsc.ExistProperty
	Name string `json:"name" description:"The site name."`
	Port int    `json:"port,omitempty" description:"The listening port."`
}

// ExportName names an exported instance after the site.
func (s Site) ExportName() string { return s.Name }

// SiteHandler implements Gettable, Settable, Deletable, WhatIfDeletable, and
// Exportable over an in-memory store.
type SiteHandler struct{ store map[string]int }

func (h *SiteHandler) Get(_ context.Context, in Site) (Site, error) {
	port, ok := h.store[in.Name]
	if !ok {
		return dsc.NotFound(in, "Example.Web/Site", in.Name)
	}
	return Site{Name: in.Name, Port: port}, nil
}

func (h *SiteHandler) Set(_ context.Context, desired Site) (Site, error) {
	h.store[desired.Name] = desired.Port
	return Site{Name: desired.Name, Port: desired.Port}, nil
}

func (h *SiteHandler) Delete(_ context.Context, in Site) error {
	delete(h.store, in.Name)
	return nil
}

// DeleteWhatIf describes what Delete would do, without doing it.
func (h *SiteHandler) DeleteWhatIf(_ context.Context, in Site) ([]string, error) {
	if _, ok := h.store[in.Name]; !ok {
		return nil, nil // nothing to delete
	}
	return []string{fmt.Sprintf("Would delete site %s", in.Name)}, nil
}

func (h *SiteHandler) Export(_ context.Context, _ Site) ([]Site, error) {
	names := make([]string, 0, len(h.store))
	for name := range h.store {
		names = append(names, name)
	}
	sort.Strings(names)
	sites := make([]Site, 0, len(names))
	for _, name := range names {
		sites = append(sites, Site{Name: name, Port: h.store[name]})
	}
	return sites, nil
}

// ExampleNewResource shows the complete lifecycle of a single-resource
// binary: in main() you would call r.Main("sitectl") instead of r.Run.
func ExampleNewResource() {
	handler := &SiteHandler{store: map[string]int{}}
	r, err := dsc.NewResource[Site](handler, dsc.ResourceConfig{
		Type:        "Example.Web/Site",
		Version:     "1.0.0",
		Description: "Manages example web sites.",
		SetReturn:   dsc.SetReturnStateAndDiff,
	})
	if err != nil {
		fmt.Println("config error:", err)
		return
	}

	// The DSC engine invokes: sitectl set --input '{"name":"blog","port":8080}'
	code := r.Run("sitectl", []string{"set", "--input", `{"name":"blog","port":8080}`})
	fmt.Println("exit code:", code)
	// Output:
	// {"name":"blog","port":8080}
	// ["name","port"]
	// exit code: 0
}

// ExampleResource_Run_get shows the conventional "absent instance" answer:
// Get returns the input with _exist:false instead of failing.
func ExampleResource_Run_get() {
	handler := &SiteHandler{store: map[string]int{}}
	r := dsc.MustResource[Site](handler, dsc.ResourceConfig{
		Type:    "Example.Web/Site",
		Version: "1.0.0",
	})

	r.Run("sitectl", []string{"get", "--input", `{"name":"missing"}`})
	// Output:
	// {"_exist":false,"name":"missing"}
}

// ExampleGenerateSchema shows the JSON Schema generated from struct tags.
func ExampleGenerateSchema() {
	schema, _ := dsc.GenerateSchema[Site](dsc.SchemaOptions{})
	required, _ := json.Marshal(schema["required"])
	fmt.Println("required:", string(required))

	props := schema["properties"].(map[string]any)
	exist, _ := json.Marshal(props["_exist"])
	fmt.Println("_exist:", string(exist))
	// Output:
	// required: ["name"]
	// _exist: {"default":true,"description":"Indicates whether the instance should exist.","type":"boolean"}
}

// ExampleResource_WriteManifest shows generating the *.dsc.resource.json
// file the DSC engine discovers resources by.
func ExampleResource_WriteManifest() {
	handler := &SiteHandler{store: map[string]int{}}
	r := dsc.MustResource[Site](handler, dsc.ResourceConfig{
		Type:    "Example.Web/Site",
		Version: "1.0.0",
	})

	dir, _ := os.MkdirTemp("", "manifest")
	defer os.RemoveAll(dir)
	if err := r.WriteManifest(dir, "sitectl"); err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println(dsc.ManifestFileName("Example.Web/Site"))
	// Output:
	// example.web.site.dsc.resource.json
}

// ExampleNewManager shows hosting several resources in one binary; the
// engine selects one with --resource.
func ExampleNewManager() {
	m := dsc.NewManager("webhost", dsc.WithDescription("Web resources"))
	dsc.MustRegister(m, dsc.MustResource[Site](&SiteHandler{store: map[string]int{}}, dsc.ResourceConfig{
		Type:    "Example.Web/Site",
		Version: "1.0.0",
	}))

	for _, t := range m.ResourceTypes() {
		fmt.Println(t)
	}
	// Output:
	// Example.Web/Site
}

// ExampleWhatIfDeletable shows the answer to `delete --what-if`: the messages
// DeleteWhatIf returned, which the engine reports as the prediction. Nothing
// is deleted.
func ExampleWhatIfDeletable() {
	handler := &SiteHandler{store: map[string]int{"blog": 8080}}
	r := dsc.MustResource[Site](handler, dsc.ResourceConfig{
		Type:    "Example.Web/Site",
		Version: "1.0.0",
	})

	r.Run("sitectl", []string{"delete", "--what-if", "--input", `{"name":"blog"}`})
	fmt.Println("sites left:", len(handler.store))
	// Output:
	// {"_metadata":{"whatIf":["Would delete site blog"]}}
	// sites left: 1
}

// ExampleExportNamer shows export output: one JSON line per instance, each
// carrying the canonical _name property the engine names the instance by.
func ExampleExportNamer() {
	handler := &SiteHandler{store: map[string]int{"blog": 8080, "shop": 8443}}
	r := dsc.MustResource[Site](handler, dsc.ResourceConfig{
		Type:    "Example.Web/Site",
		Version: "1.0.0",
	})

	r.Run("sitectl", []string{"export", "--input", `{}`})
	// Output:
	// {"_name":"blog","name":"blog","port":8080}
	// {"_name":"shop","name":"shop","port":8443}
}

// ExampleSecureString shows a secret property: it accepts a plain string or
// the engine's secure wrapper, prints as a placeholder, and is written in the
// wrapper form, which the engine redacts.
func ExampleSecureString() {
	type Credential struct {
		Name  string           `json:"name"`
		Token dsc.SecureString `json:"token,omitempty"`
	}

	var plain, wrapped Credential
	_ = json.Unmarshal([]byte(`{"name":"api","token":"s3cr3t"}`), &plain)
	_ = json.Unmarshal([]byte(`{"name":"api","token":{"secureString":"s3cr3t"}}`), &wrapped)
	fmt.Println("same secret:", plain.Token.Value() == wrapped.Token.Value())

	fmt.Printf("logged: %v\n", wrapped)

	out, _ := json.Marshal(wrapped)
	fmt.Println("output:", string(out))
	// Output:
	// same secret: true
	// logged: {api <secureValue>}
	// output: {"name":"api","token":{"secureString":"s3cr3t"}}
}

// ExampleGenerateSchema_tags shows the options of the dsc struct tag.
func ExampleGenerateSchema_tags() {
	type Cluster struct {
		Name  string `json:"name"`
		ID    string `json:"id,omitempty" dsc:"readOnly"`
		State string `json:"state,omitempty" enum:"RUNNING,STOPPED" dsc:"readOnly,openEnum"`
	}
	schema, _ := dsc.GenerateSchema[Cluster](dsc.SchemaOptions{})
	props := schema["properties"].(map[string]any)

	id, _ := json.Marshal(props["id"])
	fmt.Println("id:", string(id))
	// An open enum documents the known values and accepts any other string,
	// so a new state reported by the service still validates.
	state, _ := json.Marshal(props["state"])
	fmt.Println("state:", string(state))
	// Output:
	// id: {"readOnly":true,"type":"string"}
	// state: {"anyOf":[{"enum":["RUNNING","STOPPED"]},{"type":"string"}],"readOnly":true,"type":"string"}
}
