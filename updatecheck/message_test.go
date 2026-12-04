package updatecheck_test

import (
	"slices"
	"testing"

	"github.com/open-wander/updates/updatecheck"
)

func TestEventNames(t *testing.T) {
	if updatecheck.EventAvailable != "update.available" || updatecheck.EventSecurity != "update.security" {
		t.Fatal("event names changed")
	}
}

func TestAvailableMessage(t *testing.T) {
	msg, fields := updatecheck.AvailableMessage(&updatecheck.Result{Running: "0.1.0", Latest: "0.2.0", ReleaseNotesURL: "https://github.com/open-wander/x/releases/tag/v0.2.0"})
	if msg == "" {
		t.Error("empty message")
	}
	want := []updatecheck.Field{{"running", "0.1.0"}, {"latest", "0.2.0"}, {"release_notes_url", "https://github.com/open-wander/x/releases/tag/v0.2.0"}}
	if !slices.Equal(fields, want) {
		t.Errorf("fields = %v", fields)
	}
}

func TestSecurityMessage(t *testing.T) {
	n := updatecheck.SecurityNotice{ID: "GHSA-4gq7-wp5h-hv75", Severity: "high", Fixed: sp("0.2.0"), URL: "https://github.com/open-wander/x/security/advisories/GHSA-4gq7-wp5h-hv75"}
	noFix := n
	noFix.Fixed = nil
	tests := []struct {
		name      string
		n         updatecheck.SecurityNotice
		wantMsg   string
		wantFixed string
	}{
		{"fixed", n, "a security advisory affects this version; fixed in 0.2.0", "0.2.0"},
		{"no fix", noFix, "a security advisory affects this version; no fixed release exists yet", "none"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			msg, fields := updatecheck.SecurityMessage("0.1.0", tt.n)
			if msg != tt.wantMsg {
				t.Errorf("msg = %q", msg)
			}
			want := []updatecheck.Field{{"running", "0.1.0"}, {"id", n.ID}, {"severity", "high"}, {"fixed", tt.wantFixed}, {"url", n.URL}}
			if !slices.Equal(fields, want) {
				t.Errorf("fields = %v", fields)
			}
		})
	}
}

func TestKV(t *testing.T) {
	got := updatecheck.KV([]updatecheck.Field{{"a", "1"}, {"b", "2"}})
	if !slices.Equal(got, []any{"a", "1", "b", "2"}) {
		t.Errorf("KV = %v", got)
	}
	if len(updatecheck.KV(nil)) != 0 {
		t.Error("KV(nil) not empty")
	}
}
