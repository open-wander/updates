# PRD: Count Ramble installations

Status: approved by the owner, 2026-12-04.

## 1. Introduction

The update service counts Wander agents through `POST /v1/check`. Ramble reads
its product file with an uncounted `GET`. This PRD adds counting for Ramble, so
the project knows how many Ramble installations exist while Wander is announced.

**Decision (owner, 2026-12-04):** Ramble counts both `ramble server` and the
CLI, split by role. Ramble sends a random installation ID, with an opt-out, on
the same terms as Wander's `instance_id`.

This PRD covers the update service and the shared client package in this
repository. The Ramble side (ID file, controls, sending the check) is built in
`open-wander/ramble` and is listed in section 5 as the contract it must meet.

## 2. Goals

- Count distinct Ramble installations per day, new installations per day and
  installations active in the last 30 days, split by version, OS, architecture
  and role (`server`, `cli`).
- Keep the Wander check and its data unchanged.
- Keep every privacy rule of the v1 PRD: no addresses, no headers beyond
  content type and length, no IDs in logs or metrics, the same retention.

## 3. User stories

### US-R1: Receive and count Ramble checks

**Acceptance criteria:**

- [ ] `POST /v1/ramble/check` takes the v1 request rules (only
  `application/json`, at most 1 KiB, strict parsing, the `os` and `arch`
  allowlists, `version` strict semver, `instance_id` 32 hex) with these
  differences: `role` is `server` or `cli`, and `cluster_id` is not accepted.
- [ ] A valid check gets `200` with the `ramble` product file, the same bytes
  as `GET /v1/ramble/latest.json`.
- [ ] A check without `instance_id` gets the same reply and is not counted.
- [ ] `POST /v1/check` keeps answering Wander exactly as today.
  `POST /v1/wander/check` is an alias for it.
- [ ] `POST /v1/{product}/check` for any other product gets `404`.
- [ ] The daily caps (256 versions, 1,000,000 counted requests) apply per
  product, so a burst of one product cannot stop counting of the other.
- [ ] The source scan, the log tests and the error-echo tests cover the new
  route.

### US-R2: Store Ramble counts

**Acceptance criteria:**

- [ ] `seen`, `agents` and `daily_counts` gain a `product` column. Existing
  rows become `wander` through a schema migration that runs on startup and is
  tested against a database created by v0.1.0.
- [ ] Rollup, retention (per-ID rows 30 days after the last check, per-day
  rows about 48 hours, daily counts 13 months) and the no-link rule apply
  unchanged, per product.
- [ ] A Ramble ID and a Wander ID with the same value are separate
  installations.

### US-R3: See Ramble counts

**Acceptance criteria:**

- [ ] The agent metric families gain a `product` label, or a parallel
  `updates_ramble_*` family set. The choice is made in planning and recorded
  in `docs/metrics.md`.
- [ ] Ramble rows show seen per day, new per day and active in the last 30
  days, split by version, OS/arch and role. No minimum group size.
- [ ] Existing Wander series keep their names and values, so alerts keep
  working.

### US-R4: Shared client

**Acceptance criteria:**

- [ ] `updatecheck` can send a check for any product to
  `/v1/{product}/check`, with the same timeout, size limit, redirect and
  error rules as today.
- [ ] Ramble can use it to send the check and read the reply in one request,
  in place of the `GET`.

## 4. Functional requirements

- **FR-R1:** The service must never link a Ramble ID to a Wander ID or to a
  cluster ID.
- **FR-R2:** Ramble's request must contain only `version`, `os`, `arch`,
  `role` and, unless turned off, `instance_id`.
- **FR-R3:** The Ramble privacy notice (maintained by the owner outside this
  repository) must cover the check, the fields, retention, the controls and
  the right to object before the Ramble release that sends it.
- **FR-R4:** The runbook and README describe the new endpoint.

## 5. Contract for open-wander/ramble (built there)

- `ramble server` sends one check after a random delay of up to 30 seconds
  and then about every 24 hours, with `role` `server`.
- The CLI sends at most one check per day per user: it records the day of its
  last check next to the ID and skips the check if it already ran that UTC
  day. `role` is `cli`. The check never delays a command or prints anything
  but the v1 messages.
- The ID is 32 random hex characters in a file in the user's configuration
  directory (CLI) or the server's data directory (server), created with mode
  0600 on first check.
- `RAMBLE_NO_UPDATE_CHECK` stops the check entirely, as today. A second
  control drops the ID and so stops counting while keeping the update notice
  (name to agree with the Ramble maintainers, for example
  `RAMBLE_NO_USAGE_ID`). `CI` set stops the check.
- Tests use a local test server and never contact the live service.

## 6. Non-goals

- Counting Ramble users (people). The count is installations: a person with
  two laptops counts twice.
- Any change to the Wander check, its fields or its ID.
- Public dashboards.

## 7. Open questions

- Metric shape for US-R3: one family set with a `product` label, or separate
  families.
- Name of the Ramble ID opt-out variable and the location of the ID file, to
  agree with the Ramble session.
