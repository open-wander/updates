# PRD: Wander Update Check v1

This PRD covers the Wander agent, the update service and the generator. The parts every product shares (the product file, the client rules and the components marker) are specified in [docs/product-file.md](../../docs/product-file.md); other products such as Ramble need only that document.

## 1. Introduction and Overview

Wander still carries Nomad's `go-checkpoint` integration. It is off by default (`disable_update_check = true`), and when it is turned on it calls `checkpoint-api.hashicorp.com`, which does not serve the product `wander`. The library has that host hard-coded, so it cannot be pointed anywhere else.

v1 replaces it with a small Wander-owned check against `https://updates.openwander.org`. Each agent sends what the old check sent: its version, OS, architecture and a random ID, plus whether it is a server or a client. The reply tells the agent the latest release and lists the security advisories with the versions they affect and the version that fixes each. The agent logs a notice, and warns when its own version is affected. The leader server also sends an ID for the cluster. The service counts distinct IDs per day, so the project can see how many clusters and agents run Wander and which versions they run.

**Decision (owner, 2026-12-04):** release data and counting are separate, and release data is shared by every Open Wander product. A generator builds one static file per product, served at `https://updates.openwander.org/v1/<product>/latest.json`, from that product's published GitHub releases and published security advisories. Ramble's CLI and server read their file with no ID and no counting. Wander agents also send `POST /v1/check`, which counts them and answers with the same file. A release needs no deploy of the service and nobody sets a security flag by hand.

**Decision (owner, 2026-12-04):** the service, the generator and a small shared Go client package live in a new public repository, `open-wander/updates`. The design follows Bongo's update service, with two changes Bongo's maintainers recommended from running it: per-release advisory data in place of one hand-set `security` boolean, and SQLite in place of PostgreSQL.

The check is on by default and can be turned off in configuration or the environment. v1 adds no Raft state, RPC, CLI command or UI; the cluster ID is derived from the cluster metadata that already exists. Cluster size, feature use, signed product files and the UI are in `prd-usage-reporting-v2.md`.

The agent side lives in this repository and imports the shared client package from `open-wander/updates`. The service and the generator live in `open-wander/updates`, and the service runs as a Wander job.

### What the old check sent, and what v1 sends

| | `go-checkpoint` (today, when enabled) | v1 |
|---|---|---|
| Host | `checkpoint-api.hashicorp.com` | `updates.openwander.org` |
| Request | `GET /v1/check/wander?version=&arch=&os=&signature=` | `POST /v1/check` with a JSON body |
| Version | yes | yes |
| OS, architecture | yes | yes |
| Random per-agent ID | UUID in `<data_dir>/checkpoint-signature` | 32 hex characters in `<data_dir>/update-check-id` |
| Role (server or client) | no | yes |
| Random per-cluster ID | no | leader only: 32 hex characters derived from the cluster ID in Raft |
| User-Agent | `HashiCorp/go-checkpoint` | `Wander/<version>` |
| Which agents | every agent | every agent |
| When | startup, then every 24 hours | startup (random delay), then about every 24 hours |
| Turn off | `disable_update_check`, `CHECKPOINT_DISABLE` | the same, plus `WANDER_DISABLE_UPDATE_CHECK` |
| Leave out the ID | `disable_anonymous_signature` | the same, plus `WANDER_DISABLE_USAGE_REPORTING` |

## 2. Goals

- Replace `go-checkpoint` with a Wander-owned check, without changing what is sent beyond adding the agent role.
- Tell operators when a newer release exists, and warn them when the version they run is affected by a published security advisory, even when they skipped the release that fixed it.
- Let the project count clusters and agents per day by version, OS, architecture and role, including new ones.
- **Decision (owner, 2026-12-04):** v1 counts clusters, not only agents.
- Never store client IP addresses or request headers.
- Never let the check affect agent startup, leadership, scheduling or the API.

## 3. User Stories

### US-001: Check for a newer release

**Description:** As an operator, I want my agents to tell me when a newer Wander release exists.

**Acceptance Criteria:**

- [ ] Every agent, server or client, sends one check after a random delay of up to 30 seconds after startup, then about every 24 hours with jitter.
- [ ] The request is `POST https://updates.openwander.org/v1/check` with the body in section 6.1 and `User-Agent: Wander/<version>`.
- [ ] The outbound client uses a 10-second timeout, follows no redirects and reads at most 16 KiB of response.
- [ ] When `latest` is newer than the running version, the agent logs one line: running version, latest version and release notes URL.
- [ ] When the running version is in the affected range of any advisory in the reply (by the matching rule in `docs/product-file.md`, which also covers an advisory with no fixed release yet), the agent logs one warn line per advisory: its ID, the fixed version and its URL. A version two or more releases behind still matches every advisory it is affected by.
- [ ] Every URL in the reply must be `https` on `github.com/open-wander`, as in `docs/product-file.md`. A reply whose `release_notes_url` fails this is ignored as a whole; an advisory entry whose `url` fails it is dropped, as for any entry that does not validate.
- [ ] A failed check is logged once at debug level and never affects startup, leadership, scheduling or the API.
- [ ] The agent never downloads, installs or runs anything.
- [ ] Version comparison uses the semantic-version library already in the repository.

### US-002: Identify the agent with a random ID

**Description:** As a maintainer, I want to count distinct agents without learning who runs them.

**Acceptance Criteria:**

- [ ] On its first check, the agent creates `<data_dir>/update-check-id` with 32 hex characters from a cryptographically secure random source, file mode `0600`.
- [ ] The ID is not derived from the node ID, hostname, addresses or hardware.
- [ ] Deleting the file makes the agent create a new ID on the next check.
- [ ] An agent without a data directory (for example `-dev`) does not check (US-004).
- [ ] When the ID is turned off (US-003), the request has no `instance_id` and the service does not count it.

### US-002a: Identify the cluster

**Description:** As a maintainer, I want to count distinct clusters, so that I know how many installations run Wander and not only how many agents.

**Acceptance Criteria:**

- [ ] The server that holds leadership adds `cluster_id` to its own check. Other servers and clients never send it.
- [ ] `cluster_id` is the first 32 hex characters of SHA-256 over `wander-update-check-v1:` followed by the cluster ID in the Raft cluster metadata (`ClusterMetadata.ClusterID`, created by the first leader as in 1.6.5). No new Raft state is added and no version gate is needed.
- [ ] The value cannot be turned back into the cluster ID, and the cluster ID itself is never sent.
- [ ] It is stable across leader changes, restarts and a snapshot restore, so one cluster counts once.
- [ ] Before the cluster metadata exists, the leader leaves `cluster_id` out.
- [ ] A test pins the derivation for a fixed cluster ID, and checks that a follower and a client never send it.

### US-003: Turn the check or the ID off

**Description:** As an operator, I want to stop the check, or keep the update notice but not be counted.

**Acceptance Criteria:**

- [ ] Any of these stops the check completely, with no network activity: `disable_update_check = true`, `WANDER_DISABLE_UPDATE_CHECK=1`, `CHECKPOINT_DISABLE` set to any value.
- [ ] Either of these keeps the check but leaves out `instance_id` and `cluster_id`: `disable_anonymous_signature = true`, `WANDER_DISABLE_USAGE_REPORTING=1`. On the leader the setting of the leader applies.
- [ ] An environment variable wins over the configuration file.
- [ ] At startup, when the check is on, the agent logs one Info line: what is sent, the documentation URL, and how to turn the check or the ID off.
- [ ] Tests cover every control and the precedence.

### US-004: Change the default without surprising anyone

**Description:** As an existing operator, I want an explicit choice of mine to keep working after the upgrade.

**Acceptance Criteria:**

- [ ] The built-in default of `disable_update_check` becomes `false`.
- [ ] An explicit `disable_update_check = true` in any agent configuration file still turns the check off.
- [ ] Dev mode (`wander agent -dev`) does not check unless `disable_update_check = false` is set explicitly.
- [ ] The test agent configurations used in this repository turn the check off, so test runs and CI never contact the service. A test fails if a test agent would send a check.
- [ ] Wander no longer imports `github.com/hashicorp/go-checkpoint`.
- [ ] The release notes for the version that ships v1 say that the check is on by default, list what it sends, and list the controls.

### US-005: Receive and count checks

**Description:** As the service operator, I want a small service that answers checks and stores only daily counts.

**Acceptance Criteria:**

- [ ] One Go binary serves the endpoints in section 6.2 over plain HTTP behind a TLS-terminating reverse proxy.
- [ ] `POST /v1/check` accepts only `application/json`, at most 1 KiB, with exactly the fields in section 6.1. `version` must be strict semantic versioning (a leading `v` is accepted and removed, at most 64 characters). `os`, `arch` and `role` must be in the allowlists in 6.1. `instance_id`, when present, must be 32 hex characters. Anything else gets `400` and is not counted.
- [ ] A valid check gets `200` with the body in section 6.1. If counting fails, the check still gets `200` and one log line without request data.
- [ ] The service never reads the connecting address or any request header except `Content-Type` and `Content-Length`. The standard library error log is discarded. A source-scanning test fails if this changes.
- [ ] Access logging is off for this host at the reverse proxy (`traefik.http.routers.<name>.observability.accessLogs=false`). Per-client rate limiting happens at the proxy, in memory, and is not recorded.
- [ ] The service's own output is collected as operational logs like any job's. It never logs an IP address, a request header, an instance ID or a cluster ID. A test checks the log output of valid and invalid checks for submitted values.
- [ ] The service caps writes per UTC day in memory: at most 256 distinct versions and 1,000,000 counted requests. Over a cap, the check still gets `200`, is not counted, and causes one log line per day per cap.
- [ ] The reply to `POST /v1/check` is the `wander` product file (section 6.4). The service loads every product file at startup and reloads them every 10 minutes from the generator's output. A file that fails to parse or validate is ignored and the last good copy is kept; the service refuses to start until it has one good copy of each configured product.
- [ ] `GET /v1/<product>/latest.json` serves the product file as it is, counts nothing, and reads no request data. An unknown product gets `404`.
- [ ] The service never sets or edits release data itself.
- [ ] Data is stored as in section 6.3.
- [ ] Error responses never echo submitted data.

### US-006: See agents

**Description:** As the maintainer, I want to see every agent that reports, and new ones, so that I know whether Wander is used.

**Acceptance Criteria:**

- [ ] A metrics endpoint, not routed publicly, exposes: clusters seen per day, new clusters per day and clusters active in the last 30 days, split by leader version; and agents seen per day, new agents per day and agents active in the last 30 days, split by version, OS/architecture and role. No IDs appear.
- [ ] There is no minimum group size. One agent shows as a count of 1.
- [ ] New clusters and new agents per day can drive an alert.
- [ ] No endpoint accepts an ID as a query or reveals whether an ID has reported.

### US-007: Run the service on Wander

**Description:** As the service operator, I want the service deployed as a Wander job.

**Acceptance Criteria:**

- [ ] The service repository builds a container image in CI and holds a Wander job specification.
- [ ] Storage is one SQLite file on a dynamic host volume. The job runs one instance; a second instance is refused by the volume's single-writer access mode.
- [ ] `/healthz` answers without touching the database.
- [ ] Database tests run against a temporary SQLite file in CI.
- [ ] Runbooks cover deployment, backup and restore of the SQLite file, and turning counting off. A release needs no step on the service.

## 4. Functional Requirements

- **FR-1:** Agents must send checks only to `https://updates.openwander.org/v1/check`.
- **FR-2:** The request must contain only the fields in section 6.1.
- **FR-3:** The check must be on by default, except in dev mode and test agents.
- **FR-4:** The controls in US-003 must stop all network activity (check off) or leave out the ID (ID off), before any request is built.
- **FR-5:** The agent must treat every reply as untrusted: bounded size, strict JSON, allowlisted link hosts, plain text in logs.
- **FR-6:** The reply must not be able to change configuration or trigger any action.
- **FR-7:** The service must not read or store client addresses or request headers beyond content type and length.
- **FR-8:** The service must cap counted writes per UTC day.
- **FR-9:** Per-ID rows must be deleted on the schedule in section 6.3.
- **FR-10:** The existing Wander privacy notice (each Open Wander product has its own, maintained by the owner outside this repository) must cover the update check before the release that ships v1. It names the Open Wander project as controller, the purpose, the lawful basis (legitimate interest, GDPR Art. 6(1)(f), with a short balancing statement), every field, retention, the controls, the right to object and a contact address.
- **FR-11:** The documentation must state that the connecting address reaches the reverse proxy as with any HTTPS request, is not logged there, and is never seen or stored by the service. Suggested wording: "The reverse proxy in front of the service keeps no access log for it. Like any HTTPS server, it sees the connecting IP address while handling the request, but does not record it." "The service's operational logs contain no IP addresses, request headers or instance identifiers." "Rate limiting is applied per IP address in memory and is not recorded." Public text never names or describes the log store, its location or a retention period for operational logs; a retention figure, if needed, comes from the maintainer.
- **FR-12:** Product files must be generated only from published GitHub releases and published security advisories of that product's repository. They are never edited by hand.
- **FR-13:** The product file schema, the advisory matching rule and the log message names in section 6.4 are shared by every product that uses the service.

## 5. Non-Goals

- Cluster size, feature use or API client counts (v2).
- Signed product files (v2). v1 relies on HTTPS to `updates.openwander.org`.
- UI notices, a status API, metrics on the agent, or a CLI command (v2).
- A replicated reporting setting (v2).
- A public statistics page.
- Downloading or installing upgrades.

## 6. Technical Considerations

### 6.1 Request and reply

Request:

```json
{"version": "0.1.2", "os": "linux", "arch": "arm64", "role": "server", "instance_id": "3f9c2a7e1b4d6f80a2c4e6081b3d5f79", "cluster_id": "9d27e0c4a1f35b6082e4c6a8b0d2f415"}
```

- `os`: `linux`, `darwin`, `windows`, `freebsd`, `other`
- `arch`: `amd64`, `arm64`, `arm`, `other`
- `role`: `server`, `client`. An agent running as both sends `server`.
- `instance_id`: optional, see US-002 and US-003.
- `cluster_id`: optional, sent only by the leader server, see US-002a and US-003. The service accepts it only with `role` `server`.

Reply:

The reply is the `wander` product file, described in section 6.4, so it is the same for every agent.

### 6.2 Endpoints

| Endpoint | Method | Purpose | Database |
|---|---|---|---|
| `/v1/check` | `POST` | Answer a Wander check and count it | For counting only |
| `/v1/{product}/latest.json` | `GET`, `HEAD` | Serve a product file, counts nothing | No |
| `/releases/{version}` | `GET`, `HEAD` | `302` to the GitHub release of that version, counts nothing | No |
| `/healthz` | `GET` | Liveness | No |
| `/metrics` | `GET` | Aggregate counts, not routed publicly | Yes |

Other methods get `405`, other paths `404`.

### 6.3 Storage and retention

- `seen (day, instance_id, version, os, arch, role)`: one row per distinct combination per UTC day. The hourly rollup counts each completed day into `daily_counts` and deletes that day's rows in the same transaction, so these rows live at most about 48 hours.
- `agents (instance_id, first_seen_day, last_seen_day, version, os, arch, role)`, the last four from the latest check, so 30-day activity can be split by version without counting an agent once per day: used for new and 30-day active counts. A row is deleted 30 days after its `last_seen_day`.
- `clusters_seen (day, cluster_id, version)` and `clusters (cluster_id, first_seen_day, last_seen_day, version)`: the same rollup and deletion rules as `seen` and `agents`.
- `daily_counts (day, version, os, arch, role, agents, new_agents)` and `cluster_daily_counts (day, version, clusters, new_clusters)`: no IDs, kept 13 months.
- The service never stores which agent IDs belong to which cluster ID.
- Days are UTC. No timestamp finer than the day is stored.
- An agent that upgrades during a day is counted once under each version.

### 6.4 Product files

Schema, shared by every product:

```json
{"product": "wander", "latest": "0.1.5", "release_notes_url": "https://github.com/open-wander/wander/releases/tag/wander-v0.1.5", "min_supported": "0.1.0",
 "advisories": [{"id": "GHSA-4gq7-wp5h-hv75", "introduced": "0.1.0", "fixed": "0.1.4", "severity": "high", "components": ["server"], "url": "https://github.com/open-wander/wander/security/advisories/GHSA-4gq7-wp5h-hv75"}]}
```

- Versions are strict semantic versions with no leading `v` and no tag prefix (Wander tags are `wander-vX.Y.Z`, Ramble tags `vX.Y.Z`).
- `min_supported` is optional: the oldest release that still gets fixes.
- `advisories` holds at most 64 entries, newest first. `severity` is the advisory's GitHub severity. `components` is optional and product-defined (Ramble: `cli`, `server`; Wander: `server`, `client`); without it the advisory covers the whole product. URLs are `https` on `github.com/open-wander`. A client ignores an entry that does not validate.
- Matching rule: a running version is affected when `introduced <= version < fixed` by semantic-version precedence, and the advisory has no `components` or lists the running component.
- Log message names: `update.available` at info when `latest` is newer, `update.security` at warn once per matching advisory, with the advisory ID, fixed version and URL.

Generation:

- A workflow in `open-wander/updates` builds every product file every 15 minutes and on manual dispatch, from the product repository's public releases and published advisories. No product repository writes to another, and no token beyond the workflow's own is needed.
- Advisory content is reviewed when the product's maintainers publish the GitHub advisory. The generator only copies published fields.
- `components` comes from a marker line in the advisory description: a line that is exactly `Components: ` followed by a comma-separated list, for example `Components: server` or `Components: cli, server`. Values must be in the product's allowlist. `Components: none`, alone on the line, marks an advisory that affects no installed software (for example the repository's release workflows); the generator leaves it out of the product file. Without the line the advisory covers the whole product. A line with an unknown value is ignored, the advisory covers the whole product, and the generator run fails with a message naming the advisory, so the mistake is seen. `vulnerable_functions` is not used: it names functions for vulnerability scanners.
- The files are committed to `open-wander/updates`, so their history shows what was advertised and when.
- A test builds files from fixed release and advisory data and checks them against the schema. The fixtures include copies of two published Ramble advisories: GHSA-pq9v-vf2c-25hw (`Components: server`, kept with `components: ["server"]`) and GHSA-2wcj-fvx5-m238 (`Components: none`, left out of the file). Tests use the saved copies and never fetch them live.
- The shared Go client package in `open-wander/updates` implements fetching, the matching rule and the message names. Wander and Ramble import it.

### 6.5 What v1 does not tell you

v1 shows how many clusters run Wander and on which leader versions, and how many agents run it, on which versions and platforms, and how many of each are new. It does not show how big each cluster is: the service does not link agent IDs to cluster IDs. Cluster size comes in v2.

### 6.6 Path to v2

- v2 adds cluster size and feature use, sent by the leader with the cluster ID. Whether the per-agent ID stays is decided in v2.
- The v1 endpoint keeps answering until no supported release uses it.
- The controls in US-003 keep their meaning in v2.

### 6.7 Testing

- **Agent unit tests:** request body and headers; every control and its precedence; dev-mode and test-agent defaults; ID file creation and mode; cluster ID derivation and leader-only sending; reply handling (newer, same, older, affected by one or several advisories, skipped release, bad link host, oversized, malformed, redirect, timeout).
- **Agent integration test:** an agent against a local test server sends exactly one check at startup and none when any control is off.
- **Service unit tests:** strict parsing, allowlists, daily caps, rollup and deletion, source scan for address and header use, loading and reloading product files (good, malformed, unreachable), serving `latest.json` without reading request data; generator tests for each product.
- **Service integration tests:** SQLite storage and the rollup across a restart.

### 6.8 Documentation

- Operator page: what is sent, the comparison table in section 1, the controls, and the link to the privacy notice.
- Privacy notice on `openwander.org`.
- Release notes entry for the change of default.

## 7. Success Metrics

- No check leaves an agent when the check is off. Covered by tests.
- No check leaves a test agent or a CI run.
- The service stores no address, header or free-form string.
- The maintainer sees the first reporting agent the day it reports.
- After the next security release, agents running affected versions log the warning within 24 hours.

## 8. Open Questions

1. Should an agent running as both server and client send `server`, or a third value `both`?
2. Which entity name and contact address does the privacy notice use for the Open Wander project?
3. Resolved 2026-12-04: the repository is `open-wander/updates`.

## References

- GDPR, Art. 6(1)(f) and Art. 21: <https://eur-lex.europa.eu/legal-content/EN/TXT/?uri=CELEX:32016R0679>
