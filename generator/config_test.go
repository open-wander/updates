package generator

import (
	"slices"
	"testing"

	"github.com/open-wander/updates/productfile"
)

func TestConfigsMatchProducts(t *testing.T) {
	var keys []string
	for k, c := range Configs {
		keys = append(keys, k)
		if c.Product != k {
			t.Errorf("config %q names product %q", k, c.Product)
		}
	}
	slices.Sort(keys)
	if !slices.Equal(keys, productfile.Products()) {
		t.Errorf("Configs keys = %v, productfile.Products() = %v", keys, productfile.Products())
	}
}

func TestNormaliseVersion(t *testing.T) {
	cfg := Configs["wander"]
	tests := []struct {
		in, want string
		ok       bool
	}{
		{"1.2.3", "1.2.3", true},
		{"v1.2.3", "1.2.3", true},
		{"wander-v1.2.3", "1.2.3", true},
		{"vv1.2.3", "", false},
		{"v wander-v1.2.3", "", false},
		{"wander-vv1.2.3", "", false},
		{"1.2", "", false},
		{"1.2.3+build", "", false},
		{"01.2.3", "", false},
		{"", "", false},
		{"1.0.0, 1.1.0", "", false},
	}
	for _, tt := range tests {
		got, err := normaliseVersion(cfg, tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("normaliseVersion(%q) = %q, %v", tt.in, got, err)
		}
	}
}
