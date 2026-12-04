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
