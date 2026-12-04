package service

import (
	"context"
	"errors"
)

// Check is one validated update check, reduced to what may be counted. Day is
// the only time value: the UTC date, never a timestamp.
type Check struct {
	Day        string // UTC, YYYY-MM-DD
	Product    string // "wander" or "ramble"
	Version    string // leading "v" removed, strict semver
	OS         string
	Arch       string
	Role       string
	InstanceID string // empty when the agent sent none
	ClusterID  string // empty when absent; only ever set with Role "server" and Product "wander"
}

// Counter records checks. Record must be safe for concurrent use.
//
// A Check may carry both InstanceID and ClusterID, but an implementation must
// keep them in separate tables (agents seen per day, clusters seen per day)
// and must never keep a row or log line that links the two. Otherwise a
// cluster could be tied back to its members.
type Counter interface {
	Record(ctx context.Context, c Check) error
}

// NopCounter counts nothing.
type NopCounter struct{}

func (NopCounter) Record(context.Context, Check) error { return nil }

// countErrorClass names the kind of failure without ever calling err.Error():
// a storage error may quote the values it was given.
func countErrorClass(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "store"
	}
}
