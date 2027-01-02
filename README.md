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
- **Input handling** — from stdin, which is how the engine sends it, or `--input` when you run the binary by hand
- **Stdout framing per operation** — compact JSON, `stateAndDiff` two-line output, export JSON-lines, `_inDesiredState` injection
- **What-if for set and delete** — native predictions instead of the engine's guess
- **Canonical properties** — `_exist`, `_inDesiredState`, `_name`, and `_metadata` handled the way the engine expects
- **Secret properties** — `dsc.SecureString` accepts the engine's secure values and keeps them out of output and logs
- **Engine-parseable tracing** — stderr traces in the JSON format the engine parses, gated by `DSC_TRACE_LEVEL`
- **Error → exit code mapping** — advertised in the manifest, extensible with your own rules
- **JSON Schema generation** — derived from your struct tags
- **Manifest generation** — `*.dsc.resource.json` per resource or one `*.dsc.manifests.json` list for engine discovery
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

| Interface                | Method                                            | Manifest section              |
|--------------------------|---------------------------------------------------|-------------------------------|
| `Gettable[T]` (required) | `Get(ctx, instance) (T, error)`                   | `get`                         |
| `Settable[T]`            | `Set(ctx, desired) (T, error)`                    | `set`                         |
| `SettableWithDiff[T]`    | `SetWithDiff(ctx, desired) (SetResult[T], error)` | `set` (self-computed diff)    |
| `WhatIfSettable[T]`      | `SetWhatIf(ctx, desired) (T, error)`              | `whatIfArg` in `set.args`     |
| `Testable[T]`            | `Test(ctx, desired) (TestResult[T], error)`       | `test`                        |
| `Deletable[T]`           | `Delete(ctx, instance) error`                     | `delete`                      |
| `WhatIfDeletable[T]`     | `DeleteWhatIf(ctx, instance) ([]string, error)`   | `whatIfArg` in `delete.args`  |
| `Exportable[T]`          | `Export(ctx, filter) ([]T, error)`                | `export`                      |

The state type itself can implement `ExportNamer` (`ExportName() string`) to
name exported instances; see [Export](#export).

Notes:

- **No `Testable`?** By default `test` is omitted from the manifest and the
  engine runs its synthetic test (strict property comparison). Set
  `ResourceConfig.SynthesizeTest` to let the library implement and advertise
  test instead (Get + subset comparison of the properties the caller specified).
  Existence is settled first: when `_exist` disagrees between the desired and
  the actual state, only `_exist` is reported, and an instance that is absent
  and should be absent is in the desired state.
- **`Set` diffing.** With `SetReturn: SetReturnStateAndDiff` the library
  captures a before state via `Get`, applies `Set`, and diffs the two. An
  absent instance (`_exist:false` before state) counts every property as
  changed. Implement `SettableWithDiff` to control the diff yourself.
- **`TestResult` has no in-desired-state flag** — it is derived:
  the instance is in the desired state exactly when `DifferingProperties` is
  empty.
- **A custom `Test` should return its own diff.** With the default
  `TestReturn` the engine recomputes `differingProperties` from the states and
  can contradict your result. Set `TestReturn: TestReturnStateAndDiff` so the
  list you return is the one the user sees. Report existence yourself:
  `CompareStates` skips `_exist` like every canonical property.

### What-if

- **Set.** Implement `WhatIfSettable` and return the state `Set` would
  produce, without changing anything. Without it, `dsc config set --what-if`
  falls back to the engine's synthetic prediction from the test result, and
  `dsc resource set --what-if` fails.
- **Delete.** Implement `WhatIfDeletable` and return messages that describe
  what `Delete` would do, for example `Would delete key "demo"`. Return none
  when the instance is already absent. The messages are the prediction: for a
  native what-if delete the engine shows them (as `_metadata.whatIf`) and
  compares no states, so a resource that returns none looks like it would
  change nothing. Without `WhatIfDeletable` the engine predicts a delete from
  the test result.

## State structs and schemas

The instance JSON Schema is generated from your struct:

- exported fields tagged `json:"name"` become properties; without `omitempty`
  (and not a pointer) they are **required**.
- `description:"..."` and `enum:"a,b,c"` tags annotate properties;
  `SchemaOptions.Descriptions` covers types you cannot tag. On a list, the
  enum applies to the items.
- the `dsc` tag takes a comma-separated list of options, for example
  `dsc:"optional,readOnly"`:

  | Option      | Effect                                                                                   |
  |-------------|------------------------------------------------------------------------------------------|
  | `required`  | The property is required, whatever the `json` tag says.                                  |
  | `optional`  | The property is not required.                                                            |
  | `readOnly`  | Emits `readOnly`: the resource reports the property but never accepts it.                |
  | `writeOnly` | Emits `writeOnly`: the resource accepts the property but never returns it.               |
  | `openEnum`  | The `enum` tag lists the known values without rejecting others (see below).              |

  An unknown option, or a contradictory pair such as `readOnly,writeOnly`, is
  a configuration error from `NewResource`.
- embed `dsc.ExistProperty` to opt into create/delete semantics — it becomes
  the canonical `_exist` property (default `true`), and `dsc.NotFound` gives
  you the conventional "absent instance" Get return.
- `additionalProperties` is `false` unless
  `SchemaOptions.AllowAdditionalProperties` is set; `SchemaOptions.Overrides`
  post-processes the document; `ResourceConfig.Schema` replaces it entirely.

**Use `openEnum` for values that come from a system.** The engine validates
every state a resource returns against the schema. A closed `enum` on such a
value makes `get` fail, and a whole `export` with it, the day the system
returns a value the list does not know. With `openEnum` the schema still
documents the known values for editors but accepts any value of the
property's type:

```go
State string `json:"state,omitempty" enum:"RUNNING,STOPPED" dsc:"readOnly,openEnum"`
```

Keep a closed `enum` for values only the user provides.

**Reserve `writeOnly` for secrets** (see [Secrets](#secrets)). The engine
skips a write-only property when it tests an instance and masks its value in
diagnostics. The engine's source after 3.4.0-preview.6 goes further: it treats
input that carries a write-only property as sensitive as a whole and replaces
the resource's own trace and error messages for that call with a generic
notice, leaving the description of the exit code as the only detail. That is
the right trade for a token and a poor one for an ordinary flag.

### Canonical properties

The engine gives properties that start with an underscore a fixed meaning.
The library handles them so your handler does not have to:

| Property          | Handling                                                                                                                                                                                                    |
|-------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `_exist`          | Embed `dsc.ExistProperty`.                                                                                                                                                                                  |
| `_inDesiredState` | Added to test output, and declared in the schema of every resource with a test operation: the engine validates test output against the schema.                                                               |
| `_name`           | Added to export output when the state type implements `ExportNamer`, and declared in its schema.                                                                                                            |
| `_metadata`       | Passed through: when the input carries it, `get`, `test`, and `set` return the same value. The engine sends the `metadata` of a configuration instance this way and otherwise reports a permanent difference. |

The engine only sends `_metadata` to a resource whose schema accepts it, which
in practice means one that allows additional properties. A state type that
declares its own `_metadata` keeps the keys it sets.

## Secrets

Declare a property that carries a secret as `dsc.SecureString`:

```go
type Credential struct {
    dsc.ExistProperty
    Name  string           `json:"name"`
    Token dsc.SecureString `json:"token,omitempty" description:"Access token."`
}
```

- **Input** can be a plain string or the engine's secure value,
  `{"secureString": "..."}`. That is what a configuration passes for a
  `secureString` parameter or the `secret()` function, and a plain `string`
  property rejects it.
- **The schema** accepts both forms and marks the property `writeOnly`.
- **Output** uses the secure form, which the engine shows as `<secureValue>`.
  A state you return from `Get` should leave the property empty anyway.
- **Logging** a `SecureString` with the `fmt` verbs prints a placeholder. Read
  the secret deliberately with `Value()`.

The engine cannot test a write-only property: it is never part of the actual
state, so a changed secret goes unnoticed and `Set` is not called. Either
implement `Testable` and compare the secret yourself without returning it, as
the [secret example](examples/internal/secret) does, or set
`ResourceConfig.ImplementsPretest` so that `Set` runs on every
`dsc config set`.

The library compares the same way. `CompareStates` skips a desired property
that holds a secure value, and the test that `SynthesizeTest` provides also
skips every property the schema marks `writeOnly`.

## Export

`Export` returns every instance. Two optional pieces make the result more
useful:

- **Names.** Implement `ExportName() string` on the state type and the
  exported instances are named after it instead of `KeyValue-0`, `KeyValue-1`.
  Repeated names get a numeric suffix, and a name the engine would read as an
  expression (one starting with `[`) is escaped.

  ```go
  func (k KeyValue) ExportName() string { return k.Key }
  ```

- **Filtering.** `ResourceConfig.ExportFilter` declares who applies the input
  a user passes to `dsc resource export --input` or writes as the properties
  of an instance for `dsc config export`:

  | Value                 | Manifest                   | Behavior                                                                                                                                   |
  |-----------------------|----------------------------|--------------------------------------------------------------------------------------------------------------------------------------------|
  | `ExportFilterDefault` | nothing                    | The engine validates the input against the instance schema, required properties included, and passes it to `Export`.                       |
  | `ExportFilterEngine`  | `supportsFiltering: false` | `Export` returns everything and the engine filters: properties combine with AND, strings match case-insensitively with `*` wildcards.      |
  | `ExportFilterNative`  | `supportsFiltering: true`  | `Export` receives the input and applies it.                                                                                                |

  Choose `ExportFilterEngine` when `Export` ignores its filter argument;
  otherwise a filter is silently dropped. When `Export` takes a filter that is
  not a valid instance, describe it with `ResourceConfig.ExportSchema`.
  Engine-side filtering needs DSC 3.3; older engines pass the input through.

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
`dsc.WithAuthor("My Org")` sets the author of every manifest that does not
name its own.

Applications with their own CLI (e.g. Cobra) can embed the protocol via
`Manager.RunOperation(ctx, op, resourceType, input, whatIf)` and
`Manager.Manifests()`.

## Beyond resources

A `Manager` can host three more kinds next to its resources. Each gets its own
manifest from `manifest --out-dir`, or lands in the same manifest list with
`--list-name`. Resources, extensions, and actions share one type namespace: a
type name can be registered once.

| Kind             | Register with                 | Manifest file                 | Needs DSC      |
|------------------|-------------------------------|-------------------------------|----------------|
| Secret extension | `RegisterSecretExtension`     | `<type>.dsc.extension.json`   | 3.2 or later   |
| Action           | `NewAction`, `RegisterAction` | `<type>.dsc.action.json`      | 3.4 or later   |
| Exporter         | `RegisterExporter`            | `<type>.dsc.resource.json`    | 3.1 or later   |

An engine that predates a kind does not load its manifest, so shipping all of
them is safe.

### Secret extensions

A secret extension answers the `secret('name'[, 'vault'])` configuration
function. Implement one method:

```go
type vault struct{ /* client */ }

func (v vault) GetSecret(ctx context.Context, name, vault string) (string, bool, error) {
    value, err := v.lookup(ctx, vault, name)
    if errors.Is(err, errNoSuchSecret) {
        return "", false, nil // not found: the engine asks the next extension
    }
    return value, err == nil, err
}

dsc.MustRegisterSecretExtension(m, dsc.ExtensionConfig{
    Type:        "MyOrg.Vault/Secrets",
    Version:     "0.1.0",
    Description: "Retrieves secrets from MyOrg Vault.",
}, vault{})
```

`vault` is empty when the configuration did not name one. `dsc.SecretProviderFunc`
adapts a plain function. A configuration then reads:

```yaml
properties:
  token: "[secret('api-token', 'prod')]"
```

The engine hands the value to the resource as a secure string, so declare the
receiving property as `dsc.SecureString`.

Notes:

- **One line only.** The engine reads the secret as a single line of text. A
  value that contains a line break cannot be transported; the library fails
  with a clear error instead of returning a truncated secret. Trim a trailing
  newline in your provider if your store adds one.
- **JSON objects become secure objects.** When the text of a secret is a JSON
  object, DSC 3.4 passes it on as a `secureObject`, which a
  `dsc.SecureString` property rejects.
- **Not found is not an error.** Return `found=false`; an error makes the
  engine log a warning and continue with the other secret extensions.
- **The value never reaches the logs.** The library writes it to stdout only.
- **No author field.** The extension manifest schema has none, so
  `ExtensionConfig.Author` (or `WithAuthor`) is recorded as `metadata.author`.

### Actions

An action is an imperative step in a configuration — restart a service, rotate
a key — as opposed to a resource that converges on a desired state. The input
and the result are structs; their fields become the action's input and output
schemas, with the same struct tags as a resource state.

```go
type RestartInput struct {
    Service string `json:"service" description:"The service to restart."`
}

type RestartOutput struct {
    Service   string `json:"service"`
    Restarted bool   `json:"restarted"`
}

type restart struct{}

func (restart) Invoke(ctx context.Context, in RestartInput) (RestartOutput, error) {
    return RestartOutput{Service: in.Service, Restarted: true}, doRestart(ctx, in.Service)
}

// Optional: without InvokeWhatIf the engine refuses the action in what-if mode.
func (restart) InvokeWhatIf(_ context.Context, in RestartInput) (RestartOutput, error) {
    return RestartOutput{Service: in.Service, Restarted: true}, nil
}

dsc.MustRegisterAction(m, dsc.MustAction[RestartInput, RestartOutput](restart{}, dsc.ActionConfig{
    Type:        "MyOrg.Services.Action/Restart",
    Version:     "0.1.0",
    Description: "Restarts a service.",
}))
```

In a configuration an action is an instance like any other, and later
instances can read its result with `reference()`:

```yaml
resources:
- name: restart web
  type: MyOrg.Services.Action/Restart
  properties:
    service: web
```

Notes:

- **Input arrives on stdin**, so it never shows on the process command line
  and has no length limit.
- **`struct{}` means none.** An input type without properties declares an
  action without input; an output type without properties one that reports
  nothing.
- **Optional-only input may be left out.** When no input property is required,
  the generated schema also accepts a missing `properties` block.
- **Operations.** By default the engine runs an action during `dsc config set`
  only, and it fails `dsc config get`, `test`, and `export` for a document
  that contains an action which does not list that operation. List more in
  `ActionConfig.Operations` only when running the action there is safe: the
  engine invokes it the same way for every listed operation.
- **The result is validated.** The engine checks the output against the output
  schema, so return exactly what the output struct declares.

### Exporters

An exporter is a resource of kind `exporter` whose export returns complete
instances of the other resources on the manager. One command then exports
everything the binary manages:

```go
dsc.MustRegisterExporter(m, dsc.ExporterConfig{
    Type:        "MyOrg.Storage/Everything",
    Version:     "0.1.0",
    Description: "Exports every MyOrg.Storage resource.",
    Exclude:     []string{"MyOrg.Storage/Credential"}, // skipped unless asked for by name
})
```

```powershell
dsc resource export -r MyOrg.Storage/Everything
dsc resource export -r MyOrg.Storage/Everything --input '{"types":["MyOrg.Storage/Bucket*"]}'
```

Notes:

- **Coverage.** Every resource on the manager that implements `Exportable`, in
  registration order, whether it was registered before or after the exporter.
- **`types` input.** Limits the export to matching types; names compare
  case-insensitively and may use `*`. A type named without a wildcard is
  exported even when `Exclude` lists it. A name that matches nothing is an
  error.
- **Instance names.** The name comes from `ExportNamer` when the state type
  implements it, otherwise it is `<Type>-<index>`, unique per type.
- **Failures.** When the export of one resource fails, the exporter logs a
  warning and continues with the others — unless `types` named that resource
  explicitly, in which case the export fails.
- **Ready to apply.** Strings that a configuration document would read as an
  expression (`[...]`) are escaped, so the exported document can be used as it
  is.
- **Export only.** An exporter has no get, set, test, or delete.

<!-- Examples section -->

- [examples/extras](examples/extras) — one binary with two resources, a secret
  extension, two actions (one with what-if), and an exporter.

<!-- Protocol reference section -->

- secret (extension): `<exe> secret --extension <type> --name <name> [--vault <vault>]`
  prints the value as one line, or nothing when the secret does not exist
- action: `<exe> action --action <type> [--what-if]` reads the input from stdin
  and prints the result as one JSON object, or nothing
- export (exporter): one `{"type","name","properties"}` object per line

## Manifests and engine versions

Generated manifests tell the engine to send the instance over stdin
(`"input": "stdin"`). Command-line arguments are visible to other processes
and end up in process-creation audit logs, which is no place for a secret,
and on Windows a command line cannot exceed 32,767 characters. The binary
still accepts `--input` for manual use.

`ResourceConfig` also carries `Author`, `DeprecationMessage` (the engine warns
whenever the resource is used), `Condition` (an expression; the engine skips
the resource when it is false), and free-form `Metadata`.

The default manifests work with DSC 3.2 and later. Some features need more:

| Feature                                   | How to enable                          | Minimum DSC |
|-------------------------------------------|----------------------------------------|-------------|
| What-if for set and delete                | `WhatIfSettable`, `WhatIfDeletable`    | 3.2         |
| `DeprecationMessage`, `Condition`         | `ResourceConfig`                       | 3.2         |
| One manifest list file                    | `manifest --out-dir d --list-name n`   | 3.2         |
| Engine-side export filtering              | `ExportFilterEngine`, `ExportSchema`   | 3.3         |
| Write-only properties skipped in tests    | `SecureString`, `dsc:"writeOnly"`      | 3.3         |
| Actions                                   | `RegisterAction`                       | 3.4         |

`manifest --out-dir d --list-name myhost` writes a single
`myhost.dsc.manifests.json` holding every manifest of the binary, instead of
one file each.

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
  JSON file, with a full `dsc.exe` walkthrough. Shows what-if for delete,
  named exports, and engine-side export filtering.
- [examples/multihost](examples/multihost) — one binary hosting three
  resources: the key-value store, a secret with a `SecureString` value and its
  own `Test`, and a read-only host resource with an open enum.

## Protocol reference

The library implements the Microsoft DSC command-resource contract:

- input: the instance as one JSON object on stdin (or `--input`)
- get: one JSON object on stdout (actual state; `_exist:false` when absent)
- set: nothing (`SetReturnNone`), the after state (`SetReturnState`), or the
  after state plus a changed-property-name array on two lines
  (`SetReturnStateAndDiff`); with `--what-if`, the same for the predicted state
- test: the actual state including `_inDesiredState`, plus a differing-property
  array line for `TestReturnStateAndDiff`
- delete: no stdout; with `--what-if`, `{"_metadata":{"whatIf":[...]}}`, or
  `{}` when nothing would change
- export: one JSON object per instance per line, with `_name` when the state
  type names its instances
- stderr: JSON trace lines; exit code 0 on success

Out of scope by design: the `input: env` manifest input method (stdin covers
all cases and supports nested properties) and adapter/importer resource kinds.

## Upgrading from v0.2.0

- **`WhatIfDeletable.DeleteWhatIf` returns `([]string, error)`** instead of
  `error`. Return the messages that describe the delete, or `nil, nil` when
  there is nothing to delete.
- **Manifests use stdin.** Every operation declares `"input": "stdin"` and no
  longer has a `jsonInputArg` entry. Regenerate the manifests you ship. The
  binary reads both, so old and new manifests work with a new binary.
- **`Manifest.Delete` and `Manifest.Export` have their own types**,
  `*ManifestDeleteMethod` and `*ManifestExportMethod`. Code that builds or
  inspects `Manifest` values needs the new names; field access is unchanged.
- **`manifest` without `--out-dir`** also prints the manifests of registered
  extensions and actions, one JSON line each, after the resource manifests.
- **The `dsc` tag is validated.** A value other than the documented options is
  now an error instead of being ignored.
- **Resources with a test operation declare `_inDesiredState`** in their
  generated schema. Before, a resource with `Testable` or `SynthesizeTest` and
  the default closed schema had its test output rejected by the engine.

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md) for setup, workflow, and guidelines.

Quick commands: `go build ./...` | `go vet ./...` | `go test ./...` | `gofmt -s -w .`

## License

[MIT](LICENSE)
