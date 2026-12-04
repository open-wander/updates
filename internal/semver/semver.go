// Package semver parses and orders strict semantic versions (SemVer 2.0.0)
// without third-party code. Product files cap versions at 64 characters, so a
// numeric part can exceed any integer type; parts are therefore compared as
// digit strings.
package semver

import (
	"errors"
	"regexp"
	"strings"
)

// The pattern matches productfile's version rule: no leading zeros, no build
// metadata, no "v" prefix.
var versionRE = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$`)

// Version is a parsed version.
type Version struct {
	core [3]string
	pre  []string
}

// Parse accepts a strict semantic version only. The error never repeats the
// input.
func Parse(s string) (Version, error) {
	m := versionRE.FindStringSubmatch(s)
	if m == nil {
		return Version{}, errors.New("semver: not a strict semantic version")
	}
	v := Version{core: [3]string{m[1], m[2], m[3]}}
	if m[4] != "" {
		v.pre = strings.Split(m[4], ".")
		for _, id := range v.pre {
			if isNumeric(id) && len(id) > 1 && id[0] == '0' {
				return Version{}, errors.New("semver: not a strict semantic version")
			}
		}
	}
	return v, nil
}

// Compare returns -1, 0 or 1 as a sorts before, equal to or after b by
// SemVer 2.0.0 precedence.
func Compare(a, b Version) int {
	for i := range a.core {
		if c := compareNumeric(a.core[i], b.core[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(a.pre) == 0 && len(b.pre) == 0:
		return 0
	case len(a.pre) == 0:
		return 1
	case len(b.pre) == 0:
		return -1
	}
	for i := 0; i < len(a.pre) && i < len(b.pre); i++ {
		if c := compareIdent(a.pre[i], b.pre[i]); c != 0 {
			return c
		}
	}
	return cmpInt(len(a.pre), len(b.pre))
}

func compareIdent(a, b string) int {
	an, bn := isNumeric(a), isNumeric(b)
	switch {
	case an && bn:
		return compareNumeric(a, b)
	case an:
		return -1
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

// compareNumeric compares digit strings without leading zeros.
func compareNumeric(a, b string) int {
	if c := cmpInt(len(a), len(b)); c != 0 {
		return c
	}
	return strings.Compare(a, b)
}

func cmpInt(a, b int) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func isNumeric(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return s != ""
}
