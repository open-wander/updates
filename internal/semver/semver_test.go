package semver_test

import (
	"strings"
	"testing"

	"github.com/open-wander/updates/internal/semver"
)

func mustParse(t *testing.T, s string) semver.Version {
	t.Helper()
	v, err := semver.Parse(s)
	if err != nil {
		t.Fatalf("Parse(%q): %v", s, err)
	}
	return v
}

func TestParseRejects(t *testing.T) {
	for _, s := range []string{
		"", "dev", "v1.2.3", "1.2", "1.2.3.4", "01.2.3", "1.02.3", "1.2.03",
		"1.2.3-", "1.2.3-a..b", "1.2.3-01", "1.2.3+build", "1.2.3-a_b", " 1.2.3",
		"1.2.3\n", "-1.2.3", "1.2.3-a.", "1.2.3-.a",
	} {
		if _, err := semver.Parse(s); err == nil {
			t.Errorf("Parse(%q) accepted", s)
		}
	}
}

func TestParseAccepts(t *testing.T) {
	for _, s := range []string{"0.0.0", "1.2.3", "10.20.30", "1.0.0-alpha.1", "1.0.0-0.3.7", "1.0.0-x-y-z.--", "1.0.0-a0.0"} {
		if _, err := semver.Parse(s); err != nil {
			t.Errorf("Parse(%q): %v", s, err)
		}
	}
}

func TestCompareChain(t *testing.T) {
	chain := []string{
		"1.0.0-alpha", "1.0.0-alpha.1", "1.0.0-alpha.beta", "1.0.0-beta",
		"1.0.0-beta.2", "1.0.0-beta.11", "1.0.0-rc.1", "1.0.0",
	}
	for i := range chain {
		for j := range chain {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := semver.Compare(mustParse(t, chain[i]), mustParse(t, chain[j])); got != want {
				t.Errorf("Compare(%s, %s) = %d, want %d", chain[i], chain[j], got, want)
			}
		}
	}
}

func TestCompare(t *testing.T) {
	huge := strings.Repeat("9", 40)
	tests := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.2.3", "1.2.4", -1},
		{"1.10.0", "1.9.0", 1},
		{"2.0.0", "1.99.99", 1},
		{"0.2.0-dev", "0.2.0", -1},
		{"0.2.0-dev", "0.1.9", 1},
		{"1.0.0-1", "1.0.0-a", -1},
		{"1.0.0-2", "1.0.0-10", -1},
		{"1.0.0-a.1", "1.0.0-a", 1},
		{"1.0.0-A", "1.0.0-a", -1},
		{huge + ".0.0", "1.0.0", 1},
		{huge + ".0.0", huge + "1.0.0", -1},
		{"1.0.0-" + huge, "1.0.0-" + huge + "0", -1},
		{"1.0.0-" + huge, "1.0.0-a", -1},
	}
	for _, tt := range tests {
		t.Run(tt.a+"_"+tt.b, func(t *testing.T) {
			a, b := mustParse(t, tt.a), mustParse(t, tt.b)
			if got := semver.Compare(a, b); got != tt.want {
				t.Errorf("Compare = %d, want %d", got, tt.want)
			}
			if got := semver.Compare(b, a); got != -tt.want {
				t.Errorf("reverse Compare = %d, want %d", got, -tt.want)
			}
		})
	}
}
