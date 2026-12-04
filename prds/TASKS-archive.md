# Norman Tasks Archive

## Phase 1: Foundation

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 1.1 | Go module, Makefile, CI (vet, test, gosec), and a `productfile` package with Go types and a strict validator matching `schema/product-file.schema.json` | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `productfile` package: strict json/v2 Parse, Validate, ValidateAdvisory(product, a), Components map; conformance test runs 36 rows through the schema and Parse; CI with gosec v2.30.0 |
| 1.2 | Shared Go client package: fetch, matching rule, components filter, log messages, opt-out and CI, jittered schedule | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `updatecheck` package (Client.Latest GET, Client.Check POST, Evaluate, messages, Disabled, schedule) plus `productfile.ParseLenient`, `OptOutEnv` and `internal/semver`; standard library only |

## Phase 2: Generator

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 2.1 | Generator library: published releases and advisories to a product file | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `generator` package: Build, DecodeReleases, DecodeAdvisories, Marshal, per-product Configs; fatal errors return no file, marker problems return the file plus an error; fixtures from published Ramble and Wander data |
| 2.2 | Generator command and scheduled workflow committing `v1/<product>/latest.json` | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `cmd/generate` and `.github/workflows/generate.yml`: every 15 minutes and on dispatch; a failed product keeps its last good file, the others are committed, then the job fails |

## Phase 3: Service

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 3.1 | HTTP service: `GET /v1/{product}/latest.json`, `/releases/{version}`, `/healthz`, product file loading and reload | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `internal/service` (source, store, server) and `cmd/updates`: latest.json served byte for byte without ETag, `/releases/{version}` 302, `/healthz`; startup refuses without every product; reload keeps the last good copy; source-scan test for request data |
| 3.2 | `POST /v1/check`: strict parsing, allowlists, `cluster_id` with role `server` only, daily caps, reply with the `wander` file | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `POST /v1/check` in `internal/service/check.go`: strict json/v2 decode, allowlists, 1 KiB, 415/413/400 fixed bodies, reply = wander file bytes; `Counter` interface (no-op wired), daily caps 256 versions and 1,000,000 requests |
| 3.3 | SQLite storage, hourly rollup and deletion, 30-day activity, daily counts | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `internal/counts` on modernc.org/sqlite (pure Go, BSD-3-Clause): WAL, single connection, STRICT tables, hourly rollup one transaction per day, 30-day and 13-month retention, metrics queries with no IDs; `-db` flag |
| 3.4 | Internal metrics endpoint for clusters and agents | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `internal/metrics` on a second listener (`-metrics-listen`, default 127.0.0.1:9090): Prometheus text by hand, yesterday and 30-day gauges plus `_all` totals, product loaded gauge; `docs/metrics.md` |

## Phase 4: Deployment

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 4.1 | Container image built and pushed to ghcr.io on each tag | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | Dockerfile (golang 1.27.4 and distroless static-debian13 nonroot, both by digest), release.yml pushes ghcr.io/open-wander/updates on `vX.Y.Z` tags with the digest in the job summary, CI builds the image on PRs; `-counting`/`UPDATES_COUNTING`, `-version` |
| 4.2 | Wander job specification, volume specification and runbook | [prd-update-check-v1.md](done/prd-update-check-v1.md) | DONE (2026-12-04) | `deploy/updates.nomad.hcl` (one instance, single-node-writer host volume at /data, read-only root, Traefik access log off and rate limit, metrics service with traefik.enable=false), `deploy/updates-volume.hcl`, `docs/runbook.md`. Privacy notice dropped: each product has its own (owner, 2026-12-04) |
