package productfile_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/open-wander/updates/productfile"
)

func TestOptOutEnvKeysMatchComponents(t *testing.T) {
	a := slices.Sorted(maps.Keys(productfile.OptOutEnv))
	b := slices.Sorted(maps.Keys(productfile.Components))
	if !slices.Equal(a, b) {
		t.Fatalf("OptOutEnv keys %v differ from Components keys %v", a, b)
	}
}

const (
	goodAdv = `{"id":"GHSA-4gq7-wp5h-hv75","introduced":"0.1.0","fixed":"0.1.4","severity":"high","components":["server"],"url":"https://github.com/open-wander/wander/security/advisories/GHSA-4gq7-wp5h-hv75"}`
	head    = `{"product":"wander","latest":"0.1.5","release_notes_url":"https://github.com/open-wander/wander/releases/tag/wander-v0.1.5"`
)

func withAdvisories(entries ...string) string {
	return head + `,"advisories":[` + strings.Join(entries, ",") + `]}`
}

func TestParseLenientRefusesFile(t *testing.T) {
	many := make([]string, productfile.MaxAdvisories+1)
	for i := range many {
		many[i] = goodAdv
	}
	tests := []struct{ name, product, data string }{
		{"bad latest", "wander", strings.Replace(withAdvisories(), `"0.1.5"`, `"1.0"`, 1)},
		{"bad release notes url", "wander", strings.Replace(withAdvisories(), "https://github", "http://github", 1)},
		{"unknown product", "wander", strings.Replace(withAdvisories(), `"wander","latest"`, `"other","latest"`, 1)},
		{"product mismatch", "ramble", withAdvisories()},
		{"unknown top-level field", "wander", strings.Replace(withAdvisories(), `{"product"`, `{"x":1,"product"`, 1)},
		{"null min_supported", "wander", head + `,"min_supported":null,"advisories":[]}`},
		{"bad min_supported", "wander", head + `,"min_supported":"x","advisories":[]}`},
		{"missing advisories", "wander", head + `}`},
		{"null advisories", "wander", head + `,"advisories":null}`},
		{"advisories not an array", "wander", head + `,"advisories":{}}`},
		{"too many advisories", "wander", withAdvisories(many...)},
		{"duplicate member inside an advisory", "wander", withAdvisories(strings.Replace(goodAdv, `"id"`, `"severity":"low","id"`, 1))},
		{"oversize", "wander", withAdvisories() + strings.Repeat(" ", productfile.MaxSize)},
		{"not json", "wander", `nope`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if f, err := productfile.ParseLenient(tt.product, []byte(tt.data)); err == nil {
				t.Fatalf("accepted: %+v", f)
			}
		})
	}
}

func TestParseLenientDropsBadEntries(t *testing.T) {
	tests := []struct{ name, bad string }{
		{"bad severity", strings.Replace(goodAdv, `"high"`, `"urgent"`, 1)},
		{"unknown field", strings.Replace(goodAdv, `"severity"`, `"sev"`, 1)},
		{"null fixed", strings.Replace(goodAdv, `"fixed":"0.1.4"`, `"fixed":null`, 1)},
		{"wrong component", strings.Replace(goodAdv, `"server"`, `"cli"`, 1)},
		{"bad url", strings.Replace(goodAdv, "https://", "http://", 1)},
		{"not an object", `"x"`},
		{"null entry", `null`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := productfile.ParseLenient("wander", []byte(withAdvisories(goodAdv, tt.bad, goodAdv)))
			if err != nil {
				t.Fatal(err)
			}
			if len(f.Advisories) != 2 {
				t.Fatalf("kept %d advisories, want 2", len(f.Advisories))
			}
		})
	}
}

func TestParseLenientAllBadGivesEmptyNonNil(t *testing.T) {
	f, err := productfile.ParseLenient("wander", []byte(withAdvisories(`{}`)))
	if err != nil {
		t.Fatal(err)
	}
	if f.Advisories == nil || len(f.Advisories) != 0 {
		t.Fatalf("Advisories = %#v", f.Advisories)
	}
}

func TestParseLenientOptionalFields(t *testing.T) {
	f, err := productfile.ParseLenient("wander", []byte(head+`,"min_supported":"0.1.0","advisories":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if f.MinSupported == nil || *f.MinSupported != "0.1.0" {
		t.Fatalf("MinSupported = %v", f.MinSupported)
	}
}
