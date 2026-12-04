package main

import (
	"bytes"
	"context"
	"io"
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
		{"bad counting env", nil, map[string]string{"UPDATES_COUNTING": "maybe"}},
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

const checkBody = `{"version":"1.2.3","os":"linux","arch":"amd64","role":"server","instance_id":"a1b2c3d4e5f60718293a4b5c6d7e8f90"}`

func TestRunServesAndShutsDown(t *testing.T) {
	missingDB := filepath.Join(t.TempDir(), "missing", "updates.db")
	tests := []struct {
		name         string
		extraArgs    []string
		env          func(*testing.T) func(string) string
		wantCountOff int // occurrences of "counting off" in the log
	}{
		{"counting on by default", nil, dbEnv, 0},
		{"counting off by flag", []string{"-counting=false", "-db", missingDB}, func(*testing.T) func(string) string { return noEnv }, 1},
		{"counting off by env", nil, func(*testing.T) func(string) string {
			return func(k string) string {
				switch k {
				case "UPDATES_COUNTING":
					return "false"
				case "UPDATES_DB":
					return missingDB
				}
				return ""
			}
		}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubBackoff(t)
			ctx, cancel := context.WithCancel(t.Context())
			ready := make(chan Addrs, 1)
			done := make(chan int, 1)
			var out bytes.Buffer
			args := append([]string{"-listen", "127.0.0.1:0", "-metrics-listen", "127.0.0.1:0", "-source-dir", fixtures}, tt.extraArgs...)
			env := tt.env(t)
			go func() { done <- run(ctx, args, env, &out, ready) }()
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
			creq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addrs.Public.String()+"/v1/check", strings.NewReader(checkBody))
			creq.Header.Set("Content-Type", "application/json")
			cresp, err := http.DefaultClient.Do(creq)
			if err != nil {
				t.Fatal(err)
			}
			cbody, _ := io.ReadAll(cresp.Body)
			cresp.Body.Close()
			if cresp.StatusCode != 200 || !bytes.Equal(cbody, want) {
				t.Errorf("check: status %d, body differs", cresp.StatusCode)
			}
			mreq, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addrs.Metrics.String()+"/metrics", nil)
			mresp, err := http.DefaultClient.Do(mreq)
			if err != nil {
				t.Fatal(err)
			}
			mbody, _ := io.ReadAll(mresp.Body)
			mresp.Body.Close()
			if mresp.StatusCode != 200 || mresp.Header.Get("Content-Type") != "text/plain; version=0.0.4; charset=utf-8" {
				t.Errorf("metrics: status %d, type %q", mresp.StatusCode, mresp.Header.Get("Content-Type"))
			}
			if !bytes.Contains(mbody, []byte("updates_product_file_loaded")) {
				t.Errorf("metrics lack updates_product_file_loaded")
			}
			if !bytes.Contains(mbody, []byte("updates_ramble_agents_seen_yesterday")) {
				t.Errorf("metrics lack the Ramble families")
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
			if n := strings.Count(out.String(), "counting off"); n != tt.wantCountOff {
				t.Errorf("%d counting off lines, want %d: %s", n, tt.wantCountOff, out.String())
			}
			if strings.Contains(out.String(), "missing") {
				t.Errorf("log names the database path: %s", out.String())
			}
		})
	}
}

func TestRunVersion(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"flag", []string{"-version"}, nil},
		{"bad interval env is ignored", []string{"-version"}, map[string]string{"UPDATES_RELOAD_INTERVAL": "soon"}},
		{"bad counting env is ignored", []string{"-version"}, map[string]string{"UPDATES_COUNTING": "maybe"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			if code := run(t.Context(), tt.args, func(k string) string { return tt.env[k] }, &out, nil); code != 0 {
				t.Fatalf("exit %d", code)
			}
			if out.String() != "dev\n" {
				t.Errorf("output %q", out.String())
			}
		})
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
