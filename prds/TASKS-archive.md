# Norman Tasks Archive

## Phase 1: Foundation

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 1.1 | Go module, Makefile, CI (vet, test, gosec), and a `productfile` package with Go types and a strict validator matching `schema/product-file.schema.json` | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `productfile` package: strict json/v2 Parse, Validate, ValidateAdvisory(product, a), Components map; conformance test runs 36 rows through the schema and Parse; CI with gosec v2.30.0 |
| 1.2 | Shared Go client package: fetch, matching rule, components filter, log messages, opt-out and CI, jittered schedule | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `updatecheck` package (Client.Latest GET, Client.Check POST, Evaluate, messages, Disabled, schedule) plus `productfile.ParseLenient`, `OptOutEnv` and `internal/semver`; standard library only |

## Phase 2: Generator

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 2.1 | Generator library: published releases and advisories to a product file | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `generator` package: Build, DecodeReleases, DecodeAdvisories, Marshal, per-product Configs; fatal errors return no file, marker problems return the file plus an error; fixtures from published Ramble and Wander data |
| 2.2 | Generator command and scheduled workflow committing `v1/<product>/latest.json` | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `cmd/generate` and `.github/workflows/generate.yml`: every 15 minutes and on dispatch; a failed product keeps its last good file, the others are committed, then the job fails |
