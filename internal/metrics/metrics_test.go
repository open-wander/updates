package metrics

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/open-wander/updates/internal/counts"
	"github.com/open-wander/updates/internal/service"
)

type fakeProducts map[string]bool

func (f fakeProducts) Get(p string) (service.Entry, bool) { return service.Entry{}, f[p] }
func (f fakeProducts) Ready() bool                        { return true }

type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func logTo(buf *lockedBuf) *slog.Logger { return slog.New(slog.NewTextHandler(buf, nil)) }

func fixedNow(t time.Time) func() time.Time { return func() time.Time { return t } }

func get(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

var allFamilies = []string{
	"updates_agents_seen_yesterday", "updates_agents_new_yesterday", "updates_agents_active_30d",
	"updates_clusters_seen_yesterday", "updates_clusters_new_yesterday", "updates_clusters_active_30d",
	"updates_agents_seen_yesterday_all", "updates_agents_new_yesterday_all", "updates_agents_active_30d_all",
	"updates_clusters_seen_yesterday_all", "updates_clusters_new_yesterday_all", "updates_clusters_active_30d_all",
	"updates_product_file_loaded",
}

func bothLoaded() fakeProducts { return fakeProducts{"wander": true, "ramble": true} }

func openDB(t *testing.T) *counts.DB {
	t.Helper()
	db, err := counts.Open(t.Context(), filepath.Join(t.TempDir(), "u.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func check(day, id, cluster, version, role string) service.Check {
	return service.Check{Day: day, Product: "wander", Version: version, OS: "linux", Arch: "amd64", Role: role, InstanceID: id, ClusterID: cluster}
}

const golden = `# HELP updates_agents_seen_yesterday Agents seen on the last completed UTC day.
# TYPE updates_agents_seen_yesterday gauge
updates_agents_seen_yesterday{version="0.1.0",os="linux",arch="amd64",role="client"} 1
updates_agents_seen_yesterday{version="0.1.5",os="linux",arch="amd64",role="server"} 2
# HELP updates_agents_new_yesterday Agents first seen on the last completed UTC day.
# TYPE updates_agents_new_yesterday gauge
updates_agents_new_yesterday{version="0.1.0",os="linux",arch="amd64",role="client"} 0
updates_agents_new_yesterday{version="0.1.5",os="linux",arch="amd64",role="server"} 1
# HELP updates_agents_active_30d Agents last seen on or after the day 30 days before today, by latest attributes.
# TYPE updates_agents_active_30d gauge
updates_agents_active_30d{version="0.1.0",os="linux",arch="amd64",role="client"} 1
updates_agents_active_30d{version="0.1.5",os="linux",arch="amd64",role="server"} 2
# HELP updates_clusters_seen_yesterday Clusters seen on the last completed UTC day.
# TYPE updates_clusters_seen_yesterday gauge
updates_clusters_seen_yesterday{version="0.1.5"} 1
# HELP updates_clusters_new_yesterday Clusters first seen on the last completed UTC day.
# TYPE updates_clusters_new_yesterday gauge
updates_clusters_new_yesterday{version="0.1.5"} 0
# HELP updates_clusters_active_30d Clusters last seen on or after the day 30 days before today, by latest version.
# TYPE updates_clusters_active_30d gauge
updates_clusters_active_30d{version="0.1.5"} 1
# HELP updates_agents_seen_yesterday_all Sum over versions of agents seen on the last completed UTC day; an agent seen under two versions counts twice.
# TYPE updates_agents_seen_yesterday_all gauge
updates_agents_seen_yesterday_all 3
# HELP updates_agents_new_yesterday_all Sum over versions of agents first seen on the last completed UTC day; an agent seen under two versions counts twice.
# TYPE updates_agents_new_yesterday_all gauge
updates_agents_new_yesterday_all 1
# HELP updates_agents_active_30d_all Distinct agents last seen on or after the day 30 days before today.
# TYPE updates_agents_active_30d_all gauge
updates_agents_active_30d_all 3
# HELP updates_clusters_seen_yesterday_all Sum over versions of clusters seen on the last completed UTC day; a cluster seen under two versions counts twice.
# TYPE updates_clusters_seen_yesterday_all gauge
updates_clusters_seen_yesterday_all 1
# HELP updates_clusters_new_yesterday_all Sum over versions of clusters first seen on the last completed UTC day; a cluster seen under two versions counts twice.
# TYPE updates_clusters_new_yesterday_all gauge
updates_clusters_new_yesterday_all 0
# HELP updates_clusters_active_30d_all Distinct clusters last seen on or after the day 30 days before today.
# TYPE updates_clusters_active_30d_all gauge
updates_clusters_active_30d_all 1
# HELP updates_product_file_loaded Whether the product file has a good copy (1) or not (0).
# TYPE updates_product_file_loaded gauge
updates_product_file_loaded{product="ramble"} 1
updates_product_file_loaded{product="wander"} 1
`

func TestGoldenSeededDatabase(t *testing.T) {
	db := openDB(t)
	now := time.Date(2026, 12, 4, 0, 30, 0, 0, time.UTC)
	ctx := t.Context()
	for _, c := range []service.Check{
		check("2026-12-01", "a1", "c1", "0.1.0", "server"),
		check("2026-12-03", "a1", "c1", "0.1.5", "server"),
		check("2026-12-03", "a2", "", "0.1.5", "server"),
		check("2026-12-03", "a3", "", "0.1.0", "client"),
	} {
		if err := db.Record(ctx, c); err != nil {
			t.Fatal(err)
		}
	}
	// a2 is new on 2026-12-03; make a3 older so it is not.
	if err := db.Record(ctx, check("2026-11-20", "a3", "", "0.1.0", "client")); err != nil {
		t.Fatal(err)
	}
	if err := db.Rollup(ctx, now); err != nil {
		t.Fatal(err)
	}
	rec := get(New(db, bothLoaded(), logTo(&lockedBuf{}), fixedNow(now)), http.MethodGet, "/metrics")
	if rec.Code != 200 {
		t.Fatalf("status %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/plain; version=0.0.4; charset=utf-8" {
		t.Errorf("content type %q", ct)
	}
	if got := rec.Body.String(); got != golden {
		t.Errorf("output differs:\n%s", got)
	}
}

func TestEmptyDatabase(t *testing.T) {
	db := openDB(t)
	rec := get(New(db, bothLoaded(), logTo(&lockedBuf{}), fixedNow(time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC))), http.MethodGet, "/metrics")
	body := rec.Body.String()
	for _, f := range allFamilies {
		if !strings.Contains(body, "# HELP "+f+" ") || !strings.Contains(body, "# TYPE "+f+" gauge\n") {
			t.Errorf("missing HELP/TYPE for %s", f)
		}
	}
	for _, f := range allFamilies[6:12] {
		if !strings.Contains(body, "\n"+f+" 0\n") {
			t.Errorf("total %s not 0", f)
		}
	}
	if !strings.HasSuffix(body, "\n") {
		t.Error("no final newline")
	}
}

func TestEscapeLabel(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain", "plain"},
		{`a"b`, `a\"b`},
		{`a\b`, `a\\b`},
		{"a\nb", `a\nb`},
		{"\\\"\n", `\\\"\n`},
	}
	for _, tt := range tests {
		if got := escapeLabel(tt.in); got != tt.want {
			t.Errorf("escapeLabel(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestProductLoadedGauge(t *testing.T) {
	db := openDB(t)
	h := New(db, fakeProducts{"wander": true}, logTo(&lockedBuf{}), fixedNow(time.Now()))
	body := get(h, http.MethodGet, "/metrics").Body.String()
	for _, want := range []string{
		`updates_product_file_loaded{product="wander"} 1` + "\n",
		`updates_product_file_loaded{product="ramble"} 0` + "\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestRouting(t *testing.T) {
	h := New(openDB(t), bothLoaded(), logTo(&lockedBuf{}), fixedNow(time.Now()))
	tests := []struct {
		name, method, target string
		code                 int
		body                 string
		allow                string
	}{
		{"post", http.MethodPost, "/metrics", 405, "method not allowed", "GET, HEAD"},
		{"trailing slash", http.MethodGet, "/metrics/", 404, "not found", ""},
		{"other path", http.MethodGet, "/x", 404, "not found", ""},
		{"double slash", http.MethodGet, "//metrics", 404, "not found", ""},
		{"query ignored", http.MethodGet, "/metrics?x=1", 200, "", ""},
		{"head", http.MethodHead, "/metrics", 200, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tt.method, "http://example.test"+tt.target, nil)
			req.URL.Path = strings.SplitN(tt.target, "?", 2)[0]
			h.ServeHTTP(rec, req)
			if rec.Code != tt.code {
				t.Fatalf("status %d", rec.Code)
			}
			if tt.code != 200 && strings.TrimSpace(rec.Body.String()) != tt.body {
				t.Errorf("body %q", rec.Body.String())
			}
			if rec.Header().Get("Allow") != tt.allow {
				t.Errorf("Allow %q", rec.Header().Get("Allow"))
			}
		})
	}
}

type failingCounts struct{ failOn string }

var errSecret = errors.New("SECRET-abc")

func (f failingCounts) fail(name string) error {
	if f.failOn == name {
		return errSecret
	}
	return nil
}
func (f failingCounts) AgentsOnDay(context.Context, string, string) ([]counts.AgentCount, error) {
	return nil, f.fail("agentsDay")
}
func (f failingCounts) ClustersOnDay(context.Context, string) ([]counts.ClusterCount, error) {
	return nil, f.fail("clustersDay")
}
func (f failingCounts) ActiveAgents(context.Context, string, time.Time) ([]counts.AgentCount, error) {
	return nil, f.fail("activeAgents")
}
func (f failingCounts) ActiveClusters(context.Context, time.Time) ([]counts.ClusterCount, error) {
	return nil, f.fail("activeClusters")
}

func TestDatabaseErrorGives500(t *testing.T) {
	for _, on := range []string{"agentsDay", "clustersDay", "activeAgents", "activeClusters"} {
		t.Run(on, func(t *testing.T) {
			var buf lockedBuf
			h := New(failingCounts{on}, bothLoaded(), logTo(&buf), fixedNow(time.Now()))
			rec := get(h, http.MethodGet, "/metrics")
			if rec.Code != 500 || strings.TrimSpace(rec.Body.String()) != "internal error" {
				t.Fatalf("status %d body %q", rec.Code, rec.Body.String())
			}
			logs := buf.String()
			if strings.Contains(logs, "SECRET") || strings.Contains(rec.Body.String(), "SECRET") {
				t.Error("error text leaked")
			}
			if n := strings.Count(strings.TrimSpace(logs), "\n") + 1; n != 1 || !strings.Contains(logs, "class=store") {
				t.Errorf("log: %q", logs)
			}
		})
	}
}

type recordingCounts struct {
	failingCounts
	day string
}

func (r *recordingCounts) AgentsOnDay(_ context.Context, _, day string) ([]counts.AgentCount, error) {
	r.day = day
	return nil, nil
}

func TestYesterdayIsUTC(t *testing.T) {
	// 00:30 on 5 December in UTC+2 is 22:30 on 4 December in UTC, so
	// yesterday is the 3rd; local time would wrongly give the 4th.
	zone := time.FixedZone("x", 2*60*60)
	rc := &recordingCounts{}
	h := New(rc, bothLoaded(), logTo(&lockedBuf{}), fixedNow(time.Date(2026, 12, 5, 0, 30, 0, 0, zone)))
	get(h, http.MethodGet, "/metrics")
	if rc.day != "2026-12-03" {
		t.Errorf("day %q", rc.day)
	}
}

// The recorder keeps a HEAD body; a real server drops it.
func TestHeadHasNoBody(t *testing.T) {
	srv := httptest.NewServer(New(openDB(t), bothLoaded(), logTo(&lockedBuf{}), fixedNow(time.Now())))
	defer srv.Close()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodHead, srv.URL+"/metrics", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || len(b) != 0 {
		t.Errorf("status %d, body %d bytes", resp.StatusCode, len(b))
	}
}

func TestNoCounts(t *testing.T) {
	tests := []struct {
		name     string
		products fakeProducts
		want     []string
	}{
		{"both loaded", bothLoaded(), []string{
			`updates_product_file_loaded{product="wander"} 1`,
			`updates_product_file_loaded{product="ramble"} 1`,
			"# TYPE updates_agents_seen_yesterday gauge",
			"updates_agents_active_30d_all 0\n",
		}},
		{"none loaded", fakeProducts{}, []string{`updates_product_file_loaded{product="wander"} 0`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := New(NoCounts{}, tt.products, logTo(&lockedBuf{}), fixedNow(time.Date(2026, 3, 5, 12, 0, 0, 0, time.UTC)))
			rec := get(h, http.MethodGet, "/metrics")
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d", rec.Code)
			}
			for _, w := range tt.want {
				if !strings.Contains(rec.Body.String(), w) {
					t.Errorf("missing %q in %s", w, rec.Body.String())
				}
			}
		})
	}
}
