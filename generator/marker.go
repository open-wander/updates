package generator

import (
	"errors"
	"slices"
	"strings"

	"github.com/open-wander/updates/productfile"
)

const markerPrefix = "Components: "

// parseMarker reads the Components marker from an advisory description.
//
// exclude is true for a line that is exactly "Components: none". A marker that
// cannot be used (unknown or duplicate value, empty list, several marker
// lines) returns an error and nil components, which means the whole product.
// That is the safe direction: the advisory stays visible. A line that does not
// start with the exact prefix is not a marker.
func parseMarker(product, description string) (components []string, exclude bool, err error) {
	var lines []string
	for _, l := range strings.Split(description, "\n") {
		l = strings.TrimSuffix(l, "\r")
		if strings.HasPrefix(l, markerPrefix) {
			lines = append(lines, strings.TrimPrefix(l, markerPrefix))
		}
	}
	switch len(lines) {
	case 0:
		return nil, false, nil
	case 1:
	default:
		return nil, false, errors.New("more than one Components line")
	}
	if lines[0] == "none" {
		return nil, true, nil
	}
	allowed := productfile.Components[product]
	var out []string
	for item := range strings.SplitSeq(lines[0], ",") {
		item = strings.TrimSpace(item)
		if !slices.Contains(allowed, item) || slices.Contains(out, item) {
			return nil, false, errors.New("unknown, empty or duplicate component")
		}
		out = append(out, item)
	}
	return out, false, nil
}
