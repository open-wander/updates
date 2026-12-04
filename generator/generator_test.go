package generator

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/open-wander/updates/internal/schematest"
	"github.com/open-wander/updates/productfile"
)

const schemaPath = "../schema/product-file.schema.json"

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func fixtureReleases(t *testing.T, name string) []Release {
	t.Helper()
	r, err := DecodeReleases(readFixture(t, name))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// fixtureAdvisory decodes a single-object advisory fixture, as GitHub returns
// it for one advisory, into a one-element slice.
func fixtureAdvisory(t *testing.T, name string) RepoAdvisory {
	t.Helper()
	var a RepoAdvisory
	if err := json.Unmarshal(readFixture(t, name), &a); err != nil {
		t.Fatal(err)
	}
	return a
}

// roundTrip marshals the file and checks it against the strict Go parser and
// the JSON Schema.
func roundTrip(t *testing.T, f *productfile.File) []byte {
	t.Helper()
	data, err := Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(data, []byte("}\n")) {
		t.Error("output must end with a newline")
	}
	if _, err := productfile.Parse(data); err != nil {
		t.Errorf("productfile.Parse: %v", err)
	}
	inst, err := jsonschemaUnmarshal(data)
	if err != nil {
		t.Fatal(err)
	}
	if err := schematest.Compile(t, schemaPath).Validate(inst); err != nil {
		t.Errorf("schema: %v", err)
	}
	return data
}

func ids(f *productfile.File) []string {
	var out []string
	for _, a := range f.Advisories {
		out = append(out, a.ID)
	}
	return out
}

func TestBuildRambleFixtures(t *testing.T) {
	advs := []RepoAdvisory{
		fixtureAdvisory(t, "GHSA-2wcj-fvx5-m238.json"),
		fixtureAdvisory(t, "GHSA-pq9v-vf2c-25hw.json"),
	}
	f, err := Build("ramble", fixtureReleases(t, "ramble-releases.json"), advs)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, f)
	if f.Latest != "0.6.2" {
		t.Errorf("latest = %q", f.Latest)
	}
	if f.ReleaseNotesURL != "https://github.com/open-wander/ramble/releases/tag/v0.6.2" {
		t.Errorf("release_notes_url = %q", f.ReleaseNotesURL)
	}
	if f.MinSupported != nil {
		t.Error("min_supported must stay unset")
	}
	if len(f.Advisories) != 1 {
		t.Fatalf("advisories = %v", ids(f))
	}
	a := f.Advisories[0]
	if a.ID != "GHSA-pq9v-vf2c-25hw" || a.Introduced != "0.0.0" || a.Fixed == nil || *a.Fixed != "0.6.1" ||
		a.Severity != "high" || !slices.Equal(a.Components, []string{"server"}) ||
		a.URL != "https://github.com/open-wander/ramble/security/advisories/GHSA-pq9v-vf2c-25hw" {
		t.Errorf("advisory = %+v", a)
	}
}

func TestBuildWanderFixtures(t *testing.T) {
	advs, err := DecodeAdvisories(readFixture(t, "wander-advisories.json"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := Build("wander", fixtureReleases(t, "wander-releases.json"), advs)
	if err != nil {
		t.Fatal(err)
	}
	roundTrip(t, f)
	if f.Latest != "0.1.5" {
		t.Errorf("latest = %q", f.Latest)
	}
	// 4qgx precedes 28f6 by one second, so this order proves time ordering
	// rather than ID ordering.
	want := []string{"GHSA-4gq7-wp5h-hv75", "GHSA-4qgx-ffcx-fjgr", "GHSA-28f6-56rw-9g28", "GHSA-5pv7-663p-fvqj"}
	if !slices.Equal(ids(f), want) {
		t.Errorf("order = %v, want %v", ids(f), want)
	}
	for _, a := range f.Advisories {
		if a.Components != nil {
			t.Errorf("%s: components = %v, want none", a.ID, a.Components)
		}
	}
}

func TestDecodeIgnoresUnknownAndNull(t *testing.T) {
	advs, err := DecodeAdvisories([]byte(`[{"ghsa_id":"GHSA-2222-3333-4444","extra":{"x":1},"description":null,"severity":null,"published_at":null,"vulnerabilities":null}]`))
	if err != nil || len(advs) != 1 || advs[0].Description != "" || advs[0].Vulnerabilities != nil {
		t.Errorf("advs = %+v, err = %v", advs, err)
	}
	rels, err := DecodeReleases([]byte(`[{"tag_name":"v1.0.0","extra":1,"published_at":null}]`))
	if err != nil || len(rels) != 1 || rels[0].TagName != "v1.0.0" {
		t.Errorf("rels = %+v, err = %v", rels, err)
	}
	if _, err := DecodeReleases([]byte(`{`)); err == nil {
		t.Error("invalid JSON must fail")
	}
}

const (
	rambleRepo = "https://github.com/open-wander/ramble/"
	goodID     = "GHSA-2222-3333-4444"
)

func rel(tag string) Release {
	return Release{TagName: tag, HTMLURL: rambleRepo + "releases/tag/" + tag}
}

func advID(id string) string {
	return "GHSA-" + id
}

// adv builds a valid published Ramble advisory for table cases to adjust.
func adv(id, published string) RepoAdvisory {
	return RepoAdvisory{
		GHSAID:      id,
		HTMLURL:     rambleRepo + "security/advisories/" + id,
		State:       "published",
		Severity:    "high",
		PublishedAt: published,
		Vulnerabilities: []Vulnerability{{
			Package:                Package{Ecosystem: "go", Name: "github.com/open-wander/ramble"},
			VulnerableVersionRange: "<= 0.6.0",
			PatchedVersions:        "0.6.1",
		}},
	}
}

func TestBuildLatest(t *testing.T) {
	draft := rel("v9.0.0")
	draft.Draft = true
	pre := rel("v9.1.0")
	pre.Prerelease = true
	tests := []struct {
		name string
		rels []Release
		want string // empty means an error
	}{
		{"highest by precedence", []Release{rel("v1.9.0"), rel("v1.10.0"), rel("v1.2.0")}, "1.10.0"},
		{"draft skipped", []Release{rel("v1.0.0"), draft}, "1.0.0"},
		{"prerelease flag skipped", []Release{rel("v1.0.0"), pre}, "1.0.0"},
		{"foreign prefix skipped", []Release{rel("v1.0.0"), rel("wander-v2.0.0")}, "1.0.0"},
		{"non-semver skipped", []Release{rel("v1.0.0"), rel("v2.0"), rel("vnext"), rel("v01.0.0"), rel("v2.0.0+build")}, "1.0.0"},
		{"unflagged prerelease tag may win", []Release{rel("v1.0.0-rc.1"), rel("v0.9.0")}, "1.0.0-rc.1"},
		{"release beats its prerelease tag", []Release{rel("v1.0.0-rc.1"), rel("v1.0.0")}, "1.0.0"},
		{"no releases", nil, ""},
		{"only drafts", []Release{draft}, ""},
		{"only foreign", []Release{rel("wander-v1.0.0")}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Build("ramble", tt.rels, nil)
			if tt.want == "" {
				if err == nil || f != nil {
					t.Fatalf("want fatal error, got %v, %v", f, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if f.Latest != tt.want {
				t.Errorf("latest = %q, want %q", f.Latest, tt.want)
			}
			if f.Advisories == nil {
				t.Error("advisories must be a non-nil slice")
			}
			if !strings.HasSuffix(f.ReleaseNotesURL, "/releases/tag/v"+tt.want) {
				t.Errorf("release_notes_url = %q", f.ReleaseNotesURL)
			}
		})
	}
}

func TestBuildReleaseURL(t *testing.T) {
	bad := rel("v1.0.0")
	bad.HTMLURL = "https://github.com/open-wander/wander/releases/tag/v1.0.0"
	empty := rel("v1.0.0")
	empty.HTMLURL = ""
	for name, r := range map[string]Release{"other repo": bad, "empty": empty} {
		if f, err := Build("ramble", []Release{r}, nil); err == nil || f != nil {
			t.Errorf("%s: want fatal error", name)
		}
	}
}

func TestBuildUnknownProduct(t *testing.T) {
	if f, err := Build("nope", nil, nil); err == nil || f != nil {
		t.Error("unknown product must fail")
	}
}

func TestBuildAdvisories(t *testing.T) {
	multi := adv(goodID, "2026-01-01T00:00:00Z")
	multi.Vulnerabilities = append(multi.Vulnerabilities, Vulnerability{
		Package:                Package{Name: "github.com/open-wander/ramble"},
		VulnerableVersionRange: ">= 0.7.0, < 0.7.5",
		PatchedVersions:        "0.7.5",
	})
	other := adv(goodID, "2026-01-01T00:00:00Z")
	other.Vulnerabilities = append([]Vulnerability{{
		Package:                Package{Name: "github.com/open-wander/wander"},
		VulnerableVersionRange: "bogus",
	}}, other.Vulnerabilities...)

	with := func(a RepoAdvisory, f func(*RepoAdvisory)) RepoAdvisory {
		a.Vulnerabilities = slices.Clone(a.Vulnerabilities)
		f(&a)
		return a
	}
	withDesc := func(d string) RepoAdvisory {
		return with(adv(goodID, "2026-01-01T00:00:00Z"), func(a *RepoAdvisory) { a.Description = d })
	}
	withRange := func(r, patched string) RepoAdvisory {
		return with(adv(goodID, "2026-01-01T00:00:00Z"), func(a *RepoAdvisory) {
			a.Vulnerabilities[0].VulnerableVersionRange = r
			a.Vulnerabilities[0].PatchedVersions = patched
		})
	}

	type entry struct{ introduced, fixed string } // fixed "" means absent
	tests := []struct {
		name       string
		advs       []RepoAdvisory
		want       []entry
		comps      []string
		wantErr    string // substring of the error; empty means none
		fatal      bool
		noteNoLeak string
	}{
		{name: "range <=", advs: []RepoAdvisory{withRange("<= 0.6.0", "0.6.1")}, want: []entry{{"0.0.0", "0.6.1"}}},
		{name: "range <", advs: []RepoAdvisory{withRange("< 0.6.1", "0.6.1")}, want: []entry{{"0.0.0", "0.6.1"}}},
		{name: "range >=", advs: []RepoAdvisory{withRange(">= 0.5.0", "0.6.1")}, want: []entry{{"0.5.0", "0.6.1"}}},
		{name: "range =", advs: []RepoAdvisory{withRange("= 0.5.0", "0.5.1")}, want: []entry{{"0.5.0", "0.5.1"}}},
		{name: "range two bounds <", advs: []RepoAdvisory{withRange(">= 0.5.0, < 0.6.0", "0.6.0")}, want: []entry{{"0.5.0", "0.6.0"}}},
		{name: "range two bounds <=", advs: []RepoAdvisory{withRange(">= 0.5.0, <= 0.5.9", "0.5.10")}, want: []entry{{"0.5.0", "0.5.10"}}},
		{name: "fixed never the upper bound", advs: []RepoAdvisory{withRange("< 0.6.1", "")}, want: []entry{{"0.0.0", ""}}},
		{name: "v prefix and tag prefix", advs: []RepoAdvisory{withRange(">= v0.5.0, < v0.6.0", "v0.6.0")}, want: []entry{{"0.5.0", "0.6.0"}}},
		{name: "unsupported >", advs: []RepoAdvisory{withRange("> 0.5.0", "0.6.0")}, wantErr: goodID + ": vulnerable_version_range", fatal: true},
		{name: "unsupported !=", advs: []RepoAdvisory{withRange("!= 0.5.0", "0.6.0")}, wantErr: goodID + ": vulnerable_version_range", fatal: true},
		{name: "unsupported ||", advs: []RepoAdvisory{withRange("< 0.5.0 || > 0.6.0", "")}, wantErr: goodID + ": vulnerable_version_range", fatal: true},
		{name: "empty range", advs: []RepoAdvisory{withRange("", "0.6.1")}, wantErr: goodID + ": vulnerable_version_range", fatal: true},
		{name: "patched not semver", advs: []RepoAdvisory{withRange("<= 0.6.0", "0.6")}, wantErr: goodID + ": patched_versions", fatal: true},
		{name: "patched list", advs: []RepoAdvisory{withRange("<= 0.6.0", "0.6.1, 0.7.1")}, wantErr: goodID + ": patched_versions", fatal: true},
		{name: "two vulnerability entries", advs: []RepoAdvisory{multi}, want: []entry{{"0.0.0", "0.6.1"}, {"0.7.0", "0.7.5"}}},
		{name: "other package ignored", advs: []RepoAdvisory{other}, want: []entry{{"0.0.0", "0.6.1"}}},
		{name: "no entry for product fails", advs: []RepoAdvisory{with(adv(goodID, "2026-01-01T00:00:00Z"), func(a *RepoAdvisory) { a.Vulnerabilities[0].Package.Name = "github.com/open-wander/wander" })}, wantErr: goodID + ": vulnerabilities", fatal: true},
		{name: "no entry but none marker is left out", advs: []RepoAdvisory{with(withDesc("Components: none"), func(a *RepoAdvisory) { a.Vulnerabilities = nil })}},
		{name: "unpublished skipped", advs: []RepoAdvisory{with(withRange("bogus", ""), func(a *RepoAdvisory) { a.State = "draft" }), with(adv(goodID, "2026-01-01T00:00:00Z"), func(a *RepoAdvisory) { a.State = "closed" })}},
		{name: "none left out", advs: []RepoAdvisory{withDesc("Impact\r\nComponents: none\r\n")}},
		{name: "marker server", advs: []RepoAdvisory{withDesc("x\nComponents: server")}, want: []entry{{"0.0.0", "0.6.1"}}, comps: []string{"server"}},
		{name: "marker cli, server", advs: []RepoAdvisory{withDesc("Components: cli, server")}, want: []entry{{"0.0.0", "0.6.1"}}, comps: []string{"cli", "server"}},
		{name: "marker CRLF", advs: []RepoAdvisory{withDesc("a\r\nComponents: cli\r\nb")}, want: []entry{{"0.0.0", "0.6.1"}}, comps: []string{"cli"}},
		{name: "unknown component keeps advisory and fails", advs: []RepoAdvisory{withDesc("Components: desktop")}, want: []entry{{"0.0.0", "0.6.1"}}, wantErr: goodID + ": description: invalid Components marker", noteNoLeak: "desktop"},
		{name: "multiple markers keep advisory and fail", advs: []RepoAdvisory{withDesc("Components: cli\nComponents: server")}, want: []entry{{"0.0.0", "0.6.1"}}, wantErr: goodID + ": description"},
		{name: "bad severity", advs: []RepoAdvisory{with(adv(goodID, "2026-01-01T00:00:00Z"), func(a *RepoAdvisory) { a.Severity = "moderate" })}, wantErr: goodID + ": severity", fatal: true},
		{name: "null severity", advs: []RepoAdvisory{with(adv(goodID, "2026-01-01T00:00:00Z"), func(a *RepoAdvisory) { a.Severity = "" })}, wantErr: goodID + ": severity", fatal: true},
		{name: "missing published_at", advs: []RepoAdvisory{adv(goodID, "")}, wantErr: goodID + ": published_at", fatal: true},
		{name: "invalid published_at", advs: []RepoAdvisory{adv(goodID, "yesterday")}, wantErr: goodID + ": published_at", fatal: true},
		{name: "url outside repo", advs: []RepoAdvisory{with(adv(goodID, "2026-01-01T00:00:00Z"), func(a *RepoAdvisory) {
			a.HTMLURL = "https://github.com/open-wander/wander/security/advisories/" + goodID
		})}, wantErr: goodID + ": html_url", fatal: true},
		{name: "invalid id named by index", advs: []RepoAdvisory{adv("not-an-id", "2026-01-01T00:00:00Z")}, wantErr: "advisories[0]: ghsa_id", fatal: true, noteNoLeak: "not-an-id"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Build("ramble", []Release{rel("v0.6.2")}, tt.advs)
			if tt.wantErr == "" && err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error = %v, want it to contain %q", err, tt.wantErr)
				}
				if tt.noteNoLeak != "" && strings.Contains(err.Error(), tt.noteNoLeak) {
					t.Errorf("error echoes %q: %v", tt.noteNoLeak, err)
				}
			}
			if tt.fatal {
				if f != nil {
					t.Fatal("fatal error must give a nil file")
				}
				return
			}
			if f == nil {
				t.Fatal("file is nil")
			}
			if len(f.Advisories) != len(tt.want) {
				t.Fatalf("got %d advisories, want %d: %+v", len(f.Advisories), len(tt.want), f.Advisories)
			}
			for i, w := range tt.want {
				a := f.Advisories[i]
				if a.ID != goodID || a.Introduced != w.introduced {
					t.Errorf("entry %d = %+v", i, a)
				}
				if (w.fixed == "") != (a.Fixed == nil) || (a.Fixed != nil && *a.Fixed != w.fixed) {
					t.Errorf("entry %d fixed = %v, want %q", i, a.Fixed, w.fixed)
				}
				if !slices.Equal(a.Components, tt.comps) {
					t.Errorf("entry %d components = %v, want %v", i, a.Components, tt.comps)
				}
			}
			roundTrip(t, f)
		})
	}
}

func TestBuildCollectsEveryProblem(t *testing.T) {
	a := adv("GHSA-2222-3333-4444", "2026-01-02T00:00:00Z")
	a.Description = "Components: desktop"
	b := adv("GHSA-5555-6666-7777", "2026-01-01T00:00:00Z")
	b.Description = "Components: laptop"
	f, err := Build("ramble", []Release{rel("v0.6.2")}, []RepoAdvisory{a, b})
	if f == nil || err == nil {
		t.Fatalf("want a file and an error, got %v, %v", f, err)
	}
	for _, id := range []string{"GHSA-2222-3333-4444", "GHSA-5555-6666-7777"} {
		if !strings.Contains(err.Error(), id) {
			t.Errorf("error does not name %s: %v", id, err)
		}
	}
}

func TestBuildOrdering(t *testing.T) {
	mk := func(id, at string) RepoAdvisory { return adv(advID(id), at) }
	advs := []RepoAdvisory{
		mk("2222-2222-2222", "2026-01-01T00:00:00Z"),
		mk("cccc-cccc-cccc", "2026-01-03T00:00:00Z"),
		mk("3333-3333-3333", "2026-01-03T00:00:00Z"),
		// Same instant as 'cccc' but a different offset, so a string
		// comparison would order it wrongly.
		mk("4444-4444-4444", "2026-01-03T02:00:00+02:00"),
		mk("5555-5555-5555", "2026-01-04T00:00:00Z"),
	}
	f, err := Build("ramble", []Release{rel("v0.6.2")}, advs)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"GHSA-5555-5555-5555", "GHSA-3333-3333-3333", "GHSA-4444-4444-4444", "GHSA-cccc-cccc-cccc", "GHSA-2222-2222-2222"}
	if !slices.Equal(ids(f), want) {
		t.Errorf("order = %v, want %v", ids(f), want)
	}
}

// manyAdvisories builds n advisories with distinct valid IDs.
func manyAdvisories(n int) []RepoAdvisory {
	const alphabet = "23456789cfghjmpqrvwx"
	out := make([]RepoAdvisory, n)
	for i := range out {
		id := fmt.Sprintf("GHSA-%c%c22-2222-2222", alphabet[i/len(alphabet)], alphabet[i%len(alphabet)])
		out[i] = adv(id, fmt.Sprintf("2026-01-01T00:%02d:00Z", i%60))
	}
	return out
}

func TestBuildLimit(t *testing.T) {
	rels := []Release{rel("v0.6.2")}
	f, err := Build("ramble", rels, manyAdvisories(productfile.MaxAdvisories))
	if err != nil || len(f.Advisories) != productfile.MaxAdvisories {
		t.Fatalf("64 entries: %v", err)
	}
	roundTrip(t, f)
	if f, err := Build("ramble", rels, manyAdvisories(productfile.MaxAdvisories+1)); err == nil || f != nil {
		t.Error("65 entries must fail without truncating")
	}
	// The limit counts entries, not advisories.
	multi := manyAdvisories(33)
	for i := range multi {
		multi[i].Vulnerabilities = append(multi[i].Vulnerabilities, multi[i].Vulnerabilities[0])
	}
	if f, err := Build("ramble", rels, multi); err == nil || f != nil {
		t.Error("66 expanded entries must fail")
	}
	// Excluded advisories do not count.
	none := manyAdvisories(70)
	for i := range none[:10] {
		none[i].Description = "Components: none"
	}
	for i := range none[60:] {
		none[60+i].State = "draft"
	}
	if f, err := Build("ramble", rels, none); err != nil || len(f.Advisories) != 50 {
		t.Errorf("excluded advisories counted: %v", err)
	}
}

func TestBuildDeterministic(t *testing.T) {
	rels := fixtureReleases(t, "ramble-releases.json")
	advs := manyAdvisories(20)
	advs[3].Vulnerabilities = append(advs[3].Vulnerabilities, Vulnerability{
		Package: Package{Name: "github.com/open-wander/ramble"}, VulnerableVersionRange: ">= 0.7.0", PatchedVersions: "0.7.1",
	})
	build := func(r []Release, a []RepoAdvisory) []byte {
		f, err := Build("ramble", r, a)
		if err != nil {
			t.Fatal(err)
		}
		data, err := Marshal(f)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	want := build(rels, advs)
	rr, ra := slices.Clone(rels), slices.Clone(advs)
	slices.Reverse(rr)
	slices.Reverse(ra)
	if got := build(rr, ra); !bytes.Equal(got, want) {
		t.Error("output depends on input order")
	}
	if got := build(rels, advs); !bytes.Equal(got, want) {
		t.Error("output differs between runs")
	}
}

func TestMarshalFormat(t *testing.T) {
	f, err := Build("ramble", []Release{rel("v0.6.2")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, err := Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\n  \"product\": \"ramble\",\n  \"latest\": \"0.6.2\",\n  \"release_notes_url\": \"https://github.com/open-wander/ramble/releases/tag/v0.6.2\",\n  \"advisories\": []\n}\n"
	if string(data) != want {
		t.Errorf("got %q", data)
	}
}
