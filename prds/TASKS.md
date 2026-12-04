# Norman Tasks

Task status lives only in this file and `TASKS-archive.md`. Scope: the parts
of the update check that live in this repository. The Wander agent side is
built in open-wander/wander.

## Phase 1: Foundation — 2 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 2: Generator — 2 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 3: Service — 4 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 4: Deployment — 2 tasks completed 2026-12-04 (see [TASKS-archive.md](TASKS-archive.md))

## Phase 5: Ramble counting

PRD: [prd-ramble-check.md](active/prd-ramble-check.md). The Ramble side (section 5 of the PRD) is built in open-wander/ramble. FR-R3 (Ramble privacy notice) is the owner's.

| # | Task | PRD | Status | Notes |
|---|---|---|---|---|
| 5.1 | Schema migration: `product` column on `seen`, `agents` and `daily_counts`, existing rows become `wander`; rollup, retention and queries per product; migration tested against a v0.1.0 database | [prd-ramble-check.md](active/prd-ramble-check.md) US-R2, FR-R1 | DONE (2026-12-04) | Migration 2 rebuilds seen, agents and daily_counts with `product` (existing rows `wander`), keys include product; Record refuses unknown products and cluster rows for non-wander; queries take a product; metrics output unchanged |
| 5.2 | `POST /v1/{product}/check`: Ramble rules (role `server`/`cli`, no `cluster_id`), `/v1/wander/check` alias, `/v1/check` unchanged, per-product daily caps, source scan and log tests cover the route (needs 5.1) | [prd-ramble-check.md](active/prd-ramble-check.md) US-R1, FR-R2 | DONE (2026-12-04) | `POST /v1/{product}/check` (unknown product 404 before the body is read), `/v1/check` and `/v1/wander/check` share one handler; roles from productfile.Components; cluster_id Wander servers only; caps per product |
| 5.3 | Metrics per product, existing Wander series unchanged; `docs/metrics.md` (needs 5.1) | [prd-ramble-check.md](active/prd-ramble-check.md) US-R3 | DONE (2026-12-04) | Six `updates_ramble_*` families mirror the Wander agent families; Wander output byte-identical (golden prefix); docs/metrics.md explains why Wander has no product label |
| 5.4 | `updatecheck` sends a check for any product to `/v1/{product}/check`; README and runbook describe the endpoint (needs 5.2) | [prd-ramble-check.md](active/prd-ramble-check.md) US-R4, FR-R4 | DONE (2026-12-04) | `Client.CheckProduct(ctx, product, body)` posts to `/v1/<product>/check`, refuses an unknown product without a request; README and runbook (counting off, schema upgrade before rollback) |
