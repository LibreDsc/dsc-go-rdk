// Package dsc is a library for authoring Microsoft DSC command-based
// resources in Go.
//
// A DSC resource is an executable that the DSC engine (dsc.exe) invokes with
// a JSON instance on stdin or via a --input argument, and that replies with
// JSON on stdout. This package handles all of that protocol plumbing —
// subcommand dispatch, input parsing, output framing, exit codes, stderr
// tracing, JSON Schema generation, and resource manifest generation — so
// that authors only implement typed operations over their own state struct.
//
// A minimal resource:
//
//	type KeyValue struct {
//	    dsc.ExistProperty
//	    Key   string `json:"key" description:"The key name."`
//	    Value string `json:"value,omitempty" description:"The stored value."`
//	}
//
//	type Handler struct{}
//
//	func (Handler) Get(ctx context.Context, in KeyValue) (KeyValue, error) { ... }
//	func (Handler) Set(ctx context.Context, desired KeyValue) (KeyValue, error) { ... }
//
//	func main() {
//	    r := dsc.MustResource[KeyValue](Handler{}, dsc.ResourceConfig{
//	        Type:      "MyOrg.Example/KeyValue",
//	        Version:   "0.1.0",
//	        SetReturn: dsc.SetReturnStateAndDiff,
//	    })
//	    r.Main("kvstore")
//	}
//
// The handler declares capabilities by implementing interfaces: [Gettable]
// (required), [Settable], [Testable], [Deletable], [Exportable],
// [WhatIfSettable], [WhatIfDeletable], and the escape hatches
// [SettableWithDiff]. The generated manifest advertises exactly the
// capabilities the handler implements; native what-if support is declared
// with a whatIfArg entry in the set/delete args (requires DSC v3.2 or later,
// which replaced the deprecated dedicated whatIf method).
//
// Multiple resources can also be hosted in a single binary via [NewManager]
// and [Register]; the engine then selects a resource with --resource.
package dsc
