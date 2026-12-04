# Norman Tasks

Task status lives only in this file and `TASKS-archive.md`. Scope: the parts
of the update check that live in this repository. The Wander agent side is
built in open-wander/wander.

## Phase 1: Foundation — 2 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 2: Generator — 2 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 3: Service — 4 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 4: Deployment

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 4.1 | Container image built and pushed to ghcr.io on each tag | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | Dockerfile (golang 1.27.4 and distroless static-debian13 nonroot, both by digest), release.yml pushes ghcr.io/open-wander/updates on `vX.Y.Z` tags with the digest in the job summary, CI builds the image on PRs; `-counting`/`UPDATES_COUNTING`, `-version` |
| 4.2 | Nomad job spec, runbooks and privacy notice draft | [prd-update-check-v1.md](active/prd-update-check-v1.md) | TODO | Needs: 4.1. US-007, FR-10, FR-11. Model on Bongo's update job: dynamic host volume with single-writer access, Traefik `observability.accessLogs=false`, rate limit, `block-exploits@file`. Never contact a production cluster; the operator deploys |
