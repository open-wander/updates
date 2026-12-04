# Norman Tasks

Task status lives only in this file and `TASKS-archive.md`. Scope: the parts
of the update check that live in this repository. The Wander agent side is
built in open-wander/wander.

## Phase 1: Foundation — 2 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 2: Generator — 2 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 3: Service

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 3.1 | HTTP service: `GET /v1/{product}/latest.json`, `/releases/{version}`, `/healthz`, product file loading and reload | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `internal/service` (source, store, server) and `cmd/updates`: latest.json served byte for byte without ETag, `/releases/{version}` 302, `/healthz`; startup refuses without every product; reload keeps the last good copy; source-scan test for request data |
| 3.2 | `POST /v1/check`: strict parsing, allowlists, `cluster_id` with role `server` only, daily caps, reply with the `wander` file | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `POST /v1/check` in `internal/service/check.go`: strict json/v2 decode, allowlists, 1 KiB, 415/413/400 fixed bodies, reply = wander file bytes; `Counter` interface (no-op wired), daily caps 256 versions and 1,000,000 requests |
| 3.3 | SQLite storage, hourly rollup and deletion, 30-day activity, daily counts | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `internal/counts` on modernc.org/sqlite (pure Go, BSD-3-Clause): WAL, single connection, STRICT tables, hourly rollup one transaction per day, 30-day and 13-month retention, metrics queries with no IDs; `-db` flag |
| 3.4 | Internal metrics endpoint for clusters and agents | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 3.3. US-006; no IDs |

## Phase 4: Deployment

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 4.1 | Container image built and pushed to ghcr.io on each tag | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 3.4 |
| 4.2 | Nomad job spec, runbooks and privacy notice draft | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 4.1. US-007, FR-10, FR-11. Model on Bongo's update job: dynamic host volume with single-writer access, Traefik `observability.accessLogs=false`, rate limit, `block-exploits@file`. Never contact a production cluster; the operator deploys |
