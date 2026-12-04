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

func TestRunUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		env  map[string]string
	}{
		{"unknown flag", []string{"-nope"}, nil},
		{"http source", []string{"-source", "http://example.org"}, nil},
		{"bad interval env", nil, map[string]string{"UPDATES_RELOAD_INTERVAL": "soon"}},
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
	code := run(t.Context(), []string{"-source-dir", t.TempDir()}, noEnv, &out, nil)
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
	ready := make(chan net.Addr, 1)
	done := make(chan int, 1)
	var out bytes.Buffer
	go func() {
		done <- run(ctx, []string{"-listen", "127.0.0.1:0", "-source-dir", fixtures}, noEnv, &out, ready)
	}()
	var addr net.Addr
	select {
	case addr = <-ready:
	case code := <-done:
		t.Fatalf("exited early with %d", code)
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr.String()+"/v1/wander/latest.json", nil)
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
	cancel()
	if code := <-done; code != 0 {
		t.Errorf("exit %d", code)
	}
}

// stubBackoff removes the startup wait for one test and restores it after.
func stubBackoff(t *testing.T) {
	t.Helper()
	old := startupBackoff
	startupBackoff = func(context.Context, int) error { return nil }
	t.Cleanup(func() { startupBackoff = old })
}
