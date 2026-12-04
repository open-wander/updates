# Verification

## 2026-12-04 - Update check v1 (prds/done/prd-update-check-v1.md)

Scope: the parts built in this repository. The Wander agent side (US-001 to
US-004 agent behaviour) is built in open-wander/wander and is not verified
here. FR-10 is met by the existing Wander privacy notice, maintained outside
this repository.

Rigor: single verifier per requirement, advisor model. Each verifier read the
implementation and ran the relevant tests with `go test -race`.

| Requirement | Verdict | Notes |
|---|---|---|
| US-001 client package (`updatecheck`) | PASS | Timeout, no redirects, 16 KiB cap, messages, URL allowlist, opt-outs, schedule |
| US-002 cluster ID, service side | PASS | Accepted only with role server; no table links agent and cluster IDs |
| US-005 receive and count checks | PASS | Minor: the log test does not assert that RemoteAddr or header values are absent; the source scan covers it |
| US-006 metrics | PASS | Golden output test; separate listener; no ID query |
| US-007 run on Wander | PASS | Single instance rests on count = 1 and single-node-writer, checked as text only |
| 6.3 storage and retention | PASS | Was PARTIAL: no test rolled up across a restart. Fixed by TestRollupAcrossRestart |
| 6.4 generator (FR-12, FR-13) | PASS | Fixture test for GHSA-pq9v-vf2c-25hw and GHSA-2wcj-fvx5-m238 against the schema |
| FR-5, FR-6 untrusted replies | PASS | "Cannot act" rests on the package having no such code path |
| FR-7 no addresses or headers | PASS | Source scan test plus scanner self-test |
| FR-8, FR-9 caps and deletion | PASS | Boundary tests at midnight UTC, 30/31 days, 13 months |
| FR-11 documentation | PASS | Minor: the deploy test's avoid-scan does not cover docs/metrics.md or AGENTS.md |

Result: 11 PASS, 0 PARTIAL, 0 FAIL (one PARTIAL fixed, see below).

Gap found and fixed: the PRD's testing section asks for the rollup across a
restart to be tested. TestRestartKeepsData reopened the database without
rolling up, and TestRunRollsUpAtStartAndOnTicks rolled up on a database that
was never closed. internal/counts TestRollupAcrossRestart now records checks
before and after a close and reopen, rolls up, and checks that the day's
counts include both and that agents seen before the restart are not new.
