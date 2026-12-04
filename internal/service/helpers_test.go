package service

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// Non-canonical whitespace layouts: re-marshalling would change the bytes.
const wanderJSON = `{
  "product": "wander",
  "latest": "0.1.5",
  "release_notes_url": "https://github.com/open-wander/wander/releases/tag/wander-v0.1.5",
  "min_supported": "0.1.0",
  "advisories": []
}
`

const rambleJSON = `{"product":"ramble",   "latest":"0.6.2","release_notes_url":"https://github.com/open-wander/ramble/releases/tag/v0.6.2","advisories":[]}`

func writeProduct(t *testing.T, dir, product, content string) {
	t.Helper()
	p := filepath.Join(dir, "v1", product)
	if err := os.MkdirAll(p, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "latest.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func goodDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeProduct(t, dir, "wander", wanderJSON)
	writeProduct(t, dir, "ramble", rambleJSON)
	return dir
}

func loadedStore(t *testing.T, dir string) *Store {
	t.Helper()
	src, err := NewDirSource(dir)
	if err != nil {
		t.Fatal(err)
	}
	st := NewStore(src, discardLogger())
	if err := st.Load(t.Context()); err != nil {
		t.Fatal(err)
	}
	return st
}

// memCounter records every Check it is given. err, when set, is returned
// after recording so tests can model a failing store.
type memCounter struct {
	mu     sync.Mutex
	checks []Check
	err    error
}

func (m *memCounter) Record(_ context.Context, c Check) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checks = append(m.checks, c)
	return m.err
}

func (m *memCounter) all() []Check {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.checks)
}

// lockedBuffer lets a slog handler be written from many goroutines.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// testClock is a settable clock safe for concurrent use.
type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

type checkRig struct {
	srv     *Server
	h       http.Handler
	counter *memCounter
	logs    *lockedBuffer
	clock   *testClock
}

func newCheckRig(t *testing.T) *checkRig {
	t.Helper()
	r := &checkRig{counter: &memCounter{}, logs: &lockedBuffer{}}
	logger := slog.New(slog.NewJSONHandler(r.logs, nil))
	r.srv = NewServer(loadedStore(t, goodDir(t)), r.counter, logger)
	r.clock = &testClock{t: time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)}
	r.srv.now = r.clock.now
	r.h = r.srv.Handler()
	return r
}

func postCheck(h http.Handler, contentType, body string) *httptest.ResponseRecorder {
	return postCheckTo(h, "/v1/check", contentType, body)
}

func postCheckTo(h http.Handler, path, contentType, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}
