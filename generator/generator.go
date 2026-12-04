// Package generator builds a product file from the published releases and
// published security advisories of a product's GitHub repository. It works on
// data only: fetching is the caller's job, so the package never touches the
// network or the file system.
package generator

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/open-wander/updates/internal/semver"
	"github.com/open-wander/updates/productfile"
)

// Release holds the fields of a GitHub release that the generator uses.
type Release struct {
	TagName     string `json:"tag_name"`
	HTMLURL     string `json:"html_url"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	PublishedAt string `json:"published_at"`
}

// RepoAdvisory holds the fields of a GitHub repository security advisory that
// the generator uses. GitHub sends null for several of them; those decode to
// the zero value and Build treats each explicitly.
type RepoAdvisory struct {
	GHSAID          string          `json:"ghsa_id"`
	HTMLURL         string          `json:"html_url"`
	State           string          `json:"state"`
	Severity        string          `json:"severity"`
	Description     string          `json:"description"`
	PublishedAt     string          `json:"published_at"`
	Vulnerabilities []Vulnerability `json:"vulnerabilities"`
}

// Vulnerability is one affected package of an advisory.
type Vulnerability struct {
	Package                Package `json:"package"`
	VulnerableVersionRange string  `json:"vulnerable_version_range"`
	PatchedVersions        string  `json:"patched_versions"`
}

// Package names the affected package.
type Package struct {
	Ecosystem string `json:"ecosystem"`
	Name      string `json:"name"`
}

// DecodeReleases decodes the JSON array the GitHub releases API returns.
// Unknown members are ignored, because GitHub adds fields over time.
func DecodeReleases(data []byte) ([]Release, error) {
	var r []Release
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, errors.New("generator: releases are not valid JSON of the expected shape")
	}
	return r, nil
}

// DecodeAdvisories decodes the JSON array the GitHub repository security
// advisories API returns. Unknown members are ignored.
func DecodeAdvisories(data []byte) ([]RepoAdvisory, error) {
	var a []RepoAdvisory
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, errors.New("generator: advisories are not valid JSON of the expected shape")
	}
	return a, nil
}

// productfile keeps its ID pattern private; this copy only decides whether an
// ID is safe to print in an error message.
var ghsaRE = regexp.MustCompile(`^GHSA(-[23456789cfghjmpqrvwx]{4}){3}$`)

var severities = []string{"low", "medium", "high", "critical"}

// Build builds the product file for product from its releases and advisories.
//
// Error contract, for a caller that wants to show what was built and still
// fail the run:
//   - A fatal problem returns a nil file and an error.
//   - A non-fatal problem returns the file and a non-nil error. These are an
//     unusable Components marker (unknown or duplicate value, empty list, more
//     than one marker line). The advisory is kept with no components, which
//     means the whole product, so nothing is hidden.
//
// Every problem found is reported, joined with errors.Join, so one run shows
// the maintainer every advisory to fix. Messages name the advisory ID and the
// field, never the value. An ID that is not a valid GHSA ID is replaced by the
// advisory's index.
func Build(product string, releases []Release, advisories []RepoAdvisory) (*productfile.File, error) {
	cfg, ok := Configs[product]
	if !ok {
		return nil, errors.New("generator: unknown product")
	}
	latest, url, err := latestRelease(cfg, releases)
	if err != nil {
		return nil, err
	}

	type entry struct {
		at time.Time
		a  productfile.Advisory
	}
	var (
		entries []entry
		fatal   []error
		soft    []error
	)
	for i, adv := range advisories {
		if adv.State != "published" {
			continue
		}
		label := fmt.Sprintf("advisories[%d]", i)
		if ghsaRE.MatchString(adv.GHSAID) {
			label = adv.GHSAID
		} else {
			fatal = append(fatal, fmt.Errorf("%s: ghsa_id: not a GitHub advisory ID", label))
			continue
		}
		fail := func(field, msg string) {
			fatal = append(fatal, fmt.Errorf("%s: %s: %s", label, field, msg))
		}

		comps, exclude, merr := parseMarker(product, adv.Description)
		if exclude && merr == nil {
			continue
		}
		if merr != nil {
			soft = append(soft, fmt.Errorf("%s: description: invalid Components marker: %w", label, merr))
		}

		if !slices.Contains(severities, adv.Severity) {
			fail("severity", "unknown severity")
		}
		if !strings.HasPrefix(adv.HTMLURL, cfg.repoURL()+"security/advisories/") {
			fail("html_url", "not an advisory of the product's repository")
		}
		at, terr := time.Parse(time.RFC3339, adv.PublishedAt)
		if terr != nil {
			fail("published_at", "missing or not an RFC 3339 time")
		}

		matched := false
		for _, v := range adv.Vulnerabilities {
			if v.Package.Name != cfg.GoPackage {
				continue
			}
			matched = true
			introduced, rerr := parseRange(cfg, v.VulnerableVersionRange)
			if rerr != nil {
				fail("vulnerable_version_range", rerr.Error())
				continue
			}
			var fixed *string
			if v.PatchedVersions != "" {
				p, perr := normaliseVersion(cfg, v.PatchedVersions)
				if perr != nil {
					fail("patched_versions", perr.Error())
					continue
				}
				fixed = &p
			}
			entries = append(entries, entry{at: at, a: productfile.Advisory{
				ID:         adv.GHSAID,
				Introduced: introduced,
				Fixed:      fixed,
				Severity:   adv.Severity,
				Components: comps,
				URL:        adv.HTMLURL,
			}})
		}
		// Without this, an advisory with users at risk would vanish silently.
		if !matched {
			fail("vulnerabilities", "no entry for the product's package")
		}
	}
	if len(fatal) > 0 {
		return nil, errors.Join(append(fatal, soft...)...)
	}

	// Stable, so entries of one advisory keep the order GitHub lists them in.
	slices.SortStableFunc(entries, func(x, y entry) int {
		if c := y.at.Compare(x.at); c != 0 {
			return c
		}
		return cmp.Compare(x.a.ID, y.a.ID)
	})
	if len(entries) > productfile.MaxAdvisories {
		return nil, fmt.Errorf("generator: %d advisory entries, more than the limit of %d", len(entries), productfile.MaxAdvisories)
	}

	f := &productfile.File{
		Product:         product,
		Latest:          latest,
		ReleaseNotesURL: url,
		Advisories:      make([]productfile.Advisory, 0, len(entries)),
	}
	for _, e := range entries {
		f.Advisories = append(f.Advisories, e.a)
	}
	if err := f.Validate(); err != nil {
		return nil, fmt.Errorf("generator: built file is invalid: %w", err)
	}
	return f, errors.Join(soft...)
}

// latestRelease picks the highest stable release by semver precedence. Only the
// GitHub draft and prerelease flags exclude a release; a tag such as
// v1.0.0-rc.1 published without the flag may win, as the docs describe.
func latestRelease(cfg Config, releases []Release) (version, url string, err error) {
	var best semver.Version
	found := false
	for _, r := range releases {
		if r.Draft || r.Prerelease {
			continue
		}
		rest, ok := strings.CutPrefix(r.TagName, cfg.TagPrefix)
		if !ok {
			continue
		}
		v, perr := semver.Parse(rest)
		if perr != nil {
			continue
		}
		if !found || semver.Compare(v, best) > 0 {
			best, version, url, found = v, rest, r.HTMLURL, true
		}
	}
	if !found {
		return "", "", errors.New("generator: no usable release")
	}
	if !strings.HasPrefix(url, cfg.repoURL()) {
		return "", "", errors.New("generator: latest release html_url is not in the product's repository")
	}
	return version, url, nil
}
