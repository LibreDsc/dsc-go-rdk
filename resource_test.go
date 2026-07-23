package dsc

import (
	"os"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return data
}

func TestNewResourceValidation(t *testing.T) {
	valid := ResourceConfig{Type: "Test/KeyValue", Version: "1.0.0"}
	handler := newKVHandler(nil)

	cases := []struct {
		name    string
		mutate  func(cfg *ResourceConfig)
		wantErr string
	}{
		{"bad type", func(c *ResourceConfig) { c.Type = "no-slash" }, "invalid resource type"},
		{"too many segments", func(c *ResourceConfig) { c.Type = "a.b.c.d/Name" }, "invalid resource type"},
		{"bad version", func(c *ResourceConfig) { c.Version = "1.0" }, "invalid version"},
		{"bad tag", func(c *ResourceConfig) { c.Tags = []string{"has space"} }, "invalid tag"},
		{"synthesize with tester", func(c *ResourceConfig) { c.SynthesizeTest = true }, ""},
	}
	for _, tc := range cases[:4] {
		t.Run(tc.name, func(t *testing.T) {
			cfg := valid
			tc.mutate(&cfg)
			_, err := NewResource[kvState](handler, cfg)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestNewResourceSetReturnRequiresSettable(t *testing.T) {
	cfg := ResourceConfig{Type: "Test/X", Version: "1.0.0", SetReturn: SetReturnState}
	if _, err := NewResource[kvState](getOnly{newKVHandler(nil)}, cfg); err == nil {
		t.Fatal("expected SetReturn-without-Settable error")
	}
}

func TestNewResourceSynthesizeConflictsWithTester(t *testing.T) {
	cfg := ResourceConfig{Type: "Test/X", Version: "1.0.0", SynthesizeTest: true}
	if _, err := NewResource[kvState](testerHandler{newKVHandler(nil)}, cfg); err == nil {
		t.Fatal("expected SynthesizeTest conflict error")
	}
}

func TestNewResourceWhatIfRequiresSetReturn(t *testing.T) {
	cfg := ResourceConfig{Type: "Test/X", Version: "1.0.0"}
	if _, err := NewResource[kvState](whatIfHandler{newKVHandler(nil)}, cfg); err == nil {
		t.Fatal("expected WhatIfSettable-without-SetReturn error")
	}
}

func TestNewResourceSchemaOverrideExclusive(t *testing.T) {
	cfg := ResourceConfig{
		Type: "Test/X", Version: "1.0.0",
		Schema:        map[string]any{"type": "object"},
		SchemaOptions: SchemaOptions{SchemaDescription: "clash"},
	}
	if _, err := NewResource[kvState](newKVHandler(nil), cfg); err == nil {
		t.Fatal("expected mutual-exclusion error")
	}
}

func TestNotFoundHelper(t *testing.T) {
	state, err := NotFound(kvState{Key: "a"}, "Test/KeyValue", "a")
	if err != nil {
		t.Fatalf("NotFound with ExistProperty errored: %v", err)
	}
	if state.ShouldExist() {
		t.Error("expected _exist=false")
	}

	type plain struct{ Name string }
	_, err = NotFound(plain{"x"}, "Test/Plain", "x")
	if err == nil {
		t.Fatal("expected NotFoundError for plain struct")
	}
}
