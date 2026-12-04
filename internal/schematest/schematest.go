// Package schematest compiles the product file JSON Schema for tests, so
// every package that checks its output against the schema shares one loader.
package schematest

import (
	"bytes"
	"os"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Compile loads the schema at path and registers it under its own $id, so the
// compiler never needs a network loader.
func Compile(t testing.TB, path string) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(path) // #nosec G304 -- test helper; callers pass a fixed repository path
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	obj, ok := doc.(map[string]any)
	if !ok {
		t.Fatal("schema is not a JSON object")
	}
	id, _ := obj["$id"].(string)
	if id == "" {
		t.Fatal("schema has no $id")
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(id, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}
