// Package updatecheck is the client side of the Open Wander update check. It
// fetches a product file, decides what applies to the running version and
// gives the text to log, so Wander and Ramble report identical lines with
// their own loggers. It never downloads, installs or runs anything.
package updatecheck

import (
	"errors"
	"slices"
	"strings"

	"github.com/open-wander/updates/internal/semver"
	"github.com/open-wander/updates/productfile"
)

// Result is what a product file means for one running version.
type Result struct {
	// Running is the running version after normalisation.
	Running         string
	UpdateAvailable bool
	Latest          string
	ReleaseNotesURL string
	// Notices holds one entry per affected advisory, in file order.
	Notices []SecurityNotice
}

// SecurityNotice is an advisory that affects the running version.
type SecurityNotice struct {
	ID       string
	Severity string
	// Fixed is nil when no fixed release exists yet.
	Fixed *string
	URL   string
}

// NormaliseVersion turns a build's version string into a strict semantic
// version where it can: one leading "v" is removed, as `git describe` output
// carries it, and "+build" metadata is dropped, as it never affects
// precedence. Whether the result is valid is for the caller to find out.
func NormaliseVersion(s string) string {
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	return s
}

// Evaluate compares the running version and component with the file. A
// running version that is not a semantic version (a development build, say)
// or a component the product does not have yields an error and no result.
func Evaluate(f *productfile.File, running, component string) (*Result, error) {
	if f == nil {
		return nil, errors.New("updatecheck: no product file")
	}
	if !slices.Contains(productfile.Components[f.Product], component) {
		return nil, errors.New("updatecheck: unknown component for the product")
	}
	norm := NormaliseVersion(running)
	rv, err := semver.Parse(norm)
	if err != nil {
		return nil, errors.New("updatecheck: running version is not a semantic version")
	}
	latest, err := semver.Parse(f.Latest)
	if err != nil {
		return nil, errors.New("updatecheck: latest is not a semantic version")
	}
	res := &Result{
		Running:         norm,
		UpdateAvailable: semver.Compare(latest, rv) > 0,
		Latest:          f.Latest,
		ReleaseNotesURL: f.ReleaseNotesURL,
	}
	for _, a := range f.Advisories {
		if a.Components != nil && !slices.Contains(a.Components, component) {
			continue
		}
		intro, err := semver.Parse(a.Introduced)
		if err != nil || semver.Compare(intro, rv) > 0 {
			continue
		}
		if a.Fixed != nil {
			fixed, err := semver.Parse(*a.Fixed)
			if err != nil || semver.Compare(rv, fixed) >= 0 {
				continue
			}
		}
		res.Notices = append(res.Notices, SecurityNotice{ID: a.ID, Severity: a.Severity, Fixed: a.Fixed, URL: a.URL})
	}
	return res, nil
}
