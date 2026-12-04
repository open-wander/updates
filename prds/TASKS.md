# Norman Tasks

Task status lives only in this file and `TASKS-archive.md`. Scope: the parts
of the update check that live in this repository. The Wander agent side is
built in open-wander/wander.

## Phase 1: Foundation

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 1.1 | Go module, Makefile, CI (vet, test, gosec), and a `productfile` package with Go types and a strict validator matching `schema/product-file.schema.json` | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `productfile` package: strict json/v2 Parse, Validate, ValidateAdvisory(product, a), Components map; conformance test runs 36 rows through the schema and Parse; CI with gosec v2.30.0 |
| 1.2 | Shared Go client package: fetch, matching rule, components filter, log messages, opt-out and CI, jittered schedule | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 1.1. Rules in `docs/product-file.md`. Fetch: 10s timeout, no redirects, 16 KiB, https only; invalid files and entries ignored |

## Phase 2: Generator

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 2.1 | Generator library: published releases and advisories to a product file | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 1.1. Published releases only (no drafts or pre-releases); tag prefix removal; range mapping and `Components:` marker per `docs/product-file.md`; unsupported forms fail the run. Fixtures: saved copies of GHSA-pq9v-vf2c-25hw (server) and GHSA-2wcj-fvx5-m238 (none), and the `<= 0.6.0` / patched `0.6.1` form |
| 2.2 | Generator command and scheduled workflow committing `v1/<product>/latest.json` | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 2.1. Every 15 minutes and on manual dispatch; commits only when a file changed |

## Phase 3: Service

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 3.1 | HTTP service: `GET /v1/{product}/latest.json`, `/releases/{version}`, `/healthz`, product file loading and reload | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 1.1. Owner decision 2026-12-04: files load from https://raw.githubusercontent.com/open-wander/updates/main/v1/<product>/latest.json (the repository must be public before go-live); reload every 10 minutes, keep the last good copy, refuse to start without one. Source-scan test: no client address or header reads (FR-7) |
| 3.2 | `POST /v1/check`: strict parsing, allowlists, `cluster_id` with role `server` only, daily caps, reply with the `wander` file | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 3.1. US-005, US-002a, FR-8 |
| 3.3 | SQLite storage, hourly rollup and deletion, 30-day activity, daily counts | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 3.2. Section 6.3, FR-9; test across a restart |
| 3.4 | Internal metrics endpoint for clusters and agents | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 3.3. US-006; no IDs |

## Phase 4: Deployment

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 4.1 | Container image built and pushed to ghcr.io on each tag | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 3.4 |
| 4.2 | Nomad job spec, runbooks and privacy notice draft | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 4.1. US-007, FR-10, FR-11. Model on Bongo's update job: dynamic host volume with single-writer access, Traefik `observability.accessLogs=false`, rate limit, `block-exploits@file`. Never contact a production cluster; the operator deploys |
