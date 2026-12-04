package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fixtures = "../../internal/service/testdata"

func noEnv(string) string { return "" }

// dbEnv points the counter database at a fresh temporary file.
func dbEnv(t *testing.T) func(string) string {
	path := filepath.Join(t.TempDir(), "updates.db")
	return func(k string) string {
		if k == "UPDATES_DB" {
			return path
		}
		return ""
	}
}

func TestRunUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"unknown flag", []string{"-nope"}, nil},
		{"http source", []string{"-source", "http://example.org"}, nil},
		{"bad interval env", nil, map[string]string{"UPDATES_RELOAD_INTERVAL": "soon"}},
		{"same metrics address", []string{"-listen", "127.0.0.1:1", "-metrics-listen", "127.0.0.1:1"}, nil},
		{"zero interval", []string{"-reload-interval", "0s"}, nil},
		{"missing dir", []string{"-source-dir", filepath.Join(t.TempDir(), "x")}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if code := run(t.Context(), tt.args, func(k string) string { return tt.env[k] }, &out, nil); code != 2 {
				t.Errorf("exit %d", code)
			}
		})
	}
}

func TestRunRefusesToStartWithoutProductFiles(t *testing.T) {
	stubBackoff(t)
	var out bytes.Buffer
	code := run(t.Context(), []string{"-source-dir", t.TempDir()}, dbEnv(t), &out, nil)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), "ramble") && !strings.Contains(out.String(), "wander") {
		t.Errorf("log does not name a product: %s", out.String())
	}
}

func TestRunServesAndShutsDown(t *testing.T) {
	stubBackoff(t)
	ctx, cancel := context.WithCancel(t.Context())
	ready := make(chan Addrs, 1)
	done := make(chan int, 1)
	var out bytes.Buffer
	go func() {
		done <- run(ctx, []string{"-listen", "127.0.0.1:0", "-metrics-listen", "127.0.0.1:0", "-source-dir", fixtures}, dbEnv(t), &out, ready)
	}()
	var addrs Addrs
	select {
	case addrs = <-ready:
	case code := <-done:
		t.Fatalf("exited early with %d", code)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addrs.Public.String()+"/v1/wander/latest.json", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	want, _ := os.ReadFile(filepath.Join(fixtures, "v1", "wander", "latest.json"))
	if resp.StatusCode != 200 || !bytes.Equal(body, want) {
		t.Errorf("status %d, body differs", resp.StatusCode)
	}
	for path, want := range map[string]struct {
		addr   net.Addr
		status int
	}{
		"/metrics": {addrs.Metrics, 200},
	} {
		mreq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+want.addr.String()+path, nil)
		mresp, err := http.DefaultClient.Do(mreq)
		if err != nil {
			t.Fatal(err)
		}
		mresp.Body.Close()
		if mresp.StatusCode != want.status || mresp.Header.Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" {
			t.Errorf("metrics: status %d, type %q", mresp.StatusCode, mresp.Header.Get("Content-Type"))
		}
	}
	// The public port must not serve metrics.
	preq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addrs.Public.String()+"/metrics", nil)
	presp, err := http.DefaultClient.Do(preq)
	if err != nil {
		t.Fatal(err)
	}
	presp.Body.Close()
	if presp.StatusCode != 404 {
		t.Errorf("public /metrics: status %d", presp.StatusCode)
	}
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
}

func TestRunExitsWhenDatabaseCannotOpen(t *testing.T) {
	var out bytes.Buffer
	bad := filepath.Join(t.TempDir(), "missing", "updates.db")
	code := run(t.Context(), []string{"-db", bad, "-source-dir", fixtures}, noEnv, &out, nil)
	if code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(out.String(), "database open failed") || strings.Contains(out.String(), bad) {
		t.Errorf("log: %s", out.String())
	}
}

// stubBackoff removes the startup wait for one test and restores it after.
func stubBackoff(t *testing.T) {
	t.Helper()
	old := startupBackoff
	startupBackoff = func(context.Context, int) error { return nil }
	t.Cleanup(func() { startupBackoff = old })
}
