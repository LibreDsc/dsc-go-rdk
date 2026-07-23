# dsc-go-rdk

[![CI](https://github.com/LibreDsc/dsc-go-rdk/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/LibreDsc/dsc-go-rdk/actions)
[![Release](https://img.shields.io/github/v/release/LibreDsc/dsc-go-rdk?label=Release)](https://github.com/LibreDsc/dsc-go-rdk/releases)
[![Go Reference](https://pkg.go.dev/badge/github.com/LibreDsc/dsc-go-rdk.svg)](https://pkg.go.dev/github.com/LibreDsc/dsc-go-rdk)
[![License](https://img.shields.io/github/license/LibreDsc/dsc-go-rdk?label=License)](LICENSE)

**Write [Microsoft Desired State Configuration (DSC)](https://github.com/PowerShell/DSC) resources in Go — you implement typed `Get`/`Set`/`Test`, the library speaks the engine's wire protocol.**

**Zero-dependency Go library** for authoring Microsoft DSC command-based resources.

> **Versioning:** [Semantic versioning](https://semver.org/); releases are git tags. See the [latest release](https://github.com/LibreDsc/dsc-go-rdk/releases/latest).
>
> Independent community library — **not** affiliated with Microsoft.

## Install

```bash
go get github.com/LibreDsc/dsc-go-rdk@latest
```

Go 1.26+. No dependencies beyond the Go standard library. A [Microsoft DSC](https://github.com/PowerShell/DSC) engine (`dsc`) is only needed to run your finished resource, not to build or test it.

## Features

You implement typed `Get`/`Set`/`Test`/`Delete`/`Export` operations over your own state struct; the library handles everything the DSC engine expects from a resource executable:

- **Subcommand dispatch** — `get|set|test|delete|export|schema|manifest`
- **Input handling** — from `--input` or piped stdin
- **Stdout framing per operation** — compact JSON, `stateAndDiff` two-line output, export JSON-lines, `_inDesiredState` injection
- **Engine-parseable tracing** — stderr traces in the JSON format the engine parses, gated by `DSC_TRACE_LEVEL`
- **Error → exit code mapping** — advertised in the manifest, extensible with your own rules
- **JSON Schema generation** — derived from your struct tags
- **Manifest generation** — `*.dsc.resource.json` for engine discovery
- **Multi-resource hosting** — one binary serving many resources via `--resource`

## Quick Start

A single-resource binary:

```go
package main

import (
    "context"

    dsc "github.com/LibreDsc/dsc-go-rdk"
)

type KeyValue struct {
    dsc.ExistProperty                                                  // adds the canonical _exist property
    Key   string `json:"key" description:"The key to manage."`         // untagged omitempty ⇒ required
    Value string `json:"value,omitempty" description:"The value."`     // omitempty ⇒ optional
}

type Handler struct{}

func (Handler) Get(_ context.Context, in KeyValue) (KeyValue, error) {
    value, ok := lookup(in.Key)
    if !ok {
        return dsc.NotFound(in, "MyOrg.Example/KeyValue", in.Key) // returns in with _exist:false
    }
    return KeyValue{Key: in.Key, Value: value}, nil
}

func (Handler) Set(_ context.Context, desired KeyValue) (KeyValue, error) {
    store(desired.Key, desired.Value)
    return desired, nil
}

func main() {
    r := dsc.MustResource[KeyValue](Handler{}, dsc.ResourceConfig{
        Type:      "MyOrg.Example/KeyValue",
        Version:   "0.1.0",
        SetReturn: dsc.SetReturnStateAndDiff,
    })
    r.Main("kvstore")
}
```

Build it, generate the manifest, and let DSC discover it:

```powershell
go build -o kvstore.exe .
.\kvstore.exe manifest --out-dir .
$env:DSC_RESOURCE_PATH = (Get-Location).Path
dsc resource get -r MyOrg.Example/KeyValue --input '{"key":"demo"}'
```

## Capabilities

A handler declares capabilities by implementing interfaces. The generated
manifest advertises exactly what the handler implements.

| Interface                | Method                                            | Manifest section           |
|--------------------------|---------------------------------------------------|----------------------------|
| `Gettable[T]` (required) | `Get(ctx, instance) (T, error)`                   | `get`                      |
| `Settable[T]`            | `Set(ctx, desired) (T, error)`                    | `set`                      |
| `SettableWithDiff[T]`    | `SetWithDiff(ctx, desired) (SetResult[T], error)` | `set` (self-computed diff) |
| `WhatIfSettable[T]`      | `SetWhatIf(ctx, desired) (T, error)`              | `whatIf`                   |
| `Testable[T]`            | `Test(ctx, desired) (TestResult[T], error)`       | `test`                     |
| `Deletable[T]`           | `Delete(ctx, instance) error`                     | `delete`                   |
| `Exportable[T]`          | `Export(ctx, filter) ([]T, error)`                | `export`                   |

Notes:

- **No `Testable`?** By default `test` is omitted from the manifest and the
  engine runs its synthetic test (strict property comparison). Set
  `ResourceConfig.SynthesizeTest` to let the library implement and advertise
  test instead (Get + subset comparison of the properties the caller specified).
- **`Set` diffing.** With `SetReturn: SetReturnStateAndDiff` the library
  captures a before state via `Get`, applies `Set`, and diffs the two. An
  absent instance (`_exist:false` before state) counts every property as
  changed. Implement `SettableWithDiff` to control the diff yourself.
- **`TestResult` has no in-desired-state flag** — it is derived:
  the instance is in the desired state exactly when `DifferingProperties` is
  empty.

## State structs and schemas

The instance JSON Schema is generated from your struct:

- exported fields tagged `json:"name"` become properties; without `omitempty`
  (and not a pointer) they are **required**. Override per field with
  `dsc:"required"` or `dsc:"optional"`.
- `description:"..."` and `enum:"a,b,c"` tags annotate properties;
  `SchemaOptions.Descriptions` covers types you cannot tag.
- embed `dsc.ExistProperty` to opt into create/delete semantics — it becomes
  the canonical `_exist` property (default `true`), and `dsc.NotFound` gives
  you the conventional "absent instance" Get return.
- `additionalProperties` is `false` unless
  `SchemaOptions.AllowAdditionalProperties` is set; `SchemaOptions.Overrides`
  post-processes the document; `ResourceConfig.Schema` replaces it entirely.

## Multi-resource binaries

One executable can host many resources, dispatched via `--resource`:

```go
m := dsc.NewManager("myhost", dsc.WithDescription("My resources"))
dsc.MustRegister(m, kvResource)
dsc.MustRegister(m, otherResource)
m.Main()
```

`myhost manifest` prints one manifest per line; `myhost manifest --out-dir d`
writes one `*.dsc.resource.json` per resource. Generated args include
`--resource <type>` so the engine targets the right resource.

Applications with their own CLI (e.g. Cobra) can embed the protocol via
`Manager.RunOperation(ctx, op, resourceType, input, whatIf)` and
`Manager.Manifests()`.

## Errors and exit codes

Return any `error` from a handler; the library maps it to a process exit code:

1. an explicit `dsc.NewExitCodeError(code, err)` always wins;
2. `ResourceConfig.ExitCodes` rules match in declaration order —
   `dsc.RuleForError[*MyErr](10, "My failure")` (errors.As) and
   `dsc.RuleForSentinel(ErrGone, 11, "Gone")` (errors.Is);
3. built-ins: `*dsc.NotFoundError` → 6, JSON decode errors → 3;
4. fallback: 2 (resource error).

The defaults (0–6) plus your rules become the manifest `exitCodes` map.

## Logging

`dsc.Logger` writes JSON lines to stderr in the format the engine ingests
(`{"info":"..."}` etc.) and honors `DSC_TRACE_LEVEL`
(`OFF|ERROR|WARN|INFO|DEBUG|TRACE`, default `WARN`):

```go
dsc.Logger.Debugf("looked up %s", key)
```

## Examples

Runnable examples in [examples/](examples/):

- [examples/kvstore](examples/kvstore) — single-resource binary backed by a
  JSON file, with a full `dsc.exe` walkthrough.
- [examples/multihost](examples/multihost) — one binary hosting two resources.

## Protocol reference

The library implements the Microsoft DSC command-resource contract:

- get: one JSON object on stdout (actual state; `_exist:false` when absent)
- set: nothing (`SetReturnNone`), the after state (`SetReturnState`), or the
  after state plus a changed-property-name array on two lines
  (`SetReturnStateAndDiff`)
- test: the actual state including `_inDesiredState`, plus a differing-property
  array line for `TestReturnStateAndDiff`
- delete: no stdout
- export: one JSON object per instance per line
- stderr: JSON trace lines; exit code 0 on success

Out of scope by design: the `input: env` manifest input method (the JSON input
argument covers all cases and supports nested properties) and adapter/importer
resource kinds.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for setup, workflow, and guidelines.

Quick commands: `go build ./...` | `go vet ./...` | `go test ./...` | `gofmt -s -w .`

## License

[MIT](LICENSE)
