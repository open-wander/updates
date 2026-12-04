package updatecheck_test

import (
	"testing"

	"github.com/open-wander/updates/updatecheck"
)

func TestDisabled(t *testing.T) {
	tests := []struct {
		name    string
		product string
		env     map[string]string
		want    bool
	}{
		{"nothing set", "wander", nil, false},
		{"wander variable", "wander", map[string]string{"WANDER_DISABLE_UPDATE_CHECK": "1"}, true},
		{"ramble variable", "ramble", map[string]string{"RAMBLE_NO_UPDATE_CHECK": "1"}, true},
		{"wander ignores ramble variable", "wander", map[string]string{"RAMBLE_NO_UPDATE_CHECK": "1"}, false},
		{"ramble ignores wander variable", "ramble", map[string]string{"WANDER_DISABLE_UPDATE_CHECK": "1"}, false},
		{"CI for wander", "wander", map[string]string{"CI": "true"}, true},
		{"CI for ramble", "ramble", map[string]string{"CI": "1"}, true},
		{"empty variable", "wander", map[string]string{"WANDER_DISABLE_UPDATE_CHECK": ""}, false},
		{"empty CI", "ramble", map[string]string{"CI": ""}, false},
		{"unknown product fails closed", "other", nil, true},
		{"empty product fails closed", "", nil, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lookup := func(k string) (string, bool) { v, ok := tt.env[k]; return v, ok }
			if got := updatecheck.Disabled(tt.product, lookup); got != tt.want {
				t.Errorf("Disabled = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestDisabledReadsEnvironmentByDefault(t *testing.T) {
	t.Setenv("CI", "")
	t.Setenv("WANDER_DISABLE_UPDATE_CHECK", "")
	if updatecheck.Disabled("wander", nil) {
		t.Fatal("disabled with empty variables")
	}
	t.Setenv("WANDER_DISABLE_UPDATE_CHECK", "1")
	if !updatecheck.Disabled("wander", nil) {
		t.Fatal("not disabled by the variable")
	}
}
