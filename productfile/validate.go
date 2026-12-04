package productfile

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
)

// The patterns are copied from schema/product-file.schema.json. Go's $ matches
// only at the end of the text, as ECMA 262 does without the multiline flag.
var (
	versionRE = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)
	urlRE     = regexp.MustCompile(`^https://github\.com/open-wander/[A-Za-z0-9._/-]+$`)
	idRE      = regexp.MustCompile(`^GHSA(-[23456789cfghjmpqrvwx]{4}){3}$`)
)

var (
	severities = []string{"low", "medium", "high", "critical"}
	// Every component the schema knows, whatever the product.
	schemaComponents = []string{"cli", "server", "client"}
)

// Validate checks the file against every rule of the schema and the
// per-product component lists. Errors name the field and never repeat the
// value, because the content is untrusted.
func (f *File) Validate() error {
	if _, ok := Components[f.Product]; !ok {
		return errors.New("product: unknown product")
	}
	if !validVersion(f.Latest) {
		return errors.New("latest: not a strict semantic version")
	}
	if !validURL(f.ReleaseNotesURL) {
		return errors.New("release_notes_url: not an open-wander GitHub https URL")
	}
	if f.MinSupported != nil && !validVersion(*f.MinSupported) {
		return errors.New("min_supported: not a strict semantic version")
	}
	if f.Advisories == nil {
		return errors.New("advisories: missing")
	}
	if len(f.Advisories) > MaxAdvisories {
		return fmt.Errorf("advisories: more than %d entries", MaxAdvisories)
	}
	for i, a := range f.Advisories {
		if err := ValidateAdvisory(f.Product, a); err != nil {
			return fmt.Errorf("advisories[%d]: %w", i, err)
		}
	}
	return nil
}

// ValidateAdvisory checks one advisory entry for the given product. A client
// calls it per entry so that one bad entry does not discard the others.
func ValidateAdvisory(product string, a Advisory) error {
	if !idRE.MatchString(a.ID) {
		return errors.New("id: not a GitHub advisory ID")
	}
	if !validVersion(a.Introduced) {
		return errors.New("introduced: not a strict semantic version")
	}
	if a.Fixed != nil && !validVersion(*a.Fixed) {
		return errors.New("fixed: not a strict semantic version")
	}
	if !slices.Contains(severities, a.Severity) {
		return errors.New("severity: unknown severity")
	}
	if a.Components != nil {
		if err := validComponents(product, a.Components); err != nil {
			return err
		}
	}
	if !validURL(a.URL) {
		return errors.New("url: not an open-wander GitHub https URL")
	}
	return nil
}

func validComponents(product string, comps []string) error {
	if len(comps) == 0 {
		return errors.New("components: empty")
	}
	allowed := Components[product]
	for i, c := range comps {
		if !slices.Contains(schemaComponents, c) {
			return errors.New("components: unknown component")
		}
		if !slices.Contains(allowed, c) {
			return errors.New("components: component does not belong to the product")
		}
		if slices.Contains(comps[:i], c) {
			return errors.New("components: duplicate component")
		}
	}
	return nil
}

// The length is checked first so an oversized value never reaches the regexp.
func validVersion(s string) bool {
	return len(s) <= MaxVersionLen && versionRE.MatchString(s)
}

func validURL(s string) bool {
	return len(s) <= MaxURLLen && urlRE.MatchString(s)
}
