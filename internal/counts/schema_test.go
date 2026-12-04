package counts

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

var tableName = regexp.MustCompile(`^[a-z_]+$`)

func columnsByTable(t *testing.T, d *DB) map[string][]string {
	t.Helper()
	rows, err := d.sql.QueryContext(t.Context(), `SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%'`)
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	out := map[string][]string{}
	for _, tbl := range tables {
		if !tableName.MatchString(tbl) {
			t.Fatalf("unexpected table name %q", tbl)
		}
		// A table name cannot be a bound parameter; it is validated above.
		cr, err := d.sql.QueryContext(t.Context(), `PRAGMA table_info("`+tbl+`")`)
		if err != nil {
			t.Fatal(err)
		}
		for cr.Next() {
			var cid, notnull, pk int
			var name, typ string
			var dflt any
			if err := cr.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			out[tbl] = append(out[tbl], name)
		}
		cr.Close()
	}
	return out
}

func TestSchemaHoldsNoLinkOrFineGrainedData(t *testing.T) {
	t.Run("fresh", func(t *testing.T) {
		d, _ := openTemp(t)
		checkSchema(t, d)
	})
	t.Run("upgraded", func(t *testing.T) {
		d := openV010(t)
		checkSchema(t, d)
	})
}

func checkSchema(t *testing.T, d *DB) {
	t.Helper()
	schema := columnsByTable(t, d)
	for _, want := range []string{"seen", "agents", "clusters_seen", "clusters", "daily_counts", "cluster_daily_counts", "schema_version"} {
		if _, ok := schema[want]; !ok {
			t.Errorf("table %s missing", want)
		}
	}
	banned := []string{"address", "ip", "header", "user", "agent_string", "timestamp", "time", "at", "ua"}
	for tbl, cols := range schema {
		if slices.Contains(cols, "instance_id") && slices.Contains(cols, "cluster_id") {
			t.Errorf("%s holds both instance_id and cluster_id", tbl)
		}
		for _, col := range cols {
			for _, seg := range strings.Split(col, "_") {
				if slices.Contains(banned, seg) {
					t.Errorf("%s.%s looks like identifying or fine-grained data", tbl, col)
				}
			}
			if strings.Contains(col, "user_agent") {
				t.Errorf("%s.%s", tbl, col)
			}
		}
	}
	for _, col := range []string{"version", "os", "arch", "role", "last_seen_day"} {
		if !slices.Contains(schema["agents"], col) {
			t.Errorf("agents.%s missing", col)
		}
	}
	if !slices.Contains(schema["daily_counts"], "new_agents") || !slices.Contains(schema["cluster_daily_counts"], "new_clusters") {
		t.Error("new counts missing")
	}
}

func TestSchemaInspectionFiresOnViolations(t *testing.T) {
	d, _ := openTemp(t)
	if _, err := d.sql.ExecContext(t.Context(), `CREATE TABLE linked (instance_id TEXT, cluster_id TEXT, seen_at TEXT)`); err != nil {
		t.Fatal(err)
	}
	cols := columnsByTable(t, d)["linked"]
	if !slices.Contains(cols, "instance_id") || !slices.Contains(cols, "seen_at") {
		t.Fatalf("inspection misses columns: %v", cols)
	}
}
