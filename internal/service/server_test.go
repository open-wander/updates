package service

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func serve(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestLatestServesStoredBytes(t *testing.T) {
	h := NewServer(loadedStore(t, goodDir(t)), NopCounter{}, discardLogger()).Handler()
	for product, want := range map[string]string{"wander": wanderJSON, "ramble": rambleJSON} {
		for _, method := range []string{"GET", "HEAD"} {
			t.Run(product+"/"+method, func(t *testing.T) {
				rec := serve(t, h, method, "/v1/"+product+"/latest.json")
				if rec.Code != 200 {
					t.Fatalf("status %d", rec.Code)
				}
				if got := rec.Header().Get("Content-Type"); got != "application/json" {
					t.Errorf("content type %q", got)
				}
				if got := rec.Header().Get("Cache-Control"); got != "public, max-age=300" {
					t.Errorf("cache control %q", got)
				}
				if rec.Header().Get("ETag") != "" {
					t.Error("ETag must not be sent")
				}
				if got := rec.Header().Get("Content-Length"); got != strconv.Itoa(len(want)) {
					t.Errorf("content length %q", got)
				}
				if method == "GET" && !bytes.Equal(rec.Body.Bytes(), []byte(want)) {
					t.Error("body differs from stored bytes")
				}
			})
		}
	}
}

func TestHeadHasNoBodyOverTheWire(t *testing.T) {
	srv := httptest.NewServer(NewServer(loadedStore(t, goodDir(t)), NopCounter{}, discardLogger()).Handler())
	defer srv.Close()
	req, _ := http.NewRequestWithContext(t.Context(), http.MethodHead, srv.URL+"/v1/wander/latest.json", nil)
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if len(body) != 0 || resp.ContentLength != int64(len(wanderJSON)) {
		t.Errorf("body %d bytes, content length %d", len(body), resp.ContentLength)
	}
}

func TestRoutingStatuses(t *testing.T) {
	h := NewServer(loadedStore(t, goodDir(t)), NopCounter{}, discardLogger()).Handler()
	tests := []struct {
		method, target string
		code           int
		allow          string
	}{
		{"GET", "/v1/other/latest.json", 404, ""},
		{"GET", "/v1/wander/other.json", 404, ""},
		{"GET", "/nothing", 404, ""},
		{"GET", "/", 404, ""},
		{"POST", "/v1/wander/latest.json", 405, "GET, HEAD"},
		{"PUT", "/releases/0.1.5", 405, "GET, HEAD"},
		{"POST", "/healthz", 405, "GET, HEAD"},
		{"GET", "/healthz", 200, ""},
		{"GET", "/v1/wander/../ramble/latest.json", 404, ""},
		{"GET", "//v1/wander/latest.json", 404, ""},
		{"GET", "/v1/./wander/latest.json", 404, ""},
		{"GET", "/releases/../x", 404, ""},
		{"POST", "/v1/other/check", 404, ""},
		{"POST", "/v1/Wander/check", 404, ""},
		{"GET", "/v1/ramble/check", 405, "POST"},
		{"GET", "/v1/check", 405, "POST"},
		// The mux answers the method before the handler can look at the
		// product, so an unknown product is 405 for a wrong method.
		{"GET", "/v1/other/check", 405, "POST"},
		{"POST", "/v1/ramble/check/", 404, ""},
		{"POST", "/v1/ramble/../wander/check", 404, ""},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			rec := serve(t, h, tt.method, tt.target)
			if rec.Code != tt.code {
				t.Fatalf("status %d, want %d", rec.Code, tt.code)
			}
			if got := rec.Header().Get("Allow"); got != tt.allow {
				t.Errorf("Allow %q, want %q", got, tt.allow)
			}
			if rec.Header().Get("Location") != "" {
				t.Error("unexpected Location")
			}
			if tt.code != 200 {
				body := rec.Body.String()
				if len(body) > 40 || strings.ContainsAny(body, "<") || strings.Contains(body, "other") || strings.Contains(body, "nothing") {
					t.Errorf("body not fixed and short: %q", body)
				}
			}
		})
	}
}

func TestHealthzBody(t *testing.T) {
	h := NewServer(loadedStore(t, goodDir(t)), NopCounter{}, discardLogger()).Handler()
	if got := serve(t, h, "GET", "/healthz").Body.String(); got != "ok" {
		t.Errorf("body %q", got)
	}
}

type notReady struct{}

func (notReady) Get(string) (Entry, bool) { return Entry{}, false }
func (notReady) Ready() bool              { return false }

func TestHealthzNotReady(t *testing.T) {
	h := NewServer(notReady{}, NopCounter{}, discardLogger()).Handler()
	if rec := serve(t, h, "GET", "/healthz"); rec.Code != 503 {
		t.Errorf("status %d", rec.Code)
	}
	if rec := serve(t, h, "GET", "/v1/wander/latest.json"); rec.Code != 404 {
		t.Errorf("status %d", rec.Code)
	}
}

func TestReleasesRedirect(t *testing.T) {
	h := NewServer(loadedStore(t, goodDir(t)), NopCounter{}, discardLogger()).Handler()
	tests := []struct {
		name, target string
		code         int
		location     string
	}{
		{"plain", "/releases/0.1.5", 302, "https://github.com/open-wander/wander/releases/tag/wander-v0.1.5"},
		{"v prefix", "/releases/v0.1.5", 302, "https://github.com/open-wander/wander/releases/tag/wander-v0.1.5"},
		{"prerelease", "/releases/1.0.0-rc.1", 302, "https://github.com/open-wander/wander/releases/tag/wander-v1.0.0-rc.1"},
		{"double v", "/releases/vv0.1.5", 404, ""},
		{"two parts", "/releases/0.1", 404, ""},
		{"build metadata", "/releases/0.1.5+build", 404, ""},
		{"overlong", "/releases/" + strings.Repeat("1", 65) + ".0.0", 404, ""},
		{"encoded dots", "/releases/%2e%2e%2f", 404, ""},
		{"encoded traversal", "/releases/..%2Fetc", 404, ""},
		{"encoded slash", "/releases/0.1.5%2Fx", 404, ""},
		{"empty", "/releases/", 404, ""},
	}
	for _, tt := range tests {
		for _, method := range []string{"GET", "HEAD"} {
			t.Run(tt.name+"/"+method, func(t *testing.T) {
				rec := serve(t, h, method, tt.target)
				if rec.Code != tt.code {
					t.Fatalf("status %d, want %d", rec.Code, tt.code)
				}
				if got := rec.Header().Get("Location"); got != tt.location {
					t.Errorf("Location %q, want %q", got, tt.location)
				}
				if tt.code == 302 && rec.Body.Len() != 0 {
					t.Error("redirect has a body")
				}
			})
		}
	}
}

// A real client normalises paths before sending, so write raw request lines.
func TestRawRequestLinesDoNotEchoPath(t *testing.T) {
	srv := httptest.NewServer(NewServer(loadedStore(t, goodDir(t)), NopCounter{}, discardLogger()).Handler())
	defer srv.Close()
	for _, target := range []string{"/releases/../secret", "//v1/wander/latest.json", "/v1/./wander/latest.json", "/releases/%2e%2e/secret", "/a/../../b"} {
		t.Run(target, func(t *testing.T) {
			conn, err := net.Dial("tcp", srv.Listener.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_, _ = io.WriteString(conn, "GET "+target+" HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
			raw, _ := io.ReadAll(bufio.NewReader(conn))
			resp := string(raw)
			if strings.Contains(resp, "secret") || strings.Contains(resp, "Location") {
				t.Errorf("response echoes the request: %q", resp)
			}
			if !strings.HasPrefix(resp, "HTTP/1.1 404") {
				t.Errorf("want 404, got %q", strings.SplitN(resp, "\r\n", 2)[0])
			}
		})
	}
}

func TestNewHTTPServer(t *testing.T) {
	s := NewHTTPServer(":0", http.NotFoundHandler())
	if s.ReadHeaderTimeout == 0 || s.ReadTimeout == 0 || s.WriteTimeout == 0 || s.IdleTimeout == 0 || s.MaxHeaderBytes == 0 {
		t.Error("timeouts and header limit must be set")
	}
	if s.ErrorLog == nil {
		t.Fatal("ErrorLog is nil, net/http would log remote addresses to stderr")
	}
	if s.ErrorLog.Writer() != io.Discard {
		t.Error("ErrorLog must write to io.Discard")
	}
}

func TestConcurrentReloadAndServe(t *testing.T) {
	dir := goodDir(t)
	st := loadedStore(t, dir)
	h := NewServer(st, NopCounter{}, discardLogger()).Handler()
	var wg sync.WaitGroup
	done := make(chan struct{})
	wg.Go(func() {
		defer close(done)
		for range 50 {
			st.Reload(t.Context())
		}
	})
	for range 8 {
		wg.Go(func() {
			for {
				select {
				case <-done:
					return
				default:
				}
				rec := serve(t, h, "GET", "/v1/wander/latest.json")
				if rec.Code != 200 || rec.Body.String() != wanderJSON {
					t.Error("bad response during reload")
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestPublicListenerDoesNotServeMetrics(t *testing.T) {
	st := loadedStore(t, goodDir(t))
	h := NewServer(st, NopCounter{}, discardLogger()).Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status %d", rec.Code)
	}
}
