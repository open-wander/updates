package generator

import (
	"errors"
	"strings"

	"github.com/open-wander/updates/internal/semver"
)

// bound is one side of a range such as ">= 1.0.0".
type bound struct {
	op string
	v  semver.Version
	s  string
}

func parseBound(c Config, part string) (bound, error) {
	part = strings.TrimSpace(part)
	// Longer operators first, so "<=" is not read as "<".
	for _, op := range []string{"<=", ">=", "<", "="} {
		rest, ok := strings.CutPrefix(part, op)
		if !ok {
			continue
		}
		s, err := normaliseVersion(c, strings.TrimSpace(rest))
		if err != nil {
			return bound{}, err
		}
		v, _ := semver.Parse(s)
		return bound{op: op, v: v, s: s}, nil
	}
	return bound{}, errors.New("unsupported form")
}

// parseRange returns the introduced version for a vulnerable_version_range.
// The upper bound is checked but never used: a range's upper bound is not the
// release that fixes the problem, and patched_versions says that instead.
func parseRange(c Config, r string) (string, error) {
	parts := strings.Split(r, ",")
	switch len(parts) {
	case 1:
		b, err := parseBound(c, parts[0])
		if err != nil {
			return "", err
		}
		if b.op == ">=" || b.op == "=" {
			return b.s, nil
		}
		return "0.0.0", nil
	case 2:
		lo, err := parseBound(c, parts[0])
		if err != nil {
			return "", err
		}
		hi, err := parseBound(c, parts[1])
		if err != nil {
			return "", err
		}
		if lo.op != ">=" || (hi.op != "<" && hi.op != "<=") {
			return "", errors.New("unsupported form")
		}
		// An upper bound below the lower one, or equal to it when exclusive,
		// is an empty range and almost certainly a typo.
		cmp := semver.Compare(hi.v, lo.v)
		if cmp < 0 || (cmp == 0 && hi.op == "<") {
			return "", errors.New("unsupported form")
		}
		return lo.s, nil
	}
	return "", errors.New("unsupported form")
}
