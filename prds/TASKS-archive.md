# Norman Tasks Archive

## Phase 1: Foundation

| # | Task | PRD | Status | Notes |
|---|------|-----|--------|-------|
| 1.1 | Go module, Makefile, CI (vet, test, gosec), and a `productfile` package with Go types and a strict validator matching `schema/product-file.schema.json` | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `productfile` package: strict json/v2 Parse, Validate, ValidateAdvisory(product, a), Components map; conformance test runs 36 rows through the schema and Parse; CI with gosec v2.30.0 |
| 1.2 | Shared Go client package: fetch, matching rule, components filter, log messages, opt-out and CI, jittered schedule | [prd-update-check-v1.md](active/prd-update-check-v1.md) | DONE (2026-12-04) | `updatecheck` package (Client.Latest GET, Client.Check POST, Evaluate, messages, Disabled, schedule) plus `productfile.ParseLenient`, `OptOutEnv` and `internal/semver`; standard library only |
