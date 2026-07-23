# kvstore example

A single-resource Microsoft DSC command-based resource: `LibreDsc.Example/KeyValue`
manages keys in a JSON file (`$env:KVSTORE_PATH`, default
`$env:TEMP\dsc-go-rdk-kvstore.json`).

The handler implements `Gettable`, `Settable`, `Deletable`, and `Exportable` —
and deliberately no `Testable`, so you can watch the DSC engine synthesize the
test operation from get.

## Try the raw protocol (no dsc required)

```powershell
go build -o kvstore.exe .

# set prints two JSON lines: after-state, then changed properties
.\kvstore.exe set --input '{"key":"demo","value":"one"}'

# get reads --input or piped stdin
'{"key":"demo"}' | .\kvstore.exe get

# export prints one JSON object per line; delete prints nothing
.\kvstore.exe export
.\kvstore.exe delete --input '{"key":"demo"}'

# after delete, get reports the canonical _exist:false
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
dsc resource delete -r LibreDsc.Example/KeyValue --input '{"key":"demo"}'
```

Set `$env:DSC_TRACE_LEVEL = 'debug'` to see the resource's stderr trace lines
surfaced through the engine.
