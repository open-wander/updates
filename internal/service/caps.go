package service

import "sync"

const (
	capVersions = "versions"
	capRequests = "requests"
)

// dailyCaps bounds what a flood of forged checks can add to the counts in one
// UTC day. Everything resets when the day changes. Budget is reserved at
// admission and not refunded if the counter then fails.
type dailyCaps struct {
	mu          sync.Mutex
	maxVersions int
	maxRequests int

	day      string
	versions map[string]struct{}
	requests int
	logged   map[string]bool
}

func newDailyCaps() *dailyCaps {
	return &dailyCaps{maxVersions: 256, maxRequests: 1_000_000}
}

// admit decides whether a counted request may proceed. The reset, the check
// and the update share one critical section so concurrent requests cannot
// overshoot a cap or both report being first to hit it. first is true only
// for the first refusal of a cap on the current day.
func (c *dailyCaps) admit(day, version string) (ok bool, hit string, first bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if day != c.day || c.versions == nil {
		c.day = day
		c.versions = map[string]struct{}{}
		c.requests = 0
		c.logged = map[string]bool{}
	}
	refuse := func(name string) (bool, string, bool) {
		first := !c.logged[name]
		c.logged[name] = true
		return false, name, first
	}
	if c.requests >= c.maxRequests {
		return refuse(capRequests)
	}
	if _, known := c.versions[version]; !known && len(c.versions) >= c.maxVersions {
		return refuse(capVersions)
	}
	c.versions[version] = struct{}{}
	c.requests++
	return true, "", false
}
