// Package counts stores the aggregate figures behind the update-check
// counter in SQLite.
//
// Two design choices are worth knowing before reading the schema.
//
// New agents per day are a column (new_agents) on daily_counts rather than a
// table of their own, so they can be split by version, OS, architecture and
// role exactly like the agent counts. cluster_daily_counts carries
// new_clusters the same way. An agent that upgrades during a day is counted
// under each version it reported, so summing new_agents across versions can
// exceed the number of distinct new agents by those upgraders.
//
// The agents table keeps the version, OS, architecture and role of the
// agent's most recent check, and clusters keeps the latest version. This is
// the one addition to the bare column lists: summing daily_counts over 30
// days counts an agent once per day it reported, so distinct 30-day activity
// split by version needs a per-agent attribute. The attributes are not
// identifying, live in a row that already exists and are deleted by the same
// 30-day rule. No table holds both an instance_id and a cluster_id, so an
// agent can never be tied to a cluster.
//
// Product separates installations: every agent table carries it and an
// instance_id is only unique within one product, so the same value under two
// products is two agents. The cluster tables are Wander only. No table links
// products to each other or to clusters.
//
// Active means last seen on or after the day 30 days before today (31
// calendar days including today), the same boundary the retention delete
// uses. An agent that comes back after
// more than 30 days has been deleted and counts as new again.
//
// Figures for today appear only after the next day's rollup; the metrics
// readers deliberately do not look at the live seen tables.
package counts

import (
	"context"
	"database/sql"
	"errors"
	"net/url"
	"os"
	"path/filepath"

	"github.com/open-wander/updates/internal/service"

	_ "modernc.org/sqlite" // pure-Go driver, so the service builds with CGO_ENABLED=0
)

var _ service.Counter = (*DB)(nil)

// opError never carries driver text, which can quote the values it was given.
// The cause stays reachable through Unwrap for errors.Is on context errors.
type opError struct {
	op    string
	cause error
}

func (e *opError) Error() string { return "counts: " + e.op + " failed" }
func (e *opError) Unwrap() error { return e.cause }

// ErrorClass names the kind of failure without calling err.Error().
func ErrorClass(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	default:
		return "store"
	}
}

// DB is the counter store. A single connection serialises all access, which
// is plenty at this volume and avoids lock contention between writers.
type DB struct {
	sql *sql.DB
}

// migrations are applied in order; the schema_version row records how many
// have run. Append only: never edit an applied entry.
var migrations = []string{
	`CREATE TABLE seen (
		day TEXT NOT NULL,
		instance_id TEXT NOT NULL,
		version TEXT NOT NULL,
		os TEXT NOT NULL,
		arch TEXT NOT NULL,
		role TEXT NOT NULL,
		UNIQUE (day, instance_id, version, os, arch, role)
	) STRICT;
	CREATE TABLE agents (
		instance_id TEXT NOT NULL PRIMARY KEY,
		first_seen_day TEXT NOT NULL,
		last_seen_day TEXT NOT NULL,
		version TEXT NOT NULL,
		os TEXT NOT NULL,
		arch TEXT NOT NULL,
		role TEXT NOT NULL
	) STRICT;
	CREATE TABLE clusters_seen (
		day TEXT NOT NULL,
		cluster_id TEXT NOT NULL,
		version TEXT NOT NULL,
		UNIQUE (day, cluster_id, version)
	) STRICT;
	CREATE TABLE clusters (
		cluster_id TEXT NOT NULL PRIMARY KEY,
		first_seen_day TEXT NOT NULL,
		last_seen_day TEXT NOT NULL,
		version TEXT NOT NULL
	) STRICT;
	CREATE TABLE daily_counts (
		day TEXT NOT NULL,
		version TEXT NOT NULL,
		os TEXT NOT NULL,
		arch TEXT NOT NULL,
		role TEXT NOT NULL,
		agents INTEGER NOT NULL,
		new_agents INTEGER NOT NULL,
		PRIMARY KEY (day, version, os, arch, role)
	) STRICT;
	CREATE TABLE cluster_daily_counts (
		day TEXT NOT NULL,
		version TEXT NOT NULL,
		clusters INTEGER NOT NULL,
		new_clusters INTEGER NOT NULL,
		PRIMARY KEY (day, version)
	) STRICT;`,
	// Adds product to the agent tables. SQLite cannot alter keys, so each table
	// is rebuilt. Existing rows predate Ramble and become wander. There is no
	// default, so a missing product fails loudly, and no CHECK, so a new
	// product needs no rebuild; Record validates it.
	`CREATE TABLE seen_new (
		day TEXT NOT NULL,
		product TEXT NOT NULL,
		instance_id TEXT NOT NULL,
		version TEXT NOT NULL,
		os TEXT NOT NULL,
		arch TEXT NOT NULL,
		role TEXT NOT NULL,
		UNIQUE (day, product, instance_id, version, os, arch, role)
	) STRICT;
	INSERT INTO seen_new (day, product, instance_id, version, os, arch, role)
		SELECT day, 'wander', instance_id, version, os, arch, role FROM seen;
	DROP TABLE seen;
	ALTER TABLE seen_new RENAME TO seen;
	CREATE TABLE agents_new (
		product TEXT NOT NULL,
		instance_id TEXT NOT NULL,
		first_seen_day TEXT NOT NULL,
		last_seen_day TEXT NOT NULL,
		version TEXT NOT NULL,
		os TEXT NOT NULL,
		arch TEXT NOT NULL,
		role TEXT NOT NULL,
		PRIMARY KEY (product, instance_id)
	) STRICT;
	INSERT INTO agents_new (product, instance_id, first_seen_day, last_seen_day, version, os, arch, role)
		SELECT 'wander', instance_id, first_seen_day, last_seen_day, version, os, arch, role FROM agents;
	DROP TABLE agents;
	ALTER TABLE agents_new RENAME TO agents;
	CREATE TABLE daily_counts_new (
		day TEXT NOT NULL,
		product TEXT NOT NULL,
		version TEXT NOT NULL,
		os TEXT NOT NULL,
		arch TEXT NOT NULL,
		role TEXT NOT NULL,
		agents INTEGER NOT NULL,
		new_agents INTEGER NOT NULL,
		PRIMARY KEY (day, product, version, os, arch, role)
	) STRICT;
	INSERT INTO daily_counts_new (day, product, version, os, arch, role, agents, new_agents)
		SELECT day, 'wander', version, os, arch, role, agents, new_agents FROM daily_counts;
	DROP TABLE daily_counts;
	ALTER TABLE daily_counts_new RENAME TO daily_counts;`,
}

// Open creates or migrates the database at path. The directory must already
// exist. The file is created with mode 0600, and SQLite gives the -wal and
// -shm files the same mode.
func Open(ctx context.Context, path string) (*DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, &opError{"open", err}
	}
	if st, err := os.Stat(filepath.Dir(abs)); err != nil || !st.IsDir() {
		if err == nil {
			err = os.ErrNotExist
		}
		return nil, &opError{"open", err}
	}
	// Pre-create so the mode is ours, then chmod because the file may already
	// exist with a wider mode.
	f, err := os.OpenFile(filepath.Clean(abs), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, &opError{"open", err}
	}
	if err := f.Close(); err != nil {
		return nil, &opError{"open", err}
	}
	if err := os.Chmod(abs, 0o600); err != nil {
		return nil, &opError{"open", err}
	}

	// immediate transactions take the write lock up front, so a read followed
	// by a write cannot fail with SQLITE_BUSY halfway through.
	dsn := "file:" + (&url.URL{Path: abs}).EscapedPath() +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_txlock=immediate"
	sdb, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, &opError{"open", err}
	}
	sdb.SetMaxOpenConns(1)
	d := &DB{sql: sdb}
	if err := d.init(ctx); err != nil {
		_ = sdb.Close()
		return nil, &opError{"open", err}
	}
	return d, nil
}

func (d *DB) init(ctx context.Context) error {
	if err := d.sql.PingContext(ctx); err != nil {
		return err
	}
	var mode string
	if err := d.sql.QueryRowContext(ctx, `PRAGMA journal_mode`).Scan(&mode); err != nil {
		return err
	}
	if mode != "wal" {
		return errors.New("journal mode is not wal")
	}
	return d.migrate(ctx)
}

func (d *DB) migrate(ctx context.Context) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_version (version INTEGER NOT NULL) STRICT`); err != nil {
		return err
	}
	var have int
	err = tx.QueryRowContext(ctx, `SELECT version FROM schema_version`).Scan(&have)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_version (version) VALUES (0)`); err != nil {
			return err
		}
	case err != nil:
		return err
	}
	if have > len(migrations) {
		return errors.New("database schema is newer than this build")
	}
	for _, m := range migrations[have:] {
		if _, err := tx.ExecContext(ctx, m); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE schema_version SET version = ?`, len(migrations)); err != nil {
		return err
	}
	return tx.Commit()
}

// Close releases the database. Stop the rollup runner first.
func (d *DB) Close() error {
	if err := d.sql.Close(); err != nil {
		return &opError{"close", err}
	}
	return nil
}
