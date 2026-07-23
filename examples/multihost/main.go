// Command multihost demonstrates hosting several DSC resources in one
// binary. The engine selects a resource with --resource, exactly like the
// generated manifests declare.
package main

import (
	"context"
	"os"
	"runtime"

	dsc "github.com/LibreDsc/dsc-go-rdk"
	"github.com/LibreDsc/dsc-go-rdk/examples/internal/kv"
)

// HostInfo is a read-only assertion resource: get and export only.
type HostInfo struct {
	Hostname string `json:"hostname,omitempty" description:"The machine hostname."`
	OS       string `json:"os,omitempty" description:"The operating system." enum:"windows,linux,darwin"`
	Arch     string `json:"arch,omitempty" description:"The processor architecture."`
}

type hostInfoHandler struct{}

func current() HostInfo {
	hostname, _ := os.Hostname()
	return HostInfo{Hostname: hostname, OS: runtime.GOOS, Arch: runtime.GOARCH}
}

func (hostInfoHandler) Get(_ context.Context, _ HostInfo) (HostInfo, error) {
	return current(), nil
}

func (hostInfoHandler) Export(_ context.Context, _ HostInfo) ([]HostInfo, error) {
	return []HostInfo{current()}, nil
}

func main() {
	m := dsc.NewManager("multihost", dsc.WithDescription("Example multi-resource DSC host"))
	dsc.MustRegister(m, kv.Resource())
	dsc.MustRegister(m, dsc.MustResource[HostInfo](hostInfoHandler{}, dsc.ResourceConfig{
		Type:        "LibreDsc.Example/HostInfo",
		Version:     "0.1.0",
		Description: "Reports host information (read-only).",
		Tags:        []string{"example", "host"},
	}))
	m.Main()
}
