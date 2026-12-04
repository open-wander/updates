package counts

import (
	"context"
	"errors"

	"github.com/open-wander/updates/internal/service"
	"github.com/open-wander/updates/productfile"
)

// wanderProduct is the only product with clusters.
const wanderProduct = "wander"

var errProduct = errors.New("unknown product")

// Record counts one check. Agent and cluster rows go to separate tables in one
// transaction and nothing links them.
func (d *DB) Record(ctx context.Context, c service.Check) error {
	if c.InstanceID == "" && c.ClusterID == "" {
		return nil
	}
	// Validated here rather than by a CHECK so a new product needs no table
	// rebuild. The error is fixed text and never carries the value.
	if _, ok := productfile.Components[c.Product]; !ok {
		return &opError{"record", errProduct}
	}
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return &opError{"record", err}
	}
	defer func() { _ = tx.Rollback() }()

	if c.InstanceID != "" {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO seen (day, product, instance_id, version, os, arch, role) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			c.Day, c.Product, c.InstanceID, c.Version, c.OS, c.Arch, c.Role); err != nil {
			return &opError{"record", err}
		}
		// Attributes follow the latest day; within a day the last write wins.
		// SET expressions read the old row, so last_seen_day is compared
		// before it is raised.
		if _, err := tx.ExecContext(ctx, `
INSERT INTO agents (product, instance_id, first_seen_day, last_seen_day, version, os, arch, role)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (product, instance_id) DO UPDATE SET
	first_seen_day = min(first_seen_day, excluded.first_seen_day),
	version = CASE WHEN excluded.last_seen_day >= last_seen_day THEN excluded.version ELSE version END,
	os      = CASE WHEN excluded.last_seen_day >= last_seen_day THEN excluded.os      ELSE os      END,
	arch    = CASE WHEN excluded.last_seen_day >= last_seen_day THEN excluded.arch    ELSE arch    END,
	role    = CASE WHEN excluded.last_seen_day >= last_seen_day THEN excluded.role    ELSE role    END,
	last_seen_day = max(last_seen_day, excluded.last_seen_day)`,
			c.Product, c.InstanceID, c.Day, c.Day, c.Version, c.OS, c.Arch, c.Role); err != nil {
			return &opError{"record", err}
		}
	}
	// Clusters are Wander only; a Ramble check can never write cluster rows.
	if c.ClusterID != "" && c.Product == wanderProduct {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO clusters_seen (day, cluster_id, version) VALUES (?, ?, ?)`,
			c.Day, c.ClusterID, c.Version); err != nil {
			return &opError{"record", err}
		}
		if _, err := tx.ExecContext(ctx, `
INSERT INTO clusters (cluster_id, first_seen_day, last_seen_day, version)
VALUES (?, ?, ?, ?)
ON CONFLICT (cluster_id) DO UPDATE SET
	first_seen_day = min(first_seen_day, excluded.first_seen_day),
	version = CASE WHEN excluded.last_seen_day >= last_seen_day THEN excluded.version ELSE version END,
	last_seen_day = max(last_seen_day, excluded.last_seen_day)`,
			c.ClusterID, c.Day, c.Day, c.Version); err != nil {
			return &opError{"record", err}
		}
	}
	if err := tx.Commit(); err != nil {
		return &opError{"record", err}
	}
	return nil
}
