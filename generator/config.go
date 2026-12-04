package generator

import (
	"errors"
	"strings"

	"github.com/open-wander/updates/internal/semver"
)

// Config describes where a product's releases and advisories live. The product
// list itself comes from productfile.Components; a test keeps the two in step.
type Config struct {
	Product string
	// Repo is the GitHub repository as owner/name.
	Repo string
	// TagPrefix is what precedes the version in a release tag. Wander shares
	// its repository with other tooling, so its tags carry a product prefix.
	TagPrefix string
	// GoPackage is the package name a repository advisory uses for this
	// product. It selects the vulnerability entries that apply, because one
	// advisory can list several packages.
	GoPackage string
}

// Configs holds the settings for every product, keyed by product name.
var Configs = map[string]Config{
	"wander": {Product: "wander", Repo: "open-wander/wander", TagPrefix: "wander-v", GoPackage: "github.com/open-wander/wander"},
	"ramble": {Product: "ramble", Repo: "open-wander/ramble", TagPrefix: "v", GoPackage: "github.com/open-wander/ramble"},
}

func (c Config) repoURL() string { return "https://github.com/" + c.Repo + "/" }

// stripPrefix removes the tag prefix if present, otherwise one leading "v",
// never both. Advisory ranges are written either way in practice.
func stripPrefix(c Config, s string) string {
	if rest, ok := strings.CutPrefix(s, c.TagPrefix); ok {
		return rest
	}
	return strings.TrimPrefix(s, "v")
}

// normaliseVersion turns a tag or a range version into a strict semantic
// version. The error never repeats the input.
func normaliseVersion(c Config, s string) (string, error) {
	v := stripPrefix(c, s)
	if _, err := semver.Parse(v); err != nil {
		return "", errors.New("not a strict semantic version")
	}
	return v, nil
}
