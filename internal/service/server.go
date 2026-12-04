package service

import (
	"io"
	"log"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"time"

	"github.com/open-wander/updates/generator"
	"github.com/open-wander/updates/internal/semver"
	"github.com/open-wander/updates/productfile"
)

// Server holds what the handlers need. Later endpoints hang off it too.
type Server struct {
	products Products
	counter  Counter
	logger   *slog.Logger
	// caps is built once for every product and read-only afterwards, so it
	// needs no lock; each dailyCaps guards itself.
	caps map[string]*dailyCaps
	now  func() time.Time
}

func NewServer(products Products, counter Counter, logger *slog.Logger) *Server {
	caps := make(map[string]*dailyCaps)
	for _, p := range productfile.Products() {
		caps[p] = newDailyCaps()
	}
	return &Server{products: products, counter: counter, logger: logger, caps: caps, now: time.Now}
}

// Handler routes with method and wildcard patterns. A GET pattern also
// answers HEAD, and the mux sends 405 with Allow for other methods.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/{product}/latest.json", s.latest)
	mux.HandleFunc("POST /v1/check", s.checkLegacy)
	mux.HandleFunc("POST /v1/{product}/check", s.checkProduct)
	mux.HandleFunc("GET /releases/{version}", s.releases)
	mux.HandleFunc("GET /healthz", s.healthz)
	return cleanPathsOnly(mux)
}

// cleanPathsOnly answers 404 for any path that is not already in canonical
// form. Otherwise the mux would redirect to the cleaned path and echo it back
// in the Location header and body.
func cleanPathsOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p := r.URL.Path; p != path.Clean(p) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) latest(w http.ResponseWriter, r *http.Request) {
	e, ok := s.products.Get(r.PathValue("product"))
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeEntry(w, e, "public, max-age=300")
}

// writeEntry serves stored bytes unchanged, so GET and POST replies are
// identical apart from caching.
func writeEntry(w http.ResponseWriter, e Entry, cacheControl string) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", cacheControl)
	h.Set("X-Content-Type-Options", "nosniff")
	// No ETag is sent: honouring If-None-Match would mean reading a request
	// header, which the service never does. http.ServeContent is avoided for
	// the same reason.
	h.Set("Content-Length", strconv.Itoa(len(e.Bytes)))
	_, _ = w.Write(e.Bytes)
}

const maxVersionLen = 64

// releases redirects to the GitHub release page. The Location is built only
// from a version that passed strict semver parsing, so it cannot carry
// anything else.
func (s *Server) releases(w http.ResponseWriter, r *http.Request) {
	v := r.PathValue("version")
	if len(v) > 0 && v[0] == 'v' {
		v = v[1:]
	}
	if len(v) > maxVersionLen {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if _, err := semver.Parse(v); err != nil {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	cfg := generator.Configs["wander"]
	w.Header().Set("Location", "https://github.com/"+cfg.Repo+"/releases/tag/"+cfg.TagPrefix+v)
	w.WriteHeader(http.StatusFound)
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	if !s.products.Ready() {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = io.WriteString(w, "ok")
}

// NewHTTPServer sets every timeout and discards net/http's own error log,
// which would otherwise write remote addresses to stderr.
func NewHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    8 << 10,
		ErrorLog:          log.New(io.Discard, "", 0),
	}
}
