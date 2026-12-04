package updatecheck_test

import (
	"slices"
	"testing"

	"github.com/open-wander/updates/productfile"
	"github.com/open-wander/updates/updatecheck"
)

func sp(s string) *string { return &s }

func adv(id, intro string, fixed *string, comps ...string) productfile.Advisory {
	a := productfile.Advisory{ID: id, Introduced: intro, Fixed: fixed, Severity: "high", URL: "https://github.com/open-wander/x/security/advisories/" + id}
	if len(comps) > 0 {
		a.Components = comps
	}
	return a
}

func file(product, latest string, advs ...productfile.Advisory) *productfile.File {
	return &productfile.File{Product: product, Latest: latest, ReleaseNotesURL: "https://github.com/open-wander/x/releases/tag/v" + latest, Advisories: advs}
}

func TestEvaluateUpdateAvailable(t *testing.T) {
	tests := []struct {
		running, latest string
		want            bool
	}{
		{"0.1.0", "0.2.0", true},
		{"0.2.0", "0.2.0", false},
		{"0.3.0", "0.2.0", false},
		{"0.2.0-dev", "0.2.0", true},
		{"0.2.0", "0.2.0-rc.1", false},
		{"v0.6.2", "0.6.3", true},
		{"v0.6.2", "0.6.2", false},
		{"0.2.0-dev+abc", "0.2.0", true},
		{"0.2.0+abc", "0.2.0", false},
		{"1.0.0-rc.2", "1.0.0-rc.11", true},
	}
	for _, tt := range tests {
		t.Run(tt.running+"_"+tt.latest, func(t *testing.T) {
			r, err := updatecheck.Evaluate(file("wander", tt.latest), tt.running, "server")
			if err != nil {
				t.Fatal(err)
			}
			if r.UpdateAvailable != tt.want {
				t.Errorf("UpdateAvailable = %v", r.UpdateAvailable)
			}
			if r.Latest != tt.latest || r.ReleaseNotesURL == "" {
				t.Errorf("result = %+v", r)
			}
		})
	}
}

func TestEvaluateNormalisesRunning(t *testing.T) {
	for in, want := range map[string]string{"v0.6.2": "0.6.2", "0.2.0-dev+abc": "0.2.0-dev", "v1.0.0+x+y": "1.0.0", "1.2.3": "1.2.3"} {
		r, err := updatecheck.Evaluate(file("ramble", "9.0.0"), in, "cli")
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if r.Running != want {
			t.Errorf("Running(%q) = %q, want %q", in, r.Running, want)
		}
	}
}

func TestEvaluateBadRunningVersion(t *testing.T) {
	for _, v := range []string{"dev", "", "vv1.0.0", "1.0", "v", "+abc", "1.0.0-"} {
		r, err := updatecheck.Evaluate(file("wander", "1.0.0", adv("GHSA-4gq7-wp5h-hv75", "0.0.0", nil)), v, "server")
		if err == nil || r != nil {
			t.Errorf("%q: result %+v, err %v", v, r, err)
		}
	}
}

func TestEvaluateUnknownComponent(t *testing.T) {
	for _, tt := range []struct{ product, comp string }{{"wander", "cli"}, {"ramble", "client"}, {"wander", ""}} {
		if _, err := updatecheck.Evaluate(file(tt.product, "1.0.0"), "1.0.0", tt.comp); err == nil {
			t.Errorf("%s/%q accepted", tt.product, tt.comp)
		}
	}
}

func TestEvaluateNilFile(t *testing.T) {
	if _, err := updatecheck.Evaluate(nil, "1.0.0", "server"); err == nil {
		t.Fatal("nil file accepted")
	}
}

func TestEvaluateMatching(t *testing.T) {
	const a1, a2, a3 = "GHSA-aaaa-aaaa-aaaa", "GHSA-cccc-cccc-cccc", "GHSA-ffff-ffff-ffff"
	tests := []struct {
		name    string
		product string
		comp    string
		running string
		advs    []productfile.Advisory
		want    []string
	}{
		{"inside range", "wander", "server", "0.1.5", []productfile.Advisory{adv(a1, "0.1.0", sp("0.2.0"))}, []string{a1}},
		{"equal to introduced is affected", "wander", "server", "0.1.0", []productfile.Advisory{adv(a1, "0.1.0", sp("0.2.0"))}, []string{a1}},
		{"equal to fixed is not affected", "wander", "server", "0.2.0", []productfile.Advisory{adv(a1, "0.1.0", sp("0.2.0"))}, nil},
		{"above fixed", "wander", "server", "0.3.0", []productfile.Advisory{adv(a1, "0.1.0", sp("0.2.0"))}, nil},
		{"below introduced", "wander", "server", "0.0.9", []productfile.Advisory{adv(a1, "0.1.0", sp("0.2.0"))}, nil},
		{"no fixed, above introduced", "wander", "server", "5.0.0", []productfile.Advisory{adv(a1, "0.1.0", nil)}, []string{a1}},
		{"no fixed, below introduced", "wander", "server", "0.0.1", []productfile.Advisory{adv(a1, "0.1.0", nil)}, nil},
		{"pre-release below fixed", "wander", "server", "0.2.0-dev", []productfile.Advisory{adv(a1, "0.0.0", sp("0.2.0"))}, []string{a1}},
		{"pre-release equal to introduced release is below it", "wander", "server", "0.2.0-dev", []productfile.Advisory{adv(a1, "0.2.0", nil)}, nil},
		{"pre-release of fixed, with metadata", "wander", "server", "v0.2.0-dev+abc", []productfile.Advisory{adv(a1, "0.1.0", sp("0.2.0"))}, []string{a1}},
		{"several releases behind", "wander", "server", "0.1.0", []productfile.Advisory{
			adv(a1, "0.0.0", sp("0.2.0")), adv(a2, "0.1.0", sp("0.3.0")), adv(a3, "0.1.0", nil), adv("GHSA-gggg-gggg-gggg", "0.5.0", nil),
		}, []string{a1, a2, a3}},
		{"wander server matches server entry", "wander", "server", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil, "server")}, []string{a1}},
		{"wander client skips server entry", "wander", "client", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil, "server")}, nil},
		{"wander client matches both", "wander", "client", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil, "server", "client")}, []string{a1}},
		{"wander client matches absent components", "wander", "client", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil)}, []string{a1}},
		{"ramble cli matches cli entry", "ramble", "cli", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil, "cli")}, []string{a1}},
		{"ramble cli skips server entry", "ramble", "cli", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil, "server")}, nil},
		{"ramble server matches server entry", "ramble", "server", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil, "server")}, []string{a1}},
		{"ramble server skips cli entry", "ramble", "server", "0.1.0", []productfile.Advisory{adv(a1, "0.0.0", nil, "cli")}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := updatecheck.Evaluate(file(tt.product, "9.9.9", tt.advs...), tt.running, tt.comp)
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, n := range r.Notices {
				got = append(got, n.ID)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("notices = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEvaluateNoticeFields(t *testing.T) {
	a := adv("GHSA-4gq7-wp5h-hv75", "0.0.0", sp("0.2.0"))
	a.Severity = "critical"
	r, err := updatecheck.Evaluate(file("wander", "0.2.0", a), "0.1.0", "server")
	if err != nil {
		t.Fatal(err)
	}
	n := r.Notices[0]
	if n.ID != a.ID || n.Severity != "critical" || n.Fixed == nil || *n.Fixed != "0.2.0" || n.URL != a.URL {
		t.Errorf("notice = %+v", n)
	}
}
