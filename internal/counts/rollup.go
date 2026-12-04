package counts

import (
	"context"
	"log/slog"
	"time"
)

// cutoffs are computed in Go from the injected clock, never from SQLite's own,
// so tests are deterministic.
type cutoffs struct {
	today    string // rows before this day are rolled up
	activity string // agents and clusters last seen before this are deleted
	counts   string // daily counts before this are deleted
}

func cutoffsAt(now time.Time) cutoffs {
	n := now.UTC()
	return cutoffs{
		today:    n.Format(time.DateOnly),
		activity: n.AddDate(0, 0, -30).Format(time.DateOnly),
		counts:   monthsBefore(n, 13).Format(time.DateOnly),
	}
}

// monthsBefore clamps to the end of a shorter month. AddDate would overflow
// 31 March minus 13 months into early March of the earlier year, keeping less
// history than promised.
func monthsBefore(t time.Time, months int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m-time.Month(months), 1, 0, 0, 0, 0, time.UTC)
	last := first.AddDate(0, 1, -1).Day()
	return time.Date(first.Year(), first.Month(), min(d, last), 0, 0, 0, 0, time.UTC)
}

// Rollup turns every day before today into daily counts and deletes that
// day's source rows, one transaction per day, then applies retention.
// Retention runs last so new-agent joins for days after a long outage still
// find the agents rows they need.
//
// A check stamped with day D can land just after D was rolled up. The counts
// are therefore added to any existing row rather than replacing it. An agent
// seen both before and after the cut is counted twice for that day; that is
// accepted over losing the late rows.
func (d *DB) Rollup(ctx context.Context, now time.Time) error {
	c := cutoffsAt(now)
	days, err := d.pendingDays(ctx, c.today)
	if err != nil {
		return &opError{"rollup", err}
	}
	for _, day := range days {
		if err := d.rollupDay(ctx, day); err != nil {
			return &opError{"rollup", err}
		}
	}
	if err := d.retain(ctx, c); err != nil {
		return &opError{"rollup", err}
	}
	return nil
}

func (d *DB) pendingDays(ctx context.Context, today string) ([]string, error) {
	rows, err := d.sql.QueryContext(ctx,
		`SELECT day FROM seen WHERE day < ? UNION SELECT day FROM clusters_seen WHERE day < ? ORDER BY day`,
		today, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var days []string
	for rows.Next() {
		var day string
		if err := rows.Scan(&day); err != nil {
			return nil, err
		}
		days = append(days, day)
	}
	return days, rows.Err()
}

func (d *DB) rollupDay(ctx context.Context, day string) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// The joins stay within the agent tables and within the cluster tables.
	stmts := []string{`
INSERT INTO daily_counts (day, product, version, os, arch, role, agents, new_agents)
SELECT s.day, s.product, s.version, s.os, s.arch, s.role,
	COUNT(DISTINCT s.instance_id),
	COUNT(DISTINCT CASE WHEN a.first_seen_day = s.day THEN s.instance_id END)
FROM seen s LEFT JOIN agents a ON a.product = s.product AND a.instance_id = s.instance_id
WHERE s.day = ?
GROUP BY s.day, s.product, s.version, s.os, s.arch, s.role
ON CONFLICT (day, product, version, os, arch, role) DO UPDATE SET
	agents = agents + excluded.agents,
	new_agents = new_agents + excluded.new_agents`, `
INSERT INTO cluster_daily_counts (day, version, clusters, new_clusters)
SELECT s.day, s.version,
	COUNT(DISTINCT s.cluster_id),
	COUNT(DISTINCT CASE WHEN c.first_seen_day = s.day THEN s.cluster_id END)
FROM clusters_seen s LEFT JOIN clusters c ON c.cluster_id = s.cluster_id
WHERE s.day = ?
GROUP BY s.day, s.version
ON CONFLICT (day, version) DO UPDATE SET
	clusters = clusters + excluded.clusters,
	new_clusters = new_clusters + excluded.new_clusters`,
		`DELETE FROM seen WHERE day = ?`,
		`DELETE FROM clusters_seen WHERE day = ?`,
	}
	for _, q := range stmts {
		if _, err := tx.ExecContext(ctx, q, day); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (d *DB) retain(ctx context.Context, c cutoffs) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, q := range []struct{ sql, arg string }{
		{`DELETE FROM agents WHERE last_seen_day < ?`, c.activity},
		{`DELETE FROM clusters WHERE last_seen_day < ?`, c.activity},
		{`DELETE FROM daily_counts WHERE day < ?`, c.counts},
		{`DELETE FROM cluster_daily_counts WHERE day < ?`, c.counts},
	} {
		if _, err := tx.ExecContext(ctx, q.sql, q.arg); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Run rolls up once at start, so a restart after an outage catches up at
// once, then on every tick until ctx is done. Errors log a fixed message and
// the error class only. Callers must wait for Run to return before Close.
func (d *DB) Run(ctx context.Context, ticks <-chan time.Time, now func() time.Time, logger *slog.Logger) {
	roll := func() {
		if err := d.Rollup(ctx, now()); err != nil && ctx.Err() == nil {
			logger.Error("rollup failed", "class", ErrorClass(err))
		}
	}
	roll()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticks:
			roll()
		}
	}
}
