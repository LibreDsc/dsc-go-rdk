# kvstore example

A single-resource Microsoft DSC command-based resource: `LibreDsc.Example/KeyValue`
manages keys in a JSON file (`$env:KVSTORE_PATH`, default
`$env:TEMP\dsc-go-rdk-kvstore.json`).

The handler implements `Gettable`, `Settable`, `Deletable`, `WhatIfDeletable`,
and `Exportable` — and deliberately no `Testable`, so you can watch the DSC
engine synthesize the test operation from get. The state type implements
`ExportNamer`, so exported instances are named after their key.

## Try the raw protocol (no dsc required)

The engine sends the instance over stdin; `--input` does the same by hand.

```powershell
go build -o kvstore.exe .

# set prints two JSON lines: after-state, then changed properties
'{"key":"demo","value":"one"}' | .\kvstore.exe set

# get reads piped stdin or --input
'{"key":"demo"}' | .\kvstore.exe get
.\kvstore.exe get --input '{"key":"demo"}'

# export prints one JSON object per line, each with its _name
.\kvstore.exe export

# delete --what-if prints what delete would do and removes nothing
.\kvstore.exe delete --what-if --input '{"key":"demo"}'

# delete prints nothing; afterwards get reports the canonical _exist:false
.\kvstore.exe delete --input '{"key":"demo"}'
.\kvstore.exe get --input '{"key":"demo"}'

.\kvstore.exe schema
.\kvstore.exe manifest
```

## Run it under the DSC engine

```powershell
go build -o kvstore.exe .
.\kvstore.exe manifest --out-dir .            # writes libredsc.example.keyvalue.dsc.resource.json
$env:DSC_RESOURCE_PATH = (Get-Location).Path  # let dsc discover the manifest + binary

dsc resource list LibreDsc.Example/KeyValue
dsc resource set    -r LibreDsc.Example/KeyValue --input '{"key":"demo","value":"one"}'
dsc resource get    -r LibreDsc.Example/KeyValue --input '{"key":"demo"}'
dsc resource test   -r LibreDsc.Example/KeyValue --input '{"key":"demo","value":"one"}'
dsc resource export -r LibreDsc.Example/KeyValue
dsc resource delete -r LibreDsc.Example/KeyValue --input '{"key":"demo"}' --what-if
dsc resource delete -r LibreDsc.Example/KeyValue --input '{"key":"demo"}'
```

The export names the instance `demo`. The what-if delete reports the message
the resource returned and leaves the key in place.

`Export` returns every key, and the manifest declares that the engine filters
the result (`"supportsFiltering": false`, DSC 3.3 and later). Filters combine
properties with AND and match strings case-insensitively with `*` wildcards:

```powershell
dsc resource export -r LibreDsc.Example/KeyValue --input '{"key":"d*"}'
```

Set `$env:DSC_TRACE_LEVEL = 'debug'` to see the resource's stderr trace lines
surfaced through the engine.
