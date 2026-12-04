package generator

import (
	"slices"
	"testing"
)

func TestParseMarker(t *testing.T) {
	tests := []struct {
		name    string
		desc    string
		want    []string
		exclude bool
		bad     bool
	}{
		{name: "no line", desc: "## Impact\n\nText"},
		{name: "empty", desc: ""},
		{name: "server", desc: "text\n\nComponents: server", want: []string{"server"}},
		{name: "two", desc: "Components: cli, server\nmore", want: []string{"cli", "server"}},
		{name: "spaces trimmed", desc: "Components:   cli  ,server  ", want: []string{"cli", "server"}},
		{name: "crlf", desc: "text\r\nComponents: server\r\nmore\r\n", want: []string{"server"}},
		{name: "crlf none", desc: "Components: none\r\n", exclude: true},
		{name: "none", desc: "Components: none", exclude: true},
		{name: "none with other", desc: "Components: none, server", bad: true},
		{name: "unknown value", desc: "Components: server, desktop", bad: true},
		{name: "other products component", desc: "Components: client", bad: true},
		{name: "duplicate", desc: "Components: server, server", bad: true},
		{name: "empty list", desc: "Components: ", bad: true},
		{name: "empty item", desc: "Components: server,", bad: true},
		{name: "two lines", desc: "Components: server\nComponents: cli", bad: true},
		{name: "two lines none", desc: "Components: none\nComponents: none", bad: true},
		{name: "lower case is not a marker", desc: "components: server"},
		{name: "missing space is not a marker", desc: "Components:server"},
		{name: "indented is not a marker", desc: " Components: server"},
		{name: "mid-line is not a marker", desc: "See Components: server"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, exclude, err := parseMarker("ramble", tt.desc)
			if (err != nil) != tt.bad {
				t.Fatalf("err = %v, want bad = %v", err, tt.bad)
			}
			if exclude != tt.exclude {
				t.Errorf("exclude = %v, want %v", exclude, tt.exclude)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("components = %v, want %v", got, tt.want)
			}
			if tt.bad && got != nil {
				t.Error("a bad marker must give nil components, meaning the whole product")
			}
		})
	}
}
