# updates - the update service behind updates.openwander.org.
#
# The service serves the product files (v1/<product>/latest.json) and counts
# Wander checks (POST /v1/check) in a SQLite file on a host volume. Metrics
# are served on a second port that has no public route.
#
# A Wander or Ramble release needs no deploy. The generate workflow commits
# the new product file within 15 minutes and the service reloads its product
# files every 10 minutes, so a release shows within about 25 minutes. Only a
# new version of the service itself needs a deploy.
#
# Create the volume first: wander volume create deploy/updates-volume.hcl
#
# Deploy, with the image pinned by digest (the digest is in the job summary of
# the release workflow run):
#   wander job run -var image=ghcr.io/open-wander/updates:<version>@sha256:<digest> deploy/updates.nomad.hcl
#
# The metrics port (9090) is registered as a second service with no proxy
# tags. See docs/runbook.md.

variable "image" {
  type = string
  # A placeholder that cannot run. Pass the digest-pinned reference at deploy
  # time with -var.
  default = "ghcr.io/open-wander/updates:0.1.0@sha256:REPLACE_WITH_DIGEST_FROM_RELEASE_SUMMARY"
}

variable "datacenters" {
  type    = list(string)
  default = ["hz-nbg1"]
}

job "updates" {
  type        = "service"
  datacenters = var.datacenters
  node_pool   = "default"

  group "updates" {
    # One instance: the counts and the SQLite file belong to one process.
    # count = 1 is what keeps a single writer: the volume is
    # single-node-multi-writer so that the nightly backup task can mount it
    # read-only while the service runs. Never raise the count. A deploy stops
    # the old allocation before the new one starts, so expect a short outage.
    count = 1

    network {
      port "http" { to = 8080 }
      port "metrics" { to = 9090 }
    }

    volume "data" {
      type            = "host"
      source          = "updates-data"
      access_mode     = "single-node-multi-writer"
      attachment_mode = "file-system"
    }

    restart {
      attempts = 3
      interval = "10m"
      delay    = "15s"
      mode     = "delay"
    }

    shutdown_delay = "5s"

    service {
      name     = "updates"
      port     = "http"
      provider = "nomad"
      tags = [
        "traefik.enable=true",
        "traefik.http.routers.updates.rule=Host(`updates.openwander.org`)",
        "traefik.http.routers.updates.entrypoints=websecure",
        "traefik.http.routers.updates.tls.certresolver=letsencrypt",
        "traefik.http.routers.updates.middlewares=block-exploits@file,updates-ratelimit",

        # No access log for this router: the service never reads client
        # addresses, and the proxy does not record them either.
        "traefik.http.routers.updates.observability.accessLogs=false",

        # Per-address limit, held in memory only. An agent checks once a day,
        # and many agents can share one NAT address, so the limit leaves room
        # for them while capping a single flooder.
        "traefik.http.middlewares.updates-ratelimit.ratelimit.average=30",
        "traefik.http.middlewares.updates-ratelimit.ratelimit.period=1m",
        "traefik.http.middlewares.updates-ratelimit.ratelimit.burst=60",
      ]

      check {
        type     = "http"
        path     = "/healthz"
        interval = "15s"
        timeout  = "3s"
      }
    }

    # Metrics for an internal scraper. Routing is switched off explicitly, so
    # it does not depend on the proxy's default.
    service {
      name     = "updates-metrics"
      port     = "metrics"
      provider = "nomad"
      tags     = ["traefik.enable=false"]
    }

    task "updates" {
      driver = "docker"

      env {
        UPDATES_LISTEN         = ":8080"
        UPDATES_METRICS_LISTEN = ":9090"
        UPDATES_DB             = "/data/updates.db"
        # UPDATES_COUNTING defaults to true. Set it to "false" to stop
        # counting; the product files are still served.
      }

      config {
        image = var.image
        ports = ["http", "metrics"]

        # The image writes only to /data, which is the volume below. Its
        # TMPDIR is /data, so SQLite needs nothing else.
        readonly_rootfs = true
        cap_drop        = ["all"]
      }

      volume_mount {
        volume      = "data"
        destination = "/data"
      }

      kill_timeout = "15s"

      resources {
        cpu    = 100
        memory = 64
      }
    }
  }
}
