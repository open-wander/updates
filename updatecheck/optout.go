package updatecheck

import (
	"os"

	"github.com/open-wander/updates/productfile"
)

// Disabled reports whether the check must make no request: the product's
// opt-out variable or CI is set to a non-empty value. An unknown product
// counts as disabled, so a mistake fails closed. A nil lookup reads the real
// environment.
func Disabled(product string, lookup func(string) (string, bool)) bool {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	name, ok := productfile.OptOutEnv[product]
	if !ok {
		return true
	}
	for _, key := range []string{name, "CI"} {
		if v, set := lookup(key); set && v != "" {
			return true
		}
	}
	return false
}
