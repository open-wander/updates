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

Agreed with the Ramble maintainers on 2026-12-04.

- `ramble server` sends one check after a random delay of up to 30 seconds
  and then about every 24 hours, with `role` `server`.
- The server's ID lives in the server's database: a single-row table created
  by the migrations and filled on the first check. The server image is
  stateless, so a file would give a new ID on every restart. Several replicas
  on one database share one ID, so the count is installations, not processes.
- The CLI's ID lives in its own file, `instance-id`, in the CLI configuration
  directory (`$XDG_CONFIG_HOME/ramble`, else `~/.config/ramble`), created with
  mode 0600 on the first check. It is not stored in `config.json`.
- The CLI sends at most one check per user per UTC day. The day of the last
  check and the last product file are kept in the update cache
  (`os.UserCacheDir()/ramble/update-check.json`), so deleting the cache never
  resets the ID. `role` is `cli`.
- The check never delays a command. The CLI shows only its existing update
  and security notices on stderr; the security notice is evaluated from the
  cached product file after every command while the version is affected.
- The CLI sends no check for `ramble server`, `ramble version`, root help or
  development builds (which have no semver version).
- `RAMBLE_NO_UPDATE_CHECK` stops the check entirely, as today.
  `RAMBLE_NO_USAGE_ID` leaves the ID out, so the check is answered but not
  counted, and the notices still work. Both apply to the CLI and the server.
  `CI` set stops the check.
- The public instance `ramble.openwander.org` counts as one server
  installation.
- Tests use a local test server and never contact the live service.

## 6. Non-goals

- Counting Ramble users (people). The count is installations: a person with
  two laptops counts twice.
- Any change to the Wander check, its fields or its ID.
- Public dashboards.

## 7. Open questions

- Metric shape for US-R3: one family set with a `product` label, or separate
  families.
