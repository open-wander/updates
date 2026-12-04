package counts

import "testing"

func TestActiveCountsSplitByLatestAttributes(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chk("2026-05-10", "a", "X", "1.0.0"))
	mustRecord(t, d, chk("2026-05-20", "a", "X", "1.1.0")) // a upgraded: counted once, at 1.1.0
	mustRecord(t, d, chk("2026-05-20", "b", "Y", "1.0.0"))
	mustRecord(t, d, chk("2026-05-15", "old", "Z", "1.0.0")) // last seen 31 days before the query day
	now := at("2026-06-15 00:00:00")
	if err := d.Rollup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	agents, err := d.ActiveAgents(t.Context(), "wander", now)
	if err != nil {
		t.Fatal(err)
	}
	want := []AgentCount{
		{Version: "1.0.0", OS: "linux", Arch: "amd64", Role: "server", Agents: 1},
		{Version: "1.1.0", OS: "linux", Arch: "amd64", Role: "server", Agents: 1},
	}
	if !equal(agents, want) {
		t.Errorf("agents %+v", agents)
	}
	clusters, err := d.ActiveClusters(t.Context(), now)
	if err != nil {
		t.Fatal(err)
	}
	if wantC := []ClusterCount{{Version: "1.0.0", Clusters: 1}, {Version: "1.1.0", Clusters: 1}}; !equal(clusters, wantC) {
		t.Errorf("clusters %+v", clusters)
	}
}

func TestOnDayQueriesEmpty(t *testing.T) {
	d, _ := openTemp(t)
	a, err := d.AgentsOnDay(t.Context(), "wander", "2026-01-01")
	if err != nil || len(a) != 0 {
		t.Errorf("%v %v", a, err)
	}
	c, err := d.ClustersOnDay(t.Context(), "2026-01-01")
	if err != nil || len(c) != 0 {
		t.Errorf("%v %v", c, err)
	}
}

func TestQueriesFilterByProduct(t *testing.T) {
	d, _ := openTemp(t)
	mustRecord(t, d, chkProduct("wander", "2026-05-20", "a", "", "1.0.0"))
	mustRecord(t, d, chkProduct("ramble", "2026-05-20", "a", "", "0.1.0"))
	mustRecord(t, d, chkProduct("ramble", "2026-05-20", "b", "", "0.1.0"))
	now := at("2026-06-15 00:00:00")
	if err := d.Rollup(t.Context(), now); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		product string
		want    []AgentCount
	}{
		{"wander", []AgentCount{{Version: "1.0.0", OS: "linux", Arch: "amd64", Role: "server", Agents: 1}}},
		{"ramble", []AgentCount{{Version: "0.1.0", OS: "linux", Arch: "amd64", Role: "server", Agents: 2}}},
		{"none", nil},
	}
	for _, tt := range tests {
		active, err := d.ActiveAgents(t.Context(), tt.product, now)
		if err != nil || !equal(active, tt.want) {
			t.Errorf("active %s: %+v %v", tt.product, active, err)
		}
		day, err := d.AgentsOnDay(t.Context(), tt.product, "2026-05-20")
		for i := range day {
			day[i].NewAgents = 0
		}
		if err != nil || !equal(day, tt.want) {
			t.Errorf("day %s: %+v %v", tt.product, day, err)
		}
	}
}
