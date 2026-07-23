package dsc_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	dsc "github.com/LibreDsc/dsc-go-rdk"
)

// Site is the example state struct: the instance schema is generated from
// its fields and tags.
type Site struct {
	dsc.ExistProperty
	Name string `json:"name" description:"The site name."`
	Port int    `json:"port,omitempty" description:"The listening port."`
}

// SiteHandler implements Gettable and Settable over an in-memory store.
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
