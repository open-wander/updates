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
	agents, err := d.ActiveAgents(t.Context(), now)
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
	a, err := d.AgentsOnDay(t.Context(), "2026-01-01")
	if err != nil || len(a) != 0 {
		t.Errorf("%v %v", a, err)
	}
	c, err := d.ClustersOnDay(t.Context(), "2026-01-01")
	if err != nil || len(c) != 0 {
		t.Errorf("%v %v", c, err)
	}
}
