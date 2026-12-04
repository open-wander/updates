package service

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/open-wander/updates/productfile"
)

func newTestStore(t *testing.T, dir string) (*Store, *bytes.Buffer) {
	t.Helper()
	src, err := NewDirSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	return NewStore(src, slog.New(slog.NewJSONHandler(&buf, nil))), &buf
}

func TestLoadRefusals(t *testing.T) {
	secret := "SECRET-CONTENT-MARKER"
	tests := []struct {
		name    string
		setup   func(dir string)
		product string
		class   string
	}{
		{"missing file", func(dir string) { _ = os.Remove(filepath.Join(dir, "v1", "ramble", "latest.json")) }, "ramble", "fetch"},
		{"invalid file", func(dir string) { writeProduct(t, dir, "wander", `{"product":"wander","x":"`+secret+`"}`) }, "wander", "parse"},
		{"product mismatch", func(dir string) { writeProduct(t, dir, "ramble", wanderJSON) }, "ramble", "product-mismatch"},
		{"oversize", func(dir string) {
			writeProduct(t, dir, "wander", strings.Repeat(" ", productfile.MaxSize+1))
		}, "wander", "size"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := goodDir(t)
			tt.setup(dir)
			st, _ := newTestStore(t, dir)
			err := st.Load(t.Context())
			if err == nil {
				t.Fatal("expected error")
			}
			if !strings.Contains(err.Error(), tt.product) || !strings.Contains(err.Error(), tt.class) {
				t.Errorf("error %q lacks product or class", err)
			}
			if strings.Contains(err.Error(), secret) || strings.Contains(err.Error(), dir) {
				t.Errorf("error leaks content or path: %q", err)
			}
			if st.Ready() {
				t.Error("must not be ready")
			}
		})
	}
}

func TestLoadStoresBytesAndFile(t *testing.T) {
	st := loadedStore(t, goodDir(t))
	e, ok := st.Get("ramble")
	if !ok || string(e.Bytes) != rambleJSON || e.File == nil || e.File.Product != "ramble" {
		t.Fatalf("entry %+v ok=%v", e, ok)
	}
	if _, ok := st.Get("nope"); ok {
		t.Error("unknown product found")
	}
	if !st.Ready() {
		t.Error("not ready")
	}
}

func TestReloadKeepsLastGoodCopy(t *testing.T) {
	const marker = "SECRET-CONTENT-MARKER"
	tests := []struct {
		name   string
		bad    func(dir string)
		reason string
	}{
		{"unparseable", func(dir string) { writeProduct(t, dir, "wander", `{"`+marker+`"`) }, "parse"},
		{"mismatch", func(dir string) { writeProduct(t, dir, "wander", rambleJSON) }, "product-mismatch"},
		{"oversize", func(dir string) { writeProduct(t, dir, "wander", strings.Repeat(marker, 2000)) }, "size"},
		{"missing", func(dir string) { _ = os.Remove(filepath.Join(dir, "v1", "wander", "latest.json")) }, "fetch"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := goodDir(t)
			st, buf := newTestStore(t, dir)
			if err := st.Load(t.Context()); err != nil {
				t.Fatal(err)
			}
			tt.bad(dir)
			st.Reload(t.Context())
			e, _ := st.Get("wander")
			if string(e.Bytes) != wanderJSON {
				t.Error("last good copy lost")
			}
			lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
			if len(lines) != 1 || !strings.Contains(lines[0], `"product":"wander"`) || !strings.Contains(lines[0], `"reason":"`+tt.reason+`"`) {
				t.Errorf("log lines %q", lines)
			}
			if strings.Contains(buf.String(), marker) || strings.Contains(buf.String(), dir) {
				t.Error("log leaks content or path")
			}
		})
	}
}

func TestRunPicksUpGoodFileOnTick(t *testing.T) {
	dir := goodDir(t)
	st, _ := newTestStore(t, dir)
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	updated := strings.Replace(wanderJSON, "0.1.5", "0.1.6", 1)
	writeProduct(t, dir, "wander", updated)

	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(t.Context())
	finished := make(chan struct{})
	go func() { st.Run(ctx, ticks); close(finished) }()
	ticks <- time.Time{}
	// The second send only completes once the first Reload has returned.
	ticks <- time.Time{}
	cancel()
	<-finished
	if e, _ := st.Get("wander"); string(e.Bytes) != updated {
		t.Error("new copy not picked up")
	}
}

func TestStartupRetriesThenFails(t *testing.T) {
	dir := goodDir(t)
	_ = os.Remove(filepath.Join(dir, "v1", "ramble", "latest.json"))
	st, _ := newTestStore(t, dir)
	var waits []int
	wait := func(_ context.Context, n int) error { waits = append(waits, n); return nil }
	err := st.Startup(t.Context(), 4, wait)
	if err == nil || !strings.Contains(err.Error(), "ramble") {
		t.Fatalf("err %v", err)
	}
	if len(waits) != 3 {
		t.Errorf("waits %v", waits)
	}
}

func TestStartupSucceedsOnRetry(t *testing.T) {
	dir := goodDir(t)
	p := filepath.Join(dir, "v1", "ramble", "latest.json")
	_ = os.Remove(p)
	st, _ := newTestStore(t, dir)
	wait := func(context.Context, int) error { writeProduct(t, dir, "ramble", rambleJSON); return nil }
	if err := st.Startup(t.Context(), 3, wait); err != nil {
		t.Fatal(err)
	}
	if !st.Ready() {
		t.Error("not ready")
	}
}

func TestStartupStopsWhenWaitFails(t *testing.T) {
	dir := goodDir(t)
	_ = os.Remove(filepath.Join(dir, "v1", "ramble", "latest.json"))
	st, _ := newTestStore(t, dir)
	boom := errors.New("cancelled")
	if err := st.Startup(t.Context(), 5, func(context.Context, int) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("err %v", err)
	}
}

func TestHTTPSourceLimits(t *testing.T) {
	var hits atomic.Int32
	var handler http.HandlerFunc
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		handler(w, r)
	}))
	defer srv.Close()
	src, err := NewHTTPSource(srv.URL, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		handler http.HandlerFunc
		class   string
	}{
		{"ok", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(wanderJSON)) }, ""},
		{"exactly max", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, productfile.MaxSize)) }, ""},
		{"oversize", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(make([]byte, productfile.MaxSize+1)) }, "size"},
		{"redirect", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/elsewhere", http.StatusFound) }, "status"},
		{"404", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(404) }, "status"},
		{"500", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, "status"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler = tt.handler
			hits.Store(0)
			_, err := src.Fetch(t.Context(), "wander")
			if tt.class == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			var fe *FetchError
			if !errors.As(err, &fe) || fe.Class != tt.class {
				t.Fatalf("err %v, want class %s", err, tt.class)
			}
			if hits.Load() != 1 {
				t.Errorf("hits %d: redirect followed or retried", hits.Load())
			}
		})
	}
}

func TestHTTPSourceRequestShape(t *testing.T) {
	var gotPath string
	var gotAuth bool
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, gotAuth = r.Header["Authorization"]
		_, _ = w.Write([]byte(wanderJSON))
	}))
	defer srv.Close()
	src, _ := NewHTTPSource(srv.URL+"/base", srv.Client())
	if _, err := src.Fetch(t.Context(), "wander"); err != nil {
		t.Fatal(err)
	}
	if gotPath != "/base/v1/wander/latest.json" || gotAuth {
		t.Errorf("path %q auth %v", gotPath, gotAuth)
	}
}

func TestHTTPSourceRefusals(t *testing.T) {
	for _, base := range []string{"http://example.org", "ftp://example.org", "example.org", "", "https://", "file:///tmp"} {
		if _, err := NewHTTPSource(base, nil); err == nil {
			t.Errorf("%q accepted", base)
		}
	}
}

func TestNewSource(t *testing.T) {
	dir := t.TempDir()
	if _, err := NewSource("file://"+dir, "", nil); err != nil {
		t.Errorf("file source: %v", err)
	}
	if _, err := NewSource("", dir, nil); err != nil {
		t.Errorf("dir source: %v", err)
	}
	if _, err := NewSource("http://example.org", "", nil); err == nil {
		t.Error("http accepted")
	}
	if _, err := NewSource("https://example.org", "", nil); err != nil {
		t.Errorf("https: %v", err)
	}
	if _, err := NewSource("", filepath.Join(dir, "missing"), nil); err == nil {
		t.Error("missing dir accepted")
	}
}
