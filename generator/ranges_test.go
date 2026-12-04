package generator

import "testing"

func TestParseRange(t *testing.T) {
	cfg := Configs["wander"]
	tests := []struct {
		in   string
		want string
		ok   bool
	}{
		{"< 1.2.3", "0.0.0", true},
		{"<1.2.3", "0.0.0", true},
		{"<= 0.6.0", "0.0.0", true},
		{">= 1.0.0", "1.0.0", true},
		{"= 2.0.0", "2.0.0", true},
		{">= 1.0.0, < 1.5.0", "1.0.0", true},
		{">= 1.0.0, <= 1.5.0", "1.0.0", true},
		{">= 1.0.0,<= 1.0.0", "1.0.0", true},
		{">= v1.0.0, < wander-v1.5.0", "1.0.0", true},
		{">= 1.0.0-rc.1, < 1.0.0", "1.0.0-rc.1", true},
		{"> 1.0.0", "", false},
		{"!= 1.0.0", "", false},
		{">= 1.0.0 || < 0.5.0", "", false},
		{"", "", false},
		{"1.0.0", "", false},
		{">= 1.0.0, >= 1.1.0", "", false},
		{"< 1.0.0, >= 0.5.0", "", false},
		{">= 1.5.0, < 1.0.0", "", false},
		{">= 1.0.0, < 1.0.0", "", false},
		{">= 1.0.0, < 2.0.0, < 3.0.0", "", false},
		{"< 1.0", "", false},
		{"<= ", "", false},
		{"== 1.0.0", "", false},
	}
	for _, tt := range tests {
		got, err := parseRange(cfg, tt.in)
		if (err == nil) != tt.ok || got != tt.want {
			t.Errorf("parseRange(%q) = %q, %v", tt.in, got, err)
		}
	}
}
