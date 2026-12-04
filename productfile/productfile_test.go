package productfile_test

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/open-wander/updates/productfile"
)

const validBase = `{"product":"wander","latest":"0.1.5","release_notes_url":"https://github.com/open-wander/wander/releases/tag/wander-v0.1.5","advisories":[]}`

func TestParseRejects(t *testing.T) {
	tests := []struct {
		name string
		data string
	}{
		{"trailing data", validBase + `{}`},
		{"trailing garbage", validBase + ` x`},
		{"empty input", ``},
		{"not an object", `[]`},
		{"top-level null", `null`},
		{"invalid UTF-8", strings.Replace(validBase, "wander-v0.1.5", "wander-\xff", 1)},
		{"null nested in advisory", strings.Replace(validBase, `"advisories":[]`, `"advisories":[{"id":null}]`, 1)},
		{"oversize", validBase[:len(validBase)-1] + `,"pad":"` + strings.Repeat("x", productfile.MaxSize) + `"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if f, err := productfile.Parse([]byte(tt.data)); err == nil {
				t.Fatalf("Parse accepted input: %+v", f)
			}
		})
	}
}

func TestParseAtSizeLimit(t *testing.T) {
	// Whitespace is legal JSON, so padding reaches exactly MaxSize.
	data := validBase + strings.Repeat(" ", productfile.MaxSize-len(validBase))
	if _, err := productfile.Parse([]byte(data)); err != nil {
		t.Fatalf("input of exactly MaxSize rejected: %v", err)
	}
	if _, err := productfile.Parse([]byte(data + " ")); err == nil {
		t.Fatal("input of MaxSize+1 accepted")
	}
}

func TestParseOptionalFields(t *testing.T) {
	data := `{"product":"ramble","latest":"0.6.2","release_notes_url":"https://github.com/open-wander/ramble/releases/tag/v0.6.2","min_supported":"0.5.0","advisories":[{"id":"GHSA-4gq7-wp5h-hv75","introduced":"0.0.0","severity":"low","url":"https://github.com/open-wander/ramble/security/advisories/GHSA-4gq7-wp5h-hv75"}]}`
	f, err := productfile.Parse([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	if f.MinSupported == nil || *f.MinSupported != "0.5.0" {
		t.Errorf("MinSupported = %v", f.MinSupported)
	}
	if len(f.Advisories) != 1 || f.Advisories[0].Fixed != nil || f.Advisories[0].Components != nil {
		t.Errorf("advisory optional fields not absent: %+v", f.Advisories)
	}
}

func TestParseEmptyAdvisoriesIsNotNil(t *testing.T) {
	f, err := productfile.Parse([]byte(validBase))
	if err != nil {
		t.Fatal(err)
	}
	if f.Advisories == nil {
		t.Fatal("advisories: [] decoded to nil, which would read as missing")
	}
}

func ptr(s string) *string { return &s }

func goodAdvisory() productfile.Advisory {
	return productfile.Advisory{
		ID:         "GHSA-4gq7-wp5h-hv75",
		Introduced: "0.1.0",
		Severity:   "high",
		URL:        "https://github.com/open-wander/wander/security/advisories/GHSA-4gq7-wp5h-hv75",
	}
}

func TestValidateAdvisory(t *testing.T) {
	tests := []struct {
		name    string
		product string
		mutate  func(*productfile.Advisory)
		wantErr bool
	}{
		{"valid", "wander", func(*productfile.Advisory) {}, false},
		{"fixed set", "wander", func(a *productfile.Advisory) { a.Fixed = ptr("0.1.4") }, false},
		{"fixed empty", "wander", func(a *productfile.Advisory) { a.Fixed = ptr("") }, true},
		{"fixed v-prefixed", "wander", func(a *productfile.Advisory) { a.Fixed = ptr("v0.1.4") }, true},
		{"id wrong prefix", "wander", func(a *productfile.Advisory) { a.ID = "CVE-2024-0001" }, true},
		{"id uppercase", "wander", func(a *productfile.Advisory) { a.ID = "GHSA-4GQ7-WP5H-HV75" }, true},
		{"id trailing newline", "wander", func(a *productfile.Advisory) { a.ID += "\n" }, true},
		{"introduced empty", "wander", func(a *productfile.Advisory) { a.Introduced = "" }, true},
		{"severity unknown", "wander", func(a *productfile.Advisory) { a.Severity = "urgent" }, true},
		{"severity empty", "wander", func(a *productfile.Advisory) { a.Severity = "" }, true},
		{"url empty", "wander", func(a *productfile.Advisory) { a.URL = "" }, true},
		{"url too long", "wander", func(a *productfile.Advisory) { a.URL = "https://github.com/open-wander/" + strings.Repeat("a", 512) }, true},
		{"url at limit", "wander", func(a *productfile.Advisory) {
			a.URL = "https://github.com/open-wander/" + strings.Repeat("a", 512-len("https://github.com/open-wander/"))
		}, false},
		{"components nil", "wander", func(a *productfile.Advisory) { a.Components = nil }, false},
		{"components empty", "wander", func(a *productfile.Advisory) { a.Components = []string{} }, true},
		{"components both", "wander", func(a *productfile.Advisory) { a.Components = []string{"server", "client"} }, false},
		{"components duplicate", "wander", func(a *productfile.Advisory) { a.Components = []string{"server", "server"} }, true},
		{"components unknown", "wander", func(a *productfile.Advisory) { a.Components = []string{"agent"} }, true},
		{"wander cli", "wander", func(a *productfile.Advisory) { a.Components = []string{"cli"} }, true},
		{"ramble client", "ramble", func(a *productfile.Advisory) { a.Components = []string{"client"} }, true},
		{"ramble cli", "ramble", func(a *productfile.Advisory) { a.Components = []string{"cli", "server"} }, false},
		{"unknown product", "nectvia", func(a *productfile.Advisory) { a.Components = []string{"server"} }, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := goodAdvisory()
			tt.mutate(&a)
			err := productfile.ValidateAdvisory(tt.product, a)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestVersionRules(t *testing.T) {
	tests := []struct {
		v    string
		want bool
	}{
		{"0.0.0", true},
		{"10.20.30", true},
		{"1.0.0-rc.1", true},
		{"1.0.0-0A-b.c-d", true},
		{"1.0.0-" + strings.Repeat("a", 58), true},
		{"1.0.0-" + strings.Repeat("a", 59), false},
		{"v1.0.0", false},
		{"01.0.0", false},
		{"1.00.0", false},
		{"1.0", false},
		{"1.0.0+meta", false},
		{"1.0.0-", false},
		{"1.0.0-rc..1", false},
		{"1.0.0\n", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.v, func(t *testing.T) {
			f := &productfile.File{
				Product:         "wander",
				Latest:          tt.v,
				ReleaseNotesURL: "https://github.com/open-wander/wander/releases/tag/wander-v0.1.5",
				Advisories:      []productfile.Advisory{},
			}
			if got := f.Validate() == nil; got != tt.want {
				t.Errorf("Validate accepts %q = %v, want %v", tt.v, got, tt.want)
			}
		})
	}
}

func TestValidateFile(t *testing.T) {
	good := func() *productfile.File {
		return &productfile.File{
			Product:         "ramble",
			Latest:          "0.6.2",
			ReleaseNotesURL: "https://github.com/open-wander/ramble/releases/tag/v0.6.2",
			Advisories:      []productfile.Advisory{},
		}
	}
	tests := []struct {
		name    string
		mutate  func(*productfile.File)
		wantErr bool
	}{
		{"valid", func(*productfile.File) {}, false},
		{"unknown product", func(f *productfile.File) { f.Product = "other" }, true},
		{"empty product", func(f *productfile.File) { f.Product = "" }, true},
		{"nil advisories", func(f *productfile.File) { f.Advisories = nil }, true},
		{"min_supported valid", func(f *productfile.File) { f.MinSupported = ptr("0.5.0") }, false},
		{"min_supported empty", func(f *productfile.File) { f.MinSupported = ptr("") }, true},
		{"min_supported invalid", func(f *productfile.File) { f.MinSupported = ptr("v0.5.0") }, true},
		{"notes url http", func(f *productfile.File) { f.ReleaseNotesURL = "http://github.com/open-wander/ramble" }, true},
		{"notes url empty", func(f *productfile.File) { f.ReleaseNotesURL = "" }, true},
		{"64 advisories", func(f *productfile.File) { f.Advisories = repeatAdvisory(64) }, false},
		{"65 advisories", func(f *productfile.File) { f.Advisories = repeatAdvisory(65) }, true},
		{"bad advisory", func(f *productfile.File) {
			f.Advisories = []productfile.Advisory{{ID: "x"}}
		}, true},
		{"advisory component for other product", func(f *productfile.File) {
			a := goodAdvisory()
			a.URL = "https://github.com/open-wander/ramble/security/advisories/GHSA-4gq7-wp5h-hv75"
			a.Components = []string{"client"}
			f.Advisories = []productfile.Advisory{a}
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := good()
			tt.mutate(f)
			if err := f.Validate(); (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func repeatAdvisory(n int) []productfile.Advisory {
	out := make([]productfile.Advisory, n)
	for i := range out {
		out[i] = goodAdvisory()
	}
	return out
}

func TestErrorsDoNotEchoInput(t *testing.T) {
	const secret = "SECRET-TOKEN-VALUE"
	f := &productfile.File{
		Product:         "wander",
		Latest:          secret,
		ReleaseNotesURL: "https://github.com/open-wander/wander",
		Advisories:      []productfile.Advisory{},
	}
	err := f.Validate()
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("error echoes untrusted value: %v", err)
	}
	if !strings.Contains(err.Error(), "latest") {
		t.Errorf("error does not name the field: %v", err)
	}

	a := goodAdvisory()
	a.ID = secret
	err = productfile.ValidateAdvisory("wander", a)
	if err == nil || strings.Contains(err.Error(), secret) {
		t.Errorf("advisory error missing or echoes value: %v", err)
	}
}

func TestAdvisoryErrorIncludesIndex(t *testing.T) {
	f := &productfile.File{
		Product:         "wander",
		Latest:          "0.1.5",
		ReleaseNotesURL: "https://github.com/open-wander/wander",
		Advisories:      []productfile.Advisory{goodAdvisory(), {ID: "bad"}},
	}
	err := f.Validate()
	if err == nil || !strings.Contains(err.Error(), "advisories[1]") {
		t.Fatalf("error should name advisories[1]: %v", err)
	}
	if errors.Unwrap(err) == nil {
		t.Error("error should wrap the advisory error")
	}
}

func TestComponentsData(t *testing.T) {
	want := map[string][]string{"wander": {"client", "server"}, "ramble": {"cli", "server"}}
	for product, comps := range want {
		got := slices.Sorted(slices.Values(productfile.Components[product]))
		if !slices.Equal(got, comps) {
			t.Errorf("Components[%s] = %v, want %v", product, got, comps)
		}
	}
	if len(productfile.Components) != len(want) {
		t.Errorf("unexpected products: %v", productfile.Components)
	}
	if got := productfile.Products(); !slices.Equal(got, []string{"ramble", "wander"}) {
		t.Errorf("Products() = %v", got)
	}
}
