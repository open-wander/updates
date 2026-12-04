package counts

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/open-wander/updates/internal/service"
)

func openTemp(t *testing.T) (*DB, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "updates.db")
	d, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	return d, path
}

func chk(day, id, cluster, version string) service.Check {
	return chkProduct("wander", day, id, cluster, version)
}

func chkProduct(product, day, id, cluster, version string) service.Check {
	return service.Check{Day: day, Product: product, Version: version, OS: "linux", Arch: "amd64", Role: "server", InstanceID: id, ClusterID: cluster}
}

func mustRecord(t *testing.T, d *DB, c service.Check) {
	t.Helper()
	if err := d.Record(t.Context(), c); err != nil {
		t.Fatal(err)
	}
}

func count(t *testing.T, d *DB, q string, args ...any) int {
	t.Helper()
	var n int
	if err := d.sql.QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func at(s string) time.Time {
	tm, err := time.Parse(time.DateTime, s)
	if err != nil {
		panic(err)
	}
	return tm
}
