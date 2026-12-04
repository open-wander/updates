package counts

import (
	"context"
	"time"
)

// AgentCount is an aggregate: no identifier is ever returned.
type AgentCount struct {
	Version, OS, Arch, Role string
	Agents, NewAgents       int64
}

// ClusterCount is an aggregate: no identifier is ever returned.
type ClusterCount struct {
	Version     string
	Clusters    int64
	NewClusters int64
}

// AgentsOnDay returns one product's rolled-up agent counts for a past UTC day
// (YYYY-MM-DD), sorted by version, OS, architecture and role.
func (d *DB) AgentsOnDay(ctx context.Context, product, day string) ([]AgentCount, error) {
	rows, err := d.sql.QueryContext(ctx, `
SELECT version, os, arch, role, agents, new_agents FROM daily_counts
WHERE product = ? AND day = ? ORDER BY version, os, arch, role`, product, day)
	return scanAgents(rows, err, true)
}

// ClustersOnDay returns the rolled-up cluster counts for a past UTC day.
func (d *DB) ClustersOnDay(ctx context.Context, day string) ([]ClusterCount, error) {
	rows, err := d.sql.QueryContext(ctx, `
SELECT version, clusters, new_clusters FROM cluster_daily_counts
WHERE day = ? ORDER BY version`, day)
	return scanClusters(rows, err, true)
}

// ActiveAgents counts one product's distinct agents last seen on or after the day 30 days
// before today, split by their latest version, OS, architecture and role.
// NewAgents is not filled.
func (d *DB) ActiveAgents(ctx context.Context, product string, now time.Time) ([]AgentCount, error) {
	rows, err := d.sql.QueryContext(ctx, `
SELECT version, os, arch, role, COUNT(*) FROM agents
WHERE product = ? AND last_seen_day >= ?
GROUP BY version, os, arch, role ORDER BY version, os, arch, role`, product, cutoffsAt(now).activity)
	return scanAgents(rows, err, false)
}

// ActiveClusters counts distinct clusters last seen on or after the day 30
// days before today, split by their latest version.
func (d *DB) ActiveClusters(ctx context.Context, now time.Time) ([]ClusterCount, error) {
	rows, err := d.sql.QueryContext(ctx, `
SELECT version, COUNT(*) FROM clusters
WHERE last_seen_day >= ?
GROUP BY version ORDER BY version`, cutoffsAt(now).activity)
	return scanClusters(rows, err, false)
}

type rowScanner interface {
	Next() bool
	Scan(...any) error
	Err() error
	Close() error
}

func scanAgents(rows rowScanner, err error, withNew bool) ([]AgentCount, error) {
	if err != nil {
		return nil, &opError{"query", err}
	}
	defer rows.Close()
	var out []AgentCount
	for rows.Next() {
		var a AgentCount
		dest := []any{&a.Version, &a.OS, &a.Arch, &a.Role, &a.Agents}
		if withNew {
			dest = append(dest, &a.NewAgents)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, &opError{"query", err}
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, &opError{"query", err}
	}
	return out, nil
}

func scanClusters(rows rowScanner, err error, withNew bool) ([]ClusterCount, error) {
	if err != nil {
		return nil, &opError{"query", err}
	}
	defer rows.Close()
	var out []ClusterCount
	for rows.Next() {
		var c ClusterCount
		dest := []any{&c.Version, &c.Clusters}
		if withNew {
			dest = append(dest, &c.NewClusters)
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, &opError{"query", err}
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, &opError{"query", err}
	}
	return out, nil
}
