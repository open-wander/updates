package counts

import (
	"sync"
	"testing"

	"github.com/open-wander/updates/internal/service"
)

func TestRecord(t *testing.T) {
	tests := []struct {
		name                                 string
		checks                               []service.Check
		seen, agents, clustersSeen, clusters int
	}{
		{"nothing to count", []service.Check{chk("2026-01-01", "", "", "1.0.0")}, 0, 0, 0, 0},
		{"agent only", []service.Check{chk("2026-01-01", "a", "", "1.0.0")}, 1, 1, 0, 0},
		{"cluster only", []service.Check{chk("2026-01-01", "", "c", "1.0.0")}, 0, 0, 1, 1},
		{"both", []service.Check{chk("2026-01-01", "a", "c", "1.0.0")}, 1, 1, 1, 1},
		{"duplicate same day", []service.Check{
			chk("2026-01-01", "a", "c", "1.0.0"), chk("2026-01-01", "a", "c", "1.0.0")}, 1, 1, 1, 1},
		{"upgrade within a day", []service.Check{
			chk("2026-01-01", "a", "c", "1.0.0"), chk("2026-01-01", "a", "c", "1.1.0")}, 2, 1, 2, 1},
		{"next day", []service.Check{
			chk("2026-01-01", "a", "c", "1.0.0"), chk("2026-01-02", "a", "c", "1.0.0")}, 2, 1, 2, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, _ := openTemp(t)
			for _, c := range tt.checks {
				mustRecord(t, d, c)
			}
			for table, want := range map[string]int{"seen": tt.seen, "agents": tt.agents, "clusters_seen": tt.clustersSeen, "clusters": tt.clusters} {
				if got := count(t, d, `SELECT COUNT(*) FROM `+table); got != want {
					t.Errorf("%s: %d, want %d", table, got, want)
				}
			}
		})
	}
}

func TestRecordKeepsFirstDayAndLatestAttributes(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chk("2026-01-05", "a", "c", "1.1.0"))
	mustRecord(t, d, chk("2026-01-03", "a", "c", "1.0.0")) // late, older day
	var first, last, version string
	row := d.sql.QueryRowContext(t.Context(), `SELECT first_seen_day, last_seen_day, version FROM agents`)
	if err := row.Scan(&first, &last, &version); err != nil {
		t.Fatal(err)
	}
	if first != "2026-01-03" || last != "2026-01-05" || version != "1.1.0" {
		t.Errorf("agents: %s %s %s", first, last, version)
	}
	row = d.sql.QueryRowContext(t.Context(), `SELECT first_seen_day, last_seen_day, version FROM clusters`)
	if err := row.Scan(&first, &last, &version); err != nil {
		t.Fatal(err)
	}
	if first != "2026-01-03" || last != "2026-01-05" || version != "1.1.0" {
		t.Errorf("clusters: %s %s %s", first, last, version)
	}
	mustRecord(t, d, chk("2026-01-05", "a", "c", "1.2.0")) // same day, last write wins
	if v := count(t, d, `SELECT COUNT(*) FROM agents WHERE version = '1.2.0'`); v != 1 {
		t.Error("same-day write did not win")
	}
}

func TestRecordConcurrent(t *testing.T) {
	d, _ := openTemp(t)
	const workers, each = 16, 50
	var wg sync.WaitGroup
	errs := make(chan error, workers*each)
	for w := range workers {
		wg.Go(func() {
			for i := range each {
				id := string(rune('A'+w)) + "-" + string(rune('a'+i%26)) // overlaps across i
				errs <- d.Record(t.Context(), chk("2026-01-01", id, "", "1.0.0"))
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	// each worker uses 26 distinct ids (50 records, i%26 repeats)
	if got := count(t, d, `SELECT COUNT(*) FROM seen`); got != workers*26 {
		t.Errorf("seen %d, want %d", got, workers*26)
	}
	if got := count(t, d, `SELECT COUNT(*) FROM agents`); got != workers*26 {
		t.Errorf("agents %d", got)
	}
}

func TestRestartKeepsData(t *testing.T) {
	d, path := openTemp(t)
	mustRecord(t, d, chk("2026-01-01", "a", "c", "1.0.0"))
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d2, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	if count(t, d2, `SELECT COUNT(*) FROM seen`) != 1 || count(t, d2, `SELECT COUNT(*) FROM clusters`) != 1 {
		t.Error("data lost across reopen")
	}
}

// The service restarts on every deploy, so rows recorded before a restart
// must still be rolled up afterwards, and an agent seen before the restart
// must not count as new again.
func TestRollupAcrossRestart(t *testing.T) {
	d, path := openTemp(t)
	mustRecord(t, d, chk("2026-05-01", "a", "X", "1.0.0"))
	mustRecord(t, d, chk("2026-05-01", "b", "X", "1.0.0"))
	if err := d.Rollup(t.Context(), at("2026-05-02 00:30:00")); err != nil {
		t.Fatal(err)
	}
	mustRecord(t, d, chk("2026-05-02", "a", "X", "1.0.0")) // returning
	mustRecord(t, d, chk("2026-05-02", "c", "Y", "1.0.0")) // new before the restart
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	d2, err := Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer d2.Close()
	mustRecord(t, d2, chk("2026-05-02", "d", "Y", "1.0.0")) // new after the restart
	mustRecord(t, d2, chk("2026-05-02", "b", "X", "1.0.0")) // returning, after the restart
	if err := d2.Rollup(t.Context(), at("2026-05-03 00:30:00")); err != nil {
		t.Fatal(err)
	}

	day1, err := d2.AgentsOnDay(t.Context(), "wander", "2026-05-01")
	if err != nil {
		t.Fatal(err)
	}
	if want := []AgentCount{{"1.0.0", "linux", "amd64", "server", 2, 2}}; !equal(day1, want) {
		t.Errorf("day 1 agents after restart: %+v, want %+v", day1, want)
	}
	day2, err := d2.AgentsOnDay(t.Context(), "wander", "2026-05-02")
	if err != nil {
		t.Fatal(err)
	}
	if want := []AgentCount{{"1.0.0", "linux", "amd64", "server", 4, 2}}; !equal(day2, want) {
		t.Errorf("day 2 agents: %+v, want %+v", day2, want)
	}
	clusters, err := d2.ClustersOnDay(t.Context(), "2026-05-02")
	if err != nil {
		t.Fatal(err)
	}
	if want := []ClusterCount{{"1.0.0", 2, 1}}; !equal(clusters, want) {
		t.Errorf("day 2 clusters: %+v, want %+v", clusters, want)
	}
	if n := count(t, d2, `SELECT COUNT(*) FROM seen`) + count(t, d2, `SELECT COUNT(*) FROM clusters_seen`); n != 0 {
		t.Errorf("%d source rows remain after the rollup", n)
	}
}

func TestRecordKeepsProductsApart(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chkProduct("wander", "2026-01-01", "same", "", "1.0.0"))
	mustRecord(t, d, chkProduct("ramble", "2026-01-01", "same", "", "0.1.0"))
	if n := count(t, d, `SELECT COUNT(*) FROM agents`); n != 2 {
		t.Errorf("agents %d", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM seen`); n != 2 {
		t.Errorf("seen %d", n)
	}
}

func TestRecordRejectsBadProduct(t *testing.T) {
	for _, product := range []string{"", "other", "WANDER", "secret-product"} {
		t.Run(product, func(t *testing.T) {
			d, _ := openTemp(t)
			err := d.Record(t.Context(), chkProduct(product, "2026-01-01", "a", "c", "1.0.0"))
			if err == nil || err.Error() != "counts: record failed" {
				t.Fatalf("err %v", err)
			}
			if n := count(t, d, `SELECT COUNT(*) FROM seen`) + count(t, d, `SELECT COUNT(*) FROM clusters`); n != 0 {
				t.Errorf("%d rows written", n)
			}
		})
	}
}

func TestRecordWritesNoClusterForRamble(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chkProduct("ramble", "2026-01-01", "a", "c", "0.1.0"))
	mustRecord(t, d, chkProduct("ramble", "2026-01-01", "", "c", "0.1.0"))
	if n := count(t, d, `SELECT COUNT(*) FROM clusters`) + count(t, d, `SELECT COUNT(*) FROM clusters_seen`); n != 0 {
		t.Errorf("%d cluster rows", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM agents`); n != 1 {
		t.Errorf("agents %d", n)
	}
}
