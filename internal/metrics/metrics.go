// Package metrics serves aggregate check counts in the Prometheus text format
// for an internal scraper. It holds no identifiers and reads only the request
// method and path.
package metrics

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/open-wander/updates/internal/counts"
	"github.com/open-wander/updates/internal/service"
	"github.com/open-wander/updates/productfile"
)

// Counts is the read side of the counts database.
type Counts interface {
	AgentsOnDay(context.Context, string, string) ([]counts.AgentCount, error)
	ClustersOnDay(context.Context, string) ([]counts.ClusterCount, error)
	ActiveAgents(context.Context, string, time.Time) ([]counts.AgentCount, error)
	ActiveClusters(context.Context, time.Time) ([]counts.ClusterCount, error)
}

// NoCounts is a Counts with no data, for a service run with counting off. The
// handler then serves every family, the per-product ones included, with no
// samples (the _all totals read 0) next to updates_product_file_loaded.
type NoCounts struct{}

func (NoCounts) AgentsOnDay(context.Context, string, string) ([]counts.AgentCount, error) {
	return nil, nil
}

func (NoCounts) ClustersOnDay(context.Context, string) ([]counts.ClusterCount, error) {
	return nil, nil
}

func (NoCounts) ActiveAgents(context.Context, string, time.Time) ([]counts.AgentCount, error) {
	return nil, nil
}

func (NoCounts) ActiveClusters(context.Context, time.Time) ([]counts.ClusterCount, error) {
	return nil, nil
}

// unprefixedProduct is the product whose series carry no product name. Its
// series existed before products were counted, and adding a label would change
// their identity and break alerts. Every other product gets parallel
// updates_<product>_* families.
const unprefixedProduct = "wander"

const contentType = "text/plain; version=0.0.4; charset=utf-8"

// labelEscaper handles all three characters in one pass, so a backslash that
// the replacer itself adds is never escaped again.
var labelEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\n", `\n`)

func escapeLabel(s string) string { return labelEscaper.Replace(s) }

type handler struct {
	counts   Counts
	products service.Products
	logger   *slog.Logger
	now      func() time.Time
}

// New returns the handler for GET /metrics. It never writes to the database.
func New(c Counts, p service.Products, logger *slog.Logger, now func() time.Time) http.Handler {
	return &handler{counts: c, products: p, logger: logger, now: now}
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// An exact comparison: no path cleaning, so no redirect can echo the path.
	if r.URL.Path != "/metrics" {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// The whole document is built first so a failing query gives a clean 500
	// and never a truncated 200.
	body, err := h.render(r.Context())
	if err != nil {
		h.logger.Error("metrics query failed", "class", counts.ErrorClass(err))
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}

func (h *handler) render(ctx context.Context) ([]byte, error) {
	now := h.now().UTC()
	yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly)
	agentsDay, err := h.counts.AgentsOnDay(ctx, unprefixedProduct, yesterday)
	if err != nil {
		return nil, err
	}
	clustersDay, err := h.counts.ClustersOnDay(ctx, yesterday)
	if err != nil {
		return nil, err
	}
	agentsActive, err := h.counts.ActiveAgents(ctx, unprefixedProduct, now)
	if err != nil {
		return nil, err
	}
	// Run every query before writing anything, so any failure gives a clean
	// 500.
	type productCounts struct {
		name        string
		day, active []counts.AgentCount
	}
	var others []productCounts
	for _, p := range productfile.Products() {
		if p == unprefixedProduct {
			continue
		}
		day, err := h.counts.AgentsOnDay(ctx, p, yesterday)
		if err != nil {
			return nil, err
		}
		active, err := h.counts.ActiveAgents(ctx, p, now)
		if err != nil {
			return nil, err
		}
		others = append(others, productCounts{p, day, active})
	}
	clustersActive, err := h.counts.ActiveClusters(ctx, now)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	agentValue := func(f func(counts.AgentCount) int64) []series {
		return agentSeries(agentsDay, f)
	}
	seen := func(a counts.AgentCount) int64 { return a.Agents }
	fresh := func(a counts.AgentCount) int64 { return a.NewAgents }
	cseen := func(c counts.ClusterCount) int64 { return c.Clusters }
	cnew := func(c counts.ClusterCount) int64 { return c.NewClusters }

	agentSeen, agentNew := agentValue(seen), agentValue(fresh)
	agentAct := agentSeries(agentsActive, seen)
	clusterSeen, clusterNew := clusterSeries(clustersDay, cseen), clusterSeries(clustersDay, cnew)
	clusterAct := clusterSeries(clustersActive, cseen)

	family(&buf, "updates_agents_seen_yesterday", "Agents seen on the last completed UTC day.", agentSeen)
	family(&buf, "updates_agents_new_yesterday", "Agents first seen on the last completed UTC day.", agentNew)
	family(&buf, "updates_agents_active_30d", "Agents last seen on or after the day 30 days before today, by latest attributes.", agentAct)
	family(&buf, "updates_clusters_seen_yesterday", "Clusters seen on the last completed UTC day.", clusterSeen)
	family(&buf, "updates_clusters_new_yesterday", "Clusters first seen on the last completed UTC day.", clusterNew)
	family(&buf, "updates_clusters_active_30d", "Clusters last seen on or after the day 30 days before today, by latest version.", clusterAct)
	family(&buf, "updates_agents_seen_yesterday_all", "Sum over versions of agents seen on the last completed UTC day; an agent seen under two versions counts twice.", total(agentSeen))
	family(&buf, "updates_agents_new_yesterday_all", "Sum over versions of agents first seen on the last completed UTC day; an agent seen under two versions counts twice.", total(agentNew))
	family(&buf, "updates_agents_active_30d_all", "Distinct agents last seen on or after the day 30 days before today.", total(agentAct))
	family(&buf, "updates_clusters_seen_yesterday_all", "Sum over versions of clusters seen on the last completed UTC day; a cluster seen under two versions counts twice.", total(clusterSeen))
	family(&buf, "updates_clusters_new_yesterday_all", "Sum over versions of clusters first seen on the last completed UTC day; a cluster seen under two versions counts twice.", total(clusterNew))
	family(&buf, "updates_clusters_active_30d_all", "Distinct clusters last seen on or after the day 30 days before today.", total(clusterAct))

	var loaded []series
	for _, p := range productfile.Products() {
		_, ok := h.products.Get(p)
		v := int64(0)
		if ok {
			v = 1
		}
		loaded = append(loaded, series{labels: []label{{"product", p}}, value: v})
	}
	family(&buf, "updates_product_file_loaded", "Whether the product file has a good copy (1) or not (0).", loaded)

	// After updates_product_file_loaded, so the existing output stays an
	// unbroken prefix.
	for _, o := range others {
		titled := strings.ToUpper(o.name[:1]) + o.name[1:]
		agentFamilies(&buf, "updates_"+o.name+"_", titled, o.day, o.active)
	}
	return buf.Bytes(), nil
}

// agentFamilies writes the six agent families of a product other than the
// unprefixed one. Only the product name differs from the Wander families.
func agentFamilies(buf *bytes.Buffer, prefix, title string, day, active []counts.AgentCount) {
	seen := func(a counts.AgentCount) int64 { return a.Agents }
	fresh := func(a counts.AgentCount) int64 { return a.NewAgents }
	agentSeen, agentNew, agentAct := agentSeries(day, seen), agentSeries(day, fresh), agentSeries(active, seen)
	family(buf, prefix+"agents_seen_yesterday", title+" agents seen on the last completed UTC day.", agentSeen)
	family(buf, prefix+"agents_new_yesterday", title+" agents first seen on the last completed UTC day.", agentNew)
	family(buf, prefix+"agents_active_30d", title+" agents last seen on or after the day 30 days before today, by latest attributes.", agentAct)
	family(buf, prefix+"agents_seen_yesterday_all", "Sum over versions of "+title+" agents seen on the last completed UTC day; an agent seen under two versions counts twice.", total(agentSeen))
	family(buf, prefix+"agents_new_yesterday_all", "Sum over versions of "+title+" agents first seen on the last completed UTC day; an agent seen under two versions counts twice.", total(agentNew))
	family(buf, prefix+"agents_active_30d_all", "Distinct "+title+" agents last seen on or after the day 30 days before today.", total(agentAct))
}

type label struct{ name, value string }

type series struct {
	labels []label
	value  int64
}

func agentSeries(in []counts.AgentCount, f func(counts.AgentCount) int64) []series {
	out := make([]series, 0, len(in))
	for _, a := range in {
		out = append(out, series{
			labels: []label{{"version", a.Version}, {"os", a.OS}, {"arch", a.Arch}, {"role", a.Role}},
			value:  f(a),
		})
	}
	return out
}

func clusterSeries(in []counts.ClusterCount, f func(counts.ClusterCount) int64) []series {
	out := make([]series, 0, len(in))
	for _, c := range in {
		out = append(out, series{labels: []label{{"version", c.Version}}, value: f(c)})
	}
	return out
}

func total(in []series) []series {
	var sum int64
	for _, s := range in {
		sum += s.value
	}
	return []series{{value: sum}}
}

// family writes one gauge. HELP text is a fixed constant, so it needs no
// escaping.
func family(w io.Writer, name, help string, ss []series) {
	var b strings.Builder
	b.WriteString("# HELP " + name + " " + help + "\n")
	b.WriteString("# TYPE " + name + " gauge\n")
	for _, s := range ss {
		b.WriteString(name)
		if len(s.labels) > 0 {
			b.WriteByte('{')
			for i, l := range s.labels {
				if i > 0 {
					b.WriteByte(',')
				}
				b.WriteString(l.name + `="` + escapeLabel(l.value) + `"`)
			}
			b.WriteByte('}')
		}
		b.WriteString(" " + strconv.FormatInt(s.value, 10) + "\n")
	}
	_, _ = io.WriteString(w, b.String())
}
