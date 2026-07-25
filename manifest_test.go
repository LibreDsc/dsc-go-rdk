package dsc

import (
	"encoding/json"
	"regexp"
	"strings"
	"testing"
)

var exitCodeKeyRegex = regexp.MustCompile(`^-?[0-9]+$`)

func manifestJSON(t *testing.T, m *Manifest) map[string]any {
	t.Helper()
	data, err := json.Marshal(m)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	return doc
}

func TestManifestFullCapabilitiesSingleMode(t *testing.T) {
	h := whatIfHandler{newKVHandler(nil)}
	r := kvResource(t, h, ResourceConfig{
		Description: "KV test resource",
		Tags:        []string{"test", "kv"},
		SetReturn:   SetReturnStateAndDiff,
		Type:        "Test.Area/KeyValue",
	})
	doc := manifestJSON(t, r.Manifest("kvstore"))

	if doc["$schema"] != ManifestSchemaURI {
		t.Errorf("$schema = %v", doc["$schema"])
	}
	if doc["type"] != "Test.Area/KeyValue" || doc["version"] != "0.1.0" {
		t.Errorf("identity = %v / %v", doc["type"], doc["version"])
	}

	get := doc["get"].(map[string]any)
	if get["executable"] != "kvstore" {
		t.Errorf("get.executable = %v", get["executable"])
	}
	args := get["args"].([]any)
	if args[0] != "get" {
		t.Errorf("args[0] = %v", args[0])
	}
	last := args[len(args)-1].(map[string]any)
	if last["jsonInputArg"] != "--input" || last["mandatory"] != true {
		t.Errorf("jsonInputArg = %v", last)
	}
	for _, a := range args {
		if s, ok := a.(string); ok && s == "--resource" {
			t.Error("single mode must not include --resource")
		}
	}

	set := doc["set"].(map[string]any)
	if set["return"] != "stateAndDiff" {
		t.Errorf("set.return = %v", set["return"])
	}
	// Native what-if is advertised through a whatIfArg entry in the set
	// args, not the deprecated dedicated whatIf method.
	foundWhatIfArg := false
	for _, a := range set["args"].([]any) {
		if obj, ok := a.(map[string]any); ok && obj["whatIfArg"] == "--what-if" {
			foundWhatIfArg = true
		}
	}
	if !foundWhatIfArg {
		t.Error("set args missing whatIfArg entry")
	}
	if _, ok := doc["whatIf"]; ok {
		t.Error("deprecated whatIf method must not be emitted")
	}

	// no Testable and no SynthesizeTest: test must be absent
	if _, ok := doc["test"]; ok {
		t.Error("test must be omitted so the engine synthesizes it")
	}
	if _, ok := doc["delete"]; !ok {
		t.Error("delete missing")
	}
	export := doc["export"].(map[string]any)
	expLast := export["args"].([]any)[len(export["args"].([]any))-1].(map[string]any)
	if _, hasMandatory := expLast["mandatory"]; hasMandatory {
		t.Errorf("export jsonInputArg must be non-mandatory: %v", expLast)
	}

	// structural invariants: one jsonInputArg everywhere, plus the whatIfArg
	// on set for this WhatIfSettable handler
	for method, want := range map[string]int{"get": 1, "set": 2, "delete": 1, "export": 1} {
		spec := doc[method].(map[string]any)
		count := 0
		for _, a := range spec["args"].([]any) {
			if _, ok := a.(map[string]any); ok {
				count++
			}
		}
		if count != want {
			t.Errorf("%s has %d object args, want %d", method, count, want)
		}
	}
	for key := range doc["exitCodes"].(map[string]any) {
		if !exitCodeKeyRegex.MatchString(key) {
			t.Errorf("bad exitCodes key %q", key)
		}
	}
	schema := doc["schema"].(map[string]any)
	embedded := schema["embedded"].(map[string]any)
	if embedded["type"] != "object" {
		t.Errorf("embedded schema type = %v", embedded["type"])
	}
}

func TestManifestGetOnlyCapabilities(t *testing.T) {
	r := kvResource(t, getOnly{newKVHandler(nil)}, ResourceConfig{})
	doc := manifestJSON(t, r.Manifest("kvstore"))
	for _, absent := range []string{"set", "whatIf", "test", "delete", "export"} {
		if _, ok := doc[absent]; ok {
			t.Errorf("%s present for a get-only handler", absent)
		}
	}
	if _, ok := doc["get"]; !ok {
		t.Error("get missing")
	}
}

func TestManifestMultiModeArgs(t *testing.T) {
	m := NewManager("multihost")
	MustRegister(m, kvResource(t, newKVHandler(nil), ResourceConfig{}))
	manifests := m.Manifests()
	if len(manifests) != 1 {
		t.Fatalf("manifests = %d", len(manifests))
	}
	doc := manifestJSON(t, manifests[0])
	args := doc["get"].(map[string]any)["args"].([]any)
	joined := make([]string, 0, len(args))
	for _, a := range args {
		if s, ok := a.(string); ok {
			joined = append(joined, s)
		}
	}
	if strings.Join(joined, " ") != "get --resource Test/KeyValue" {
		t.Errorf("multi args = %v", joined)
	}
}

func TestManifestSynthesizedTestAdvertised(t *testing.T) {
	r := kvResource(t, newKVHandler(nil), ResourceConfig{SynthesizeTest: true})
	doc := manifestJSON(t, r.Manifest("kvstore"))
	test, ok := doc["test"].(map[string]any)
	if !ok {
		t.Fatal("test method missing despite SynthesizeTest")
	}
	if test["return"] != "state" {
		t.Errorf("test.return = %v", test["return"])
	}
}

func TestManifestWhatIfDeletableAdvertisesDeleteArg(t *testing.T) {
	h := whatIfDeleteHandler{whatIfHandler{newKVHandler(nil)}}
	r := kvResource(t, h, ResourceConfig{SetReturn: SetReturnState})
	doc := manifestJSON(t, r.Manifest("kvstore"))
	del := doc["delete"].(map[string]any)
	found := false
	for _, a := range del["args"].([]any) {
		if obj, ok := a.(map[string]any); ok && obj["whatIfArg"] == "--what-if" {
			found = true
		}
	}
	if !found {
		t.Error("delete args missing whatIfArg entry")
	}
}

func TestManifestFileName(t *testing.T) {
	if got := ManifestFileName("MyOrg.Example/KeyValue"); got != "myorg.example.keyvalue.dsc.resource.json" {
		t.Errorf("ManifestFileName = %q", got)
	}
}

func TestArgRoundTrip(t *testing.T) {
	original := []Arg{StringArg("get"), JSONInputArg("--input", true), WhatIfArg("--what-if")}
	data, err := json.Marshal(original)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `["get",{"jsonInputArg":"--input","mandatory":true},{"whatIfArg":"--what-if"}]` {
		t.Errorf("marshal = %s", data)
	}
	var back []Arg
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	round, err := json.Marshal(back)
	if err != nil {
		t.Fatal(err)
	}
	if string(round) != string(data) {
		t.Errorf("round trip = %s, want %s", round, data)
	}
}
