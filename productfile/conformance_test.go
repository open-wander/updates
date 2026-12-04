package productfile_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/open-wander/updates/productfile"
)

const schemaPath = "../schema/product-file.schema.json"

// compileSchema registers the local schema under its own $id so the
// compiler never needs a network loader.
func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	var head struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal(raw, &head); err != nil || head.ID == "" {
		t.Fatalf("schema has no $id: %v", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource(head.ID, doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile(head.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// row records what each validator is expected to do with a fixture.
// They agree everywhere except where noted in the row.
type row struct {
	file       string // fixture under testdata; empty when data is generated
	name       string
	data       []byte
	wantSchema bool
	wantGo     bool
	note       string
}

const (
	noteComponents = "Go-only rule: components must belong to the product"
	noteDuplicate  = "JSON Schema cannot see duplicate member names"
)

func fileRow(file string, wantSchema, wantGo bool, note string) row {
	return row{file: file, name: strings.TrimSuffix(file, ".json"), wantSchema: wantSchema, wantGo: wantGo, note: note}
}

func generatedAdvisories(n int) []byte {
	adv := `{"id":"GHSA-4gq7-wp5h-hv75","introduced":"0.1.0","severity":"high","url":"https://github.com/open-wander/wander/security/advisories/GHSA-4gq7-wp5h-hv75"}`
	items := make([]string, n)
	for i := range items {
		items[i] = adv
	}
	return fmt.Appendf(nil, `{"product":"wander","latest":"0.1.5","release_notes_url":"https://github.com/open-wander/wander/releases/tag/wander-v0.1.5","advisories":[%s]}`, strings.Join(items, ","))
}

func conformanceRows() []row {
	return []row{
		fileRow("valid_docs_example.json", true, true, ""),
		fileRow("valid_no_fixed.json", true, true, ""),
		fileRow("valid_empty_advisories.json", true, true, ""),
		fileRow("valid_same_id_twice.json", true, true, ""),
		fileRow("valid_prerelease.json", true, true, ""),
		fileRow("valid_ramble_cli.json", true, true, ""),
		fileRow("valid_version_64_chars.json", true, true, ""),
		fileRow("invalid_version_65_chars.json", false, false, ""),
		fileRow("invalid_v_prefix.json", false, false, ""),
		fileRow("invalid_leading_zeros.json", false, false, ""),
		fileRow("invalid_build_metadata.json", false, false, ""),
		fileRow("invalid_introduced_two_parts.json", false, false, ""),
		fileRow("invalid_non_ghsa_id.json", false, false, ""),
		fileRow("invalid_ghsa_alphabet.json", false, false, ""),
		fileRow("invalid_unknown_field.json", false, false, ""),
		fileRow("invalid_unknown_advisory_field.json", false, false, ""),
		fileRow("invalid_product_case.json", false, false, ""),
		fileRow("invalid_unknown_product.json", false, false, ""),
		fileRow("invalid_missing_product.json", false, false, ""),
		fileRow("invalid_missing_advisories.json", false, false, ""),
		fileRow("invalid_url_outside_org.json", false, false, ""),
		fileRow("invalid_url_http.json", false, false, ""),
		fileRow("invalid_url_open_wanderx.json", false, false, ""),
		fileRow("invalid_duplicate_components.json", false, false, ""),
		fileRow("invalid_unknown_component.json", false, false, ""),
		fileRow("invalid_empty_components.json", false, false, ""),
		fileRow("invalid_empty_fixed.json", false, false, ""),
		fileRow("invalid_empty_min_supported.json", false, false, ""),
		fileRow("invalid_null_min_supported.json", false, false, ""),
		fileRow("invalid_null_advisories.json", false, false, ""),
		fileRow("invalid_bad_severity.json", false, false, ""),
		fileRow("invalid_duplicate_key.json", true, false, noteDuplicate),
		fileRow("invalid_wander_component_cli.json", true, false, noteComponents),
		fileRow("invalid_ramble_component_client.json", true, false, noteComponents),
		{name: "advisories_64", data: generatedAdvisories(64), wantSchema: true, wantGo: true},
		{name: "advisories_65", data: generatedAdvisories(65), wantSchema: false, wantGo: false},
	}
}

func TestConformance(t *testing.T) {
	schema := compileSchema(t)

	rows := conformanceRows()
	listed := map[string]bool{}
	for _, r := range rows {
		if r.file != "" {
			listed[r.file] = true
		}
	}
	entries, err := filepath.Glob("testdata/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !listed[filepath.Base(e)] {
			t.Errorf("fixture %s is not in the conformance table", e)
		}
	}
	if len(entries) != len(listed) {
		t.Errorf("table lists %d fixtures but testdata holds %d", len(listed), len(entries))
	}

	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			data := r.data
			if r.file != "" {
				var err error
				data, err = os.ReadFile(filepath.Join("testdata", r.file))
				if err != nil {
					t.Fatal(err)
				}
			}
			if len(data) > productfile.MaxSize {
				t.Fatalf("fixture is %d bytes; it must fit under MaxSize so the size limit is not what rejects it", len(data))
			}

			inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
			if err != nil {
				t.Fatalf("fixture is not decodable JSON: %v", err)
			}
			gotSchema := schema.Validate(inst) == nil
			if gotSchema != r.wantSchema {
				t.Errorf("schema accepts = %v, want %v", gotSchema, r.wantSchema)
			}

			_, perr := productfile.Parse(data)
			if gotGo := perr == nil; gotGo != r.wantGo {
				t.Errorf("Parse accepts = %v, want %v (err: %v)", gotGo, r.wantGo, perr)
			}
			if r.note == "" && r.wantSchema != r.wantGo {
				t.Error("validators disagree without a note")
			}
			if r.note != "" && r.wantSchema == r.wantGo {
				t.Error("note on a row where the validators agree")
			}
		})
	}
}
