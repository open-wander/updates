// Package deploy has no code. Its test checks the deployment files and the
// public documents against the rules in AGENTS.md, without parsing HCL.
package deploy

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", rel)) // #nosec G304 -- fixed paths from this test
	if err != nil {
		t.Fatalf("read %s: %v", rel, err)
	}
	return string(b)
}

var spaces = regexp.MustCompile(` +`)

func TestFilesContain(t *testing.T) {
	tests := []struct {
		file string
		want []string
	}{
		{"deploy/updates.nomad.hcl", []string{
			`job "updates"`, `type        = "service"`, `count = 1`,
			`variable "image"`, `REPLACE_WITH_DIGEST`, `variable "datacenters"`, `node_pool = "default"`,
			`port "http" { to = 8080 }`, `port "metrics" { to = 9090 }`,
			`UPDATES_LISTEN`, `UPDATES_METRICS_LISTEN`, `UPDATES_DB`,
			"Host(`updates.openwander.org`)",
			`routers.updates.middlewares=block-exploits@file,updates-ratelimit`,
			`updates-ratelimit.ratelimit.average`, `ratelimit.period`, `ratelimit.burst`,
			`provider = "nomad"`, `path     = "/healthz"`,
			`access_mode     = "single-node-multi-writer"`, `attachment_mode = "file-system"`,
			`destination = "/data"`, `readonly_rootfs = true`,
			`name     = "updates-metrics"`, `"traefik.enable=false"`,
			`shutdown_delay = "5s"`, `kill_timeout = "15s"`,
		}},
		{"deploy/updates-volume.hcl", []string{
			`name      = "updates-data"`, `type      = "host"`, `plugin_id = "mkdir"`, `node_pool = "default"`,
			`access_mode     = "single-node-multi-writer"`, `attachment_mode = "file-system"`,
			`uid  = "65532"`, `gid  = "65532"`, `mode = "0700"`,
		}},
		{"docs/runbook.md", []string{
			"wander volume create", "wander volume status -type host", "healthz",
			"/v1/wander/latest.json", "UPDATES_COUNTING=false", "VACUUM INTO", ".backup",
			"-wal", "-shm", "65532", "workflow_dispatch", "docs/metrics.md",
			"single-node-multi-writer", "count = 1", "nightly backup", "25 minutes",
			"The proxy's access log records update checks like any other request: the connecting IP address, the time, the method, the path, the status and the user agent. It does not record request bodies, so no instance or cluster ID reaches it.",
			"The service's operational logs contain no IP addresses, request headers or instance identifiers.",
			"Rate limiting is applied per IP address in memory and is not recorded.",
		}},
		{"README.md", []string{"docs/runbook.md", "docs/metrics.md"}},
	}
	for _, tt := range tests {
		t.Run(tt.file, func(t *testing.T) {
			// Runs of spaces are collapsed so that alignment by the formatter
			// does not break the test.
			got := spaces.ReplaceAllString(read(t, tt.file), " ")
			for _, w := range tt.want {
				if !strings.Contains(got, spaces.ReplaceAllString(w, " ")) {
					t.Errorf("%s lacks %q", tt.file, w)
				}
			}
		})
	}
}

func TestFilesAvoid(t *testing.T) {
	bad := regexp.MustCompile(`(?i)single-node-single-writer|no scheduled backup|loki|1password|nomadVar|privileged|cap_add|[ \t]+$`)
	for _, f := range []string{
		"deploy/updates.nomad.hcl", "deploy/updates-volume.hcl",
		"docs/runbook.md",
	} {
		if m := bad.FindString(read(t, f)); m != "" {
			t.Errorf("%s contains %q", f, m)
		}
	}
	logWords := regexp.MustCompile(`(?i)log retention|retention of (operational )?logs|logs are (stored|kept)`)
	for _, f := range []string{"docs/runbook.md", "README.md"} {
		if m := logWords.FindString(read(t, f)); m != "" {
			t.Errorf("%s describes log storage: %q", f, m)
		}
	}
	if strings.Contains(read(t, "docs/runbook.md"), "within 10 minutes") {
		t.Error("runbook promises releases within 10 minutes")
	}
}
