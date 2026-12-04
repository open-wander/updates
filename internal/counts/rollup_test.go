package counts

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestRollupComputesCountsAndDeletesSourceRows(t *testing.T) {
	d, _ := openTemp(t)
	// Day 1: a and b are new, c is new in cluster X. Day 2 is "yesterday".
	mustRecord(t, d, chk("2026-03-01", "a", "X", "1.0.0"))
	mustRecord(t, d, chk("2026-03-01", "b", "X", "1.0.0"))
	mustRecord(t, d, chk("2026-03-01", "b", "X", "1.0.0")) // duplicate
	mustRecord(t, d, chk("2026-03-01", "c", "Y", "1.1.0"))
	mustRecord(t, d, chk("2026-03-01", "c", "Y", "1.0.0")) // upgrade or downgrade within the day
	mustRecord(t, d, chk("2026-03-02", "a", "X", "1.1.0")) // a returns: not new
	mustRecord(t, d, chk("2026-03-02", "d", "Z", "1.1.0")) // d and Z are new
	mustRecord(t, d, chk("2026-03-03", "e", "W", "1.1.0")) // today: untouched

	if err := d.Rollup(t.Context(), at("2026-03-03 10:00:00")); err != nil {
		t.Fatal(err)
	}
	got1, _ := d.AgentsOnDay(t.Context(), "wander", "2026-03-01")
	want1 := []AgentCount{
		{"1.0.0", "linux", "amd64", "server", 3, 3},
		{"1.1.0", "linux", "amd64", "server", 1, 1},
	}
	if !equal(got1, want1) {
		t.Errorf("day 1 agents: %+v", got1)
	}
	got2, _ := d.AgentsOnDay(t.Context(), "wander", "2026-03-02")
	if want := []AgentCount{{"1.1.0", "linux", "amd64", "server", 2, 1}}; !equal(got2, want) {
		t.Errorf("day 2 agents: %+v", got2)
	}
	c1, _ := d.ClustersOnDay(t.Context(), "2026-03-01")
	if want := []ClusterCount{{"1.0.0", 2, 2}, {"1.1.0", 1, 1}}; !equal(c1, want) {
		t.Errorf("day 1 clusters: %+v", c1)
	}
	c2, _ := d.ClustersOnDay(t.Context(), "2026-03-02")
	if want := []ClusterCount{{"1.1.0", 2, 1}}; !equal(c2, want) {
		t.Errorf("day 2 clusters: %+v", c2)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM seen WHERE day < '2026-03-03'`) +
		count(t, d, `SELECT COUNT(*) FROM clusters_seen WHERE day < '2026-03-03'`); n != 0 {
		t.Errorf("%d old source rows remain", n)
	}
	if count(t, d, `SELECT COUNT(*) FROM seen WHERE day = '2026-03-03'`) != 1 ||
		count(t, d, `SELECT COUNT(*) FROM clusters_seen WHERE day = '2026-03-03'`) != 1 {
		t.Error("today's rows were touched")
	}
	if n := count(t, d, `SELECT COUNT(*) FROM daily_counts WHERE day = '2026-03-03'`); n != 0 {
		t.Error("today was rolled up")
	}
}

func equal[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestRollupIsIdempotent(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chk("2026-03-01", "a", "X", "1.0.0"))
	now := at("2026-03-02 00:00:01")
	for range 3 {
		if err := d.Rollup(t.Context(), now); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := d.AgentsOnDay(t.Context(), "wander", "2026-03-01")
	if want := []AgentCount{{"1.0.0", "linux", "amd64", "server", 1, 1}}; !equal(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestRollupAddsLateRows(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chk("2026-03-01", "a", "", "1.0.0"))
	now := at("2026-03-02 00:00:01")
	if err := d.Rollup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	mustRecord(t, d, chk("2026-03-01", "b", "", "1.0.0")) // lands after the cut
	if err := d.Rollup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	got, _ := d.AgentsOnDay(t.Context(), "wander", "2026-03-01")
	if want := []AgentCount{{"1.0.0", "linux", "amd64", "server", 2, 2}}; !equal(got, want) {
		t.Errorf("%+v", got)
	}
}

func TestRollupFailureLeavesNoPartialState(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chk("2026-03-01", "a", "X", "1.0.0"))
	if _, err := d.sql.ExecContext(t.Context(),
		`CREATE TRIGGER block BEFORE DELETE ON clusters_seen BEGIN SELECT RAISE(ABORT, 'x'); END`); err != nil {
		t.Fatal(err)
	}
	now := at("2026-03-02 12:00:00")
	if err := d.Rollup(t.Context(), now); err == nil {
		t.Fatal("expected failure")
	}
	if count(t, d, `SELECT COUNT(*) FROM daily_counts`) != 0 || count(t, d, `SELECT COUNT(*) FROM cluster_daily_counts`) != 0 {
		t.Error("counts written despite rollback")
	}
	if count(t, d, `SELECT COUNT(*) FROM seen`) != 1 || count(t, d, `SELECT COUNT(*) FROM clusters_seen`) != 1 {
		t.Error("source rows deleted despite rollback")
	}
	if _, err := d.sql.ExecContext(t.Context(), `DROP TRIGGER block`); err != nil {
		t.Fatal(err)
	}
	if err := d.Rollup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	if count(t, d, `SELECT COUNT(*) FROM daily_counts`) != 1 || count(t, d, `SELECT COUNT(*) FROM seen`) != 0 {
		t.Error("retry did not complete")
	}
}

func TestRetentionBoundaries(t *testing.T) {
	tests := []struct {
		name      string
		now       string
		lastSeen  string
		countDay  string
		keepAgent bool
		keepCount bool
	}{
		{"activity exactly 30 days old kept", "2026-06-15 00:00:00", "2026-05-16", "2026-05-16", true, true},
		{"activity 31 days old deleted", "2026-06-15 00:00:00", "2026-05-15", "2026-05-15", false, true},
		{"counts exactly 13 months old kept", "2026-06-15 00:00:00", "2026-06-01", "2025-05-15", true, true},
		{"counts 13 months and a day old deleted", "2026-06-15 00:00:00", "2026-06-01", "2025-05-14", true, false},
		{"month end clamps", "2027-03-31 00:00:00", "2027-03-01", "2026-02-28", true, true},
		{"month end clamp deletes older", "2027-03-31 00:00:00", "2027-03-01", "2026-02-27", true, false},
		{"leap year now clamps to 28 Feb", "2028-03-29 00:00:00", "2028-03-01", "2027-02-28", true, true},
		{"leap year now deletes older", "2028-03-29 00:00:00", "2028-03-01", "2027-02-27", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d, _ := openTemp(t)
			ctx := t.Context()
			must := func(q string, args ...any) {
				t.Helper()
				if _, err := d.sql.ExecContext(ctx, q, args...); err != nil {
					t.Fatal(err)
				}
			}
			must(`INSERT INTO agents VALUES ('wander', 'a', ?, ?, '1.0.0', 'linux', 'amd64', 'server')`, tt.lastSeen, tt.lastSeen)
			must(`INSERT INTO clusters VALUES ('c', ?, ?, '1.0.0')`, tt.lastSeen, tt.lastSeen)
			must(`INSERT INTO daily_counts VALUES (?, 'wander', '1.0.0', 'linux', 'amd64', 'server', 1, 0)`, tt.countDay)
			must(`INSERT INTO cluster_daily_counts VALUES (?, '1.0.0', 1, 0)`, tt.countDay)
			if err := d.Rollup(ctx, at(tt.now)); err != nil {
				t.Fatal(err)
			}
			wantA, wantC := b2i(tt.keepAgent), b2i(tt.keepCount)
			if n := count(t, d, `SELECT COUNT(*) FROM agents`); n != wantA {
				t.Errorf("agents %d", n)
			}
			if n := count(t, d, `SELECT COUNT(*) FROM clusters`); n != wantA {
				t.Errorf("clusters %d", n)
			}
			if n := count(t, d, `SELECT COUNT(*) FROM daily_counts`); n != wantC {
				t.Errorf("daily_counts %d", n)
			}
			if n := count(t, d, `SELECT COUNT(*) FROM cluster_daily_counts`); n != wantC {
				t.Errorf("cluster_daily_counts %d", n)
			}
		})
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestMonthsBefore(t *testing.T) {
	tests := []struct{ now, want string }{
		{"2027-03-31", "2026-02-28"},
		{"2028-03-31", "2027-02-28"},
		{"2029-03-31", "2028-02-29"},
		{"2026-01-31", "2024-12-31"},
		{"2026-06-15", "2025-05-15"},
	}
	for _, tt := range tests {
		now, _ := time.Parse(time.DateOnly, tt.now)
		if got := monthsBefore(now, 13).Format(time.DateOnly); got != tt.want {
			t.Errorf("%s: %s, want %s", tt.now, got, tt.want)
		}
	}
}

func TestRollupKeepsAgentsRowsForNewCountAfterLongOutage(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chk("2026-01-01", "a", "", "1.0.0"))
	if err := d.Rollup(t.Context(), at("2026-04-01 00:00:00")); err != nil {
		t.Fatal(err)
	}
	got, _ := d.AgentsOnDay(t.Context(), "wander", "2026-01-01")
	if len(got) != 1 || got[0].NewAgents != 1 {
		t.Errorf("%+v", got)
	}
	if count(t, d, `SELECT COUNT(*) FROM agents`) != 0 {
		t.Error("stale agent kept")
	}
}

func TestRunRollsUpAtStartAndOnTicks(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chk("2026-03-01", "a", "", "1.0.0"))
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	now := at("2026-03-02 01:00:00")
	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { d.Run(ctx, ticks, func() time.Time { return now }, logger); close(done) }()

	ticks <- now // unbuffered: Run has finished its startup rollup once it receives
	if n := count(t, d, `SELECT COUNT(*) FROM daily_counts`); n != 1 {
		t.Errorf("daily_counts %d", n)
	}
	mustRecord(t, d, chk("2026-03-02", "b", "", "1.0.0"))
	now = at("2026-03-03 01:00:00")
	ticks <- now
	ticks <- now // second send returns only after the previous tick's rollup ended
	if n := count(t, d, `SELECT COUNT(*) FROM daily_counts`); n != 2 {
		t.Errorf("daily_counts %d after tick", n)
	}
	cancel()
	<-done
	if buf.Len() != 0 {
		t.Errorf("unexpected log: %s", buf.String())
	}
}

func TestRunLogsClassOnly(t *testing.T) {
	d, _ := openTemp(t)
	d.Close()
	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, nil))
	ctx, cancel := context.WithCancel(t.Context())
	ticks := make(chan time.Time)
	done := make(chan struct{})
	go func() { d.Run(ctx, ticks, func() time.Time { return at("2026-03-02 01:00:00") }, logger); close(done) }()
	ticks <- time.Time{}
	cancel()
	<-done
	out := buf.String()
	if !strings.Contains(out, `"msg":"rollup failed"`) || !strings.Contains(out, `"class":"store"`) || strings.Contains(out, "closed") {
		t.Errorf("log: %s", out)
	}
}

func TestRollupSplitsByProduct(t *testing.T) {
	d, _ := openTemp(t)
	// X is first seen as wander on day 1 and first seen as ramble on day 2, so
	// ramble's new_agents on day 2 must be 1 even though a wander X exists.
	mustRecord(t, d, chkProduct("wander", "2026-03-01", "X", "", "1.0.0"))
	mustRecord(t, d, chkProduct("wander", "2026-03-02", "X", "", "1.0.0"))
	mustRecord(t, d, chkProduct("ramble", "2026-03-02", "X", "", "0.1.0"))
	mustRecord(t, d, chkProduct("ramble", "2026-03-02", "Y", "", "0.1.0"))
	if err := d.Rollup(t.Context(), at("2026-03-03 10:00:00")); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		product, day string
		want         []AgentCount
	}{
		{"wander", "2026-03-01", []AgentCount{{"1.0.0", "linux", "amd64", "server", 1, 1}}},
		{"wander", "2026-03-02", []AgentCount{{"1.0.0", "linux", "amd64", "server", 1, 0}}},
		{"ramble", "2026-03-01", nil},
		{"ramble", "2026-03-02", []AgentCount{{"0.1.0", "linux", "amd64", "server", 2, 2}}},
	}
	for _, tt := range tests {
		got, err := d.AgentsOnDay(t.Context(), tt.product, tt.day)
		if err != nil {
			t.Fatal(err)
		}
		if !equal(got, tt.want) {
			t.Errorf("%s %s: %+v, want %+v", tt.product, tt.day, got, tt.want)
		}
	}
	if n := count(t, d, `SELECT COUNT(*) FROM seen`); n != 0 {
		t.Errorf("%d seen rows remain", n)
	}
}

func TestRetentionIsPerProduct(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chkProduct("wander", "2026-06-10", "a", "", "1.0.0"))
	mustRecord(t, d, chkProduct("ramble", "2026-05-01", "a", "", "0.1.0")) // 45 days old
	if err := d.Rollup(t.Context(), at("2026-06-15 00:00:00")); err != nil {
		t.Fatal(err)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM agents WHERE product = 'wander'`); n != 1 {
		t.Errorf("wander agents %d", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM agents WHERE product = 'ramble'`); n != 0 {
		t.Errorf("ramble agents %d", n)
	}
	if n := count(t, d, `SELECT COUNT(*) FROM daily_counts WHERE product = 'ramble'`); n != 1 {
		t.Errorf("ramble daily counts %d", n)
	}
}
