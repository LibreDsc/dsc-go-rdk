// Command kvstore is a single-resource Microsoft DSC command-based resource built
// with github.com/LibreDsc/dsc-go-rdk. See README.md for a walkthrough against
// dsc.exe.
package main

import "github.com/LibreDsc/dsc-go-rdk/examples/internal/kv"

func main() {
	kv.Resource().Main("kvstore")
}
