package counts

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenCreatesPrivateWALDatabase(t *testing.T) {
	d, path := openTemp(t)
	mustRecord(t, d, chk("2026-01-01", "a", "", "1.0.0"))
	for _, p := range []string{path, path + "-wal"} {
		st, err := os.Stat(p)
		if err != nil {
			t.Fatal(err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v", filepath.Base(p), st.Mode().Perm())
		}
	}
}

func TestOpenNarrowsExistingFileMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "u.db")
	if err := os.WriteFile(path, nil, 0o644); err != nil { //nolint:gosec // deliberately wide for the test
		t.Fatal(err)
	}
	d, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", st.Mode().Perm())
	}
}

func TestOpenMigrationsAreIdempotent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "u.db")
	for range 3 {
		d, err := Open(t.Context(), path)
		if err != nil {
			t.Fatal(err)
		}
		if n := count(t, d, `SELECT version FROM schema_version`); n != len(migrations) {
			t.Errorf("version %d", n)
		}
		if n := count(t, d, `SELECT COUNT(*) FROM schema_version`); n != 1 {
			t.Errorf("%d version rows", n)
		}
		if err := d.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpenFailsCleanly(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "nope", "u.db")
	d, err := Open(t.Context(), missing)
	if err == nil {
		d.Close()
		t.Fatal("expected error")
	}
	if err.Error() != "counts: open failed" {
		t.Errorf("message %q", err)
	}
	if _, serr := os.Stat(filepath.Dir(missing)); serr == nil {
		t.Error("directory was created")
	}
}

func TestOpenRejectsNewerSchema(t *testing.T) {
	d, path := openTemp(t)
	if _, err := d.sql.ExecContext(t.Context(), `UPDATE schema_version SET version = 99`); err != nil {
		t.Fatal(err)
	}
	d.Close()
	if _, err := Open(t.Context(), path); err == nil {
		t.Fatal("expected error")
	}
}

func TestErrorsAreFixedAndKeepContextCause(t *testing.T) {
	d, _ := openTemp(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := d.Record(ctx, chk("2026-01-01", "secret-instance", "secret-cluster", "1.0.0"))
	if err == nil {
		t.Fatal("expected error")
	}
	if err.Error() != "counts: record failed" {
		t.Errorf("message %q", err)
	}
	if !errors.Is(err, context.Canceled) || ErrorClass(err) != "canceled" {
		t.Errorf("cause lost: %v class %s", err, ErrorClass(err))
	}

	d.Close()
	err = d.Record(t.Context(), chk("2026-01-01", "secret-instance", "", "1.0.0"))
	if err == nil || err.Error() != "counts: record failed" || ErrorClass(err) != "store" {
		t.Errorf("closed db: %v", err)
	}
	if err := d.Rollup(t.Context(), at("2026-02-01 00:00:00")); err == nil || err.Error() != "counts: rollup failed" {
		t.Errorf("rollup: %v", err)
	}
	if _, err := d.AgentsOnDay(t.Context(), "wander", "2026-01-01"); err == nil || err.Error() != "counts: query failed" {
		t.Errorf("query: %v", err)
	}
}

// v010Rows hold one row in each table, written the way v0.1.0 stored them.
var v010Rows = []string{
	`INSERT INTO seen VALUES ('2026-01-01', 'a', '1.0.0', 'linux', 'amd64', 'server')`,
	`INSERT INTO agents VALUES ('a', '2025-12-01', '2026-01-01', '1.0.0', 'linux', 'amd64', 'server')`,
	`INSERT INTO clusters_seen VALUES ('2026-01-01', 'c', '1.0.0')`,
	`INSERT INTO clusters VALUES ('c', '2025-12-01', '2026-01-01', '1.0.0')`,
	`INSERT INTO daily_counts VALUES ('2025-12-31', '1.0.0', 'linux', 'amd64', 'server', 3, 1)`,
	`INSERT INTO cluster_daily_counts VALUES ('2025-12-31', '1.0.0', 2, 1)`,
}

// buildV010 writes a database exactly as v0.1.0 left it: only the first
// migration applied, schema_version 1, and a row in every table.
func buildV010(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "u.db")
	sdb, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatal(err)
	}
	defer sdb.Close()
	stmts := []string{
		`CREATE TABLE schema_version (version INTEGER NOT NULL) STRICT`,
		migrations[0],
		`INSERT INTO schema_version (version) VALUES (1)`,
	}
	for _, q := range append(stmts, v010Rows...) {
		if _, err := sdb.ExecContext(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func openV010(t *testing.T) *DB {
	t.Helper()
	d, err := Open(t.Context(), buildV010(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func TestOpenUpgradesV010Database(t *testing.T) {
	path := buildV010(t)
	verify := func(t *testing.T, d *DB) {
		t.Helper()
		if n := count(t, d, `SELECT version FROM schema_version`); n != len(migrations) {
			t.Errorf("version %d", n)
		}
		for table, want := range map[string]int{"seen": 1, "agents": 1, "daily_counts": 1, "clusters_seen": 1, "clusters": 1, "cluster_daily_counts": 1} {
			if n := count(t, d, `SELECT COUNT(*) FROM `+table); n != want {
				t.Errorf("%s: %d rows", table, n)
			}
		}
		for _, q := range []string{
			`SELECT COUNT(*) FROM seen WHERE product = 'wander' AND day = '2026-01-01' AND instance_id = 'a' AND version = '1.0.0'`,
			`SELECT COUNT(*) FROM agents WHERE product = 'wander' AND instance_id = 'a' AND first_seen_day = '2025-12-01' AND last_seen_day = '2026-01-01' AND role = 'server'`,
			`SELECT COUNT(*) FROM daily_counts WHERE product = 'wander' AND day = '2025-12-31' AND agents = 3 AND new_agents = 1`,
			`SELECT COUNT(*) FROM clusters WHERE cluster_id = 'c' AND first_seen_day = '2025-12-01'`,
			`SELECT COUNT(*) FROM cluster_daily_counts WHERE clusters = 2 AND new_clusters = 1`,
		} {
			if n := count(t, d, q); n != 1 {
				t.Errorf("row not preserved: %s", q)
			}
		}
	}
	d, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	verify(t, d)

	exec := func(q string) error {
		_, err := d.sql.ExecContext(t.Context(), q)
		return err
	}
	// New keys: the same ID under another product is fine, a duplicate within
	// a product is not.
	for _, q := range []string{
		`INSERT INTO seen VALUES ('2026-01-01', 'ramble', 'a', '1.0.0', 'linux', 'amd64', 'server')`,
		`INSERT INTO agents VALUES ('ramble', 'a', '2026-01-01', '2026-01-01', '1.0.0', 'linux', 'amd64', 'server')`,
		`INSERT INTO daily_counts VALUES ('2025-12-31', 'ramble', '1.0.0', 'linux', 'amd64', 'server', 1, 1)`,
	} {
		if err := exec(q); err != nil {
			t.Errorf("%s: %v", q, err)
		}
	}
	for _, q := range []string{
		`INSERT INTO seen VALUES ('2026-01-01', 'wander', 'a', '1.0.0', 'linux', 'amd64', 'server')`,
		`INSERT INTO agents VALUES ('wander', 'a', '2026-01-01', '2026-01-01', '1.0.0', 'linux', 'amd64', 'server')`,
		`INSERT INTO daily_counts VALUES ('2025-12-31', 'wander', '1.0.0', 'linux', 'amd64', 'server', 1, 1)`,
	} {
		if err := exec(q); err == nil {
			t.Errorf("duplicate accepted: %s", q)
		}
	}
	// STRICT survives the rebuild.
	for _, table := range []string{"seen", "agents", "daily_counts"} {
		if n := count(t, d, `SELECT strict FROM pragma_table_list WHERE name = ?`, table); n != 1 {
			t.Errorf("%s is no longer strict", table)
		}
	}
	if err := exec(`INSERT INTO agents (instance_id, first_seen_day, last_seen_day, version, os, arch, role) VALUES ('z', 'd', 'd', 'v', 'o', 'a', 'r')`); err == nil {
		t.Error("product has a default")
	}
	if err := exec(`DELETE FROM seen WHERE product = 'ramble'`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM agents WHERE product = 'ramble'`); err != nil {
		t.Fatal(err)
	}
	if err := exec(`DELETE FROM daily_counts WHERE product = 'ramble'`); err != nil {
		t.Fatal(err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	d2, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	verify(t, d2)
}
