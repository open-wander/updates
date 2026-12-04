package counts

import (
	"context"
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
	if _, err := d.AgentsOnDay(t.Context(), "2026-01-01"); err == nil || err.Error() != "counts: query failed" {
		t.Errorf("query: %v", err)
	}
}
