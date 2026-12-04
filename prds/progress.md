# Progress

## 2026-12-04 - Imported the update check PRD

- PRD moved to `prds/backlog/prd-update-check-v1.md`; 10 tasks in 4 phases.
- Owner decisions: shared product files for every Open Wander product,
  MPL-2.0, service reads product files from the raw GitHub URL (the
  repository must be public before go-live).
- Out of scope here: the Wander agent side (open-wander/wander), DNS,
  publishing the privacy notice on the website, v2 items.

## 2026-12-04 - Task 1.1: module, CI and productfile package

- Files: go.mod, go.sum, .go-version, .gitignore, Makefile, .github/workflows/ci.yml,
  productfile/{productfile,validate}.go, tests, 34 fixtures in productfile/testdata.
- Advisor plan: REVISE. ValidateAdvisory takes the product (it checks the
  per-product component list). Parse uses encoding/json/v2 with
  RejectUnknownMembers plus a jsontext pass that rejects null, because json v1
  accepts case variants, duplicate keys and null, all of which the schema
  rejects. Optional strings are *string so a present empty string is rejected.
- Advisor review: MINOR. Fixed by the orchestrator: .gitignore had Python
  entries copied from wander; the conformance table now also fails on a note
  attached to a row where the validators agree; type comment name.
- Note: the duplicate-key fixture expects the schema validator to accept
  (santhosh-tekuri/jsonschema decodes last-wins). An upgrade could flip it; the
  test would then fail loudly.
- Dependencies: santhosh-tekuri/jsonschema/v6 v6.0.3 (Apache-2.0, tests only),
  golang.org/x/text (BSD-3-Clause, indirect). Runtime is standard library only.
- PATTERN: decoding - strict json/v2 decode plus a null-rejecting jsontext pass
  keeps Go in agreement with the JSON Schema.
- PATTERN: errors - validation errors name the field and never echo untrusted
  values; decoder errors are replaced with a generic message.
- PATTERN: tests - conformance rows where Go is stricter than the schema carry
  an explicit note, and every testdata file must appear in the table.

## 2026-12-04 - Task 1.2: shared client package

- Files: updatecheck/{fetch,evaluate,message,optout,schedule}.go and tests;
  productfile ParseLenient and OptOutEnv; internal/semver (Parse, Compare with
  SemVer 2.0.0 precedence, reusable by the generator).
- Advisor plan: REVISE. Running versions are normalised (one leading v and
  +build metadata removed) because Ramble's version comes from git describe;
  ParseLenient lives in productfile so the rules stay in one place; an unknown
  product reports Disabled true.
- Advisor review: MINOR. Fixed by the orchestrator: the redirect test's two
  cases were identical; the response body is now drained (bounded) before
  close. Accepted: a duplicate member inside an advisory makes the whole file
  fail to parse (json/v2 rejects it as syntax), which the client rules already
  cover as "does not parse".
- PRD fixed: US-001 said an invalid URL is logged without a link; the client
  rules in docs/product-file.md ignore the file or drop the entry instead.
- For consumers: Ramble is already on go 1.27.2 and logs with log/slog (a
  stale local checkout suggested 1.26.1 and zerolog). jsonschema (tests only) appears in consumers' go.sum but is not built.
- No new dependencies. Jitter uses crypto/rand (no gosec G404, no #nosec).
- PATTERN: http - copy the caller's http.Client and set Timeout and
  CheckRedirect on the copy, so the guarantees hold whatever client is passed.
- PATTERN: logging - return structured notices with ordered fields; each
  product logs them with its own logger.

## 2026-12-04 - Task 2.1: generator library

- Files: generator/{generator,config,ranges,marker,marshal}.go and tests,
  generator/testdata (saved copies of published Ramble and Wander data),
  internal/schematest (schema compile helper shared with productfile).
- Advisor plan: PROCEED with fixed answers: encoding/json/v2 for GitHub input
  (unknown members ignored), Configs keyed to productfile.Products(), errors
  joined with errors.Join and naming the advisory ID without echoing values.
- Rules beyond the task, accepted by the orchestrator: a published advisory
  with no entry for the product's package and no `Components: none` fails the
  run; release and advisory URLs must be on the product's own repository.
- docs/product-file.md updated: patched_versions is a single version (a list
  fails the run); `>= X, <= Y` is a supported form; the no-entry rule.
- Advisor review: MINOR. Open: a repeated ghsa_id in the input would give
  duplicate entries (GitHub does not return duplicates); the one-line schema
  helper in generator could move to internal/schematest.
- PATTERN: errors - errors.Join with fatal (nil file) and non-fatal (file plus
  error) problems lets the command show what it built and still fail the run.

## 2026-12-04 - Task 2.2: generator command and workflow

- Files: cmd/generate/{main,github,write}.go and tests,
  .github/workflows/generate.yml, Makefile `generate` target, README
  "Product files" section, .gitignore for temp files.
- Behaviour: fetches releases and published advisories (Link pagination, at
  most 5 pages; hitting the cap is an error), never follows redirects or
  off-host next links, writes atomically and only when bytes change. Any
  error for a product leaves its file untouched; other products continue;
  exit 1 at the end. The workflow commits what changed, then fails the job.
- Advisor review: MINOR, fixed by the orchestrator: fixtures read on the test
  goroutine (t.Fatal was called in the handler goroutine); job timeout of 10
  minutes; a token is refused over plain http except to loopback.
- Unverified until the first live run: whether github.token may read the
  published advisories of open-wander/wander and open-wander/ramble (they are
  public; drop the token if it gets 403); cursor pagination on advisories;
  pushes made with GITHUB_TOKEN do not trigger ci.yml; GitHub disables
  scheduled workflows after 60 days without repository activity.

## 2026-12-04 - Task 3.1: HTTP service

- Files: internal/service/{source,store,server}.go and tests, testdata,
  cmd/updates/main.go and test; Makefile `test` runs -race, `run` target;
  ci.yml runs go test -race.
- Advisor plan: PROCEED. No ETag and no ServeContent, because honouring
  If-None-Match or Range means reading request headers. Fixed short error
  bodies; a guard returns 404 for non-canonical paths so the mux never
  redirects and echoes the path. Startup: 5 attempts, 1s doubling, 60s window.
- Advisor review: MINOR. Fixed by the orchestrator: RequestURI added to the
  source scan (RawPath left out: the outbound fetch URL uses it and the scan
  has no type information); the startup backoff stub is restored after each
  test. Open: an invalid UPDATES_RELOAD_INTERVAL exits 2 even when the flag is
  given, and usage errors print no message; the 64-character version limit is
  checked after a leading v is removed.
- PATTERN: privacy - a go/parser source scan with negative snippets keeps
  request-data reads out of the service; the outbound client uses
  u.Hostname() because `.Host` is on the forbidden list.

## 2026-12-04 - Task 3.2: POST /v1/check

- Files: internal/service/{check,counter,caps}.go and tests; server.go shares
  writeEntry so POST and GET bytes match (POST is no-store); NewServer takes a
  Counter; cmd/updates wires NopCounter until SQLite lands.
- Decisions: a request with neither ID is answered but not counted and uses no
  cap budget; cluster_id without instance_id is counted in the cluster tables
  only (US-003 drops both together, so compliant agents never send that);
  cap budget is reserved at admit and not refunded on a Record error.
  countErrorClass never calls err.Error(), so a store error cannot leak values.
- Advisor review: MINOR, fixed by the orchestrator: exact fixed bodies asserted
  for each invalid case, invalid checks must log nothing, bytes.Equal in place
  of a local helper.
- Note: check.go has a local copy of productfile's null-rejecting token loop
  (about 15 lines) rather than new exported API on the contract package.

## 2026-12-04 - Task 3.3: SQLite storage

- Files: internal/counts/{counts,record,rollup,query}.go and tests;
  cmd/updates opens the database (-db / UPDATES_DB, default /data/updates.db),
  runs the rollup at start and hourly, closes last. Source scan now covers
  internal/counts.
- Dependencies: modernc.org/sqlite v1.64.0 (BSD-3-Clause, pure Go, so
  CGO_ENABLED=0 builds) and transitive modernc.org/libc, mathutil, memory,
  google/uuid, remyoudompheng/bigfft, golang.org/x/sys (BSD-3-Clause),
  dustin/go-humanize, mattn/go-isatty, ncruces/go-strftime (MIT). Reviewer
  checked each LICENSE in the module cache.
- Schema additions to section 6.3 (PRD updated): agents keeps last-seen
  version/os/arch/role and clusters last-seen version, so 30-day activity can
  be split by version; daily_counts has new_agents. No table holds both IDs;
  a schema test enforces it.
- Rollup upserts additively; a check stamped for a day that lands after that
  day's rollup is added (a tiny double-count window, accepted and tested).
- Advisor review: MINOR. Fixed: the active-window wording (31 calendar days
  including today). Open: counts.ErrorClass duplicates service.countErrorClass.

## 2026-12-04 - Task 3.4: metrics endpoint

- Files: internal/metrics/metrics.go and test, cmd/updates second listener,
  docs/metrics.md, public-handler 404 test for /metrics, source scan covers
  internal/metrics.
- Advisor plan: PROCEED. Separate package (service <- counts import would
  cycle). Hand routing reads only method and path; query strings ignored, not
  rejected (reading RawQuery is forbidden). Names carry the period
  (*_yesterday, *_active_30d) instead of a day label; *_all totals avoid the
  reserved _total suffix. A metrics address equal to -listen exits 2.
- Advisor review: MINOR. Fixed: HELP text and docs now say the *_yesterday_all
  totals sum over versions (an agent or cluster seen under two versions counts
  twice) and give the 31-day active window. Open nits: a single-entry map loop
  in a cmd test; ':8080' vs '0.0.0.0:8080' is caught by address-in-use (exit 1),
  not by the usage check.

## 2026-12-04 - Task 4.1: container image and counting switch

- Files: Dockerfile, .dockerignore, .github/workflows/release.yml, ci.yml image
  job (amd64 and arm64, no push), Makefile `image`, README "Container image";
  cmd/updates -version and -counting / UPDATES_COUNTING; metrics.NoCounts.
- Image: cross-compiled with BUILDPLATFORM, CGO_ENABLED=0, runs as 65532 with
  a read-only root filesystem; /data is the only writable path. Docker actions
  pinned by SHA (login v4.8.0, setup-buildx v4.4.1, metadata v6.2.0,
  build-push v7.4.0). Provenance attestation skipped.
- Counting off: no database, no rollup, NopCounter; /v1/check still answers;
  metrics show empty count families and the product loaded gauge.
- Advisor review: MINOR. Fixed: the release trigger only matches vX.Y.Z tags.
  Open: the counting-on test does not assert that a check was counted.
- Hand-off for 4.2: set UPDATES_METRICS_LISTEN in the job (default is
  loopback); the first ghcr.io push creates a private package, so make it
  public; the host volume directory must be writable by UID 65532.

## 2026-12-04 - Task 4.2: job, volume and runbook

- Files: deploy/updates.nomad.hcl, deploy/updates-volume.hcl,
  deploy/deploy_test.go (content checks, whitespace-insensitive),
  docs/runbook.md, README documentation links.
- Advisor plan: REVISE. Wander's dynamic host volume docs show
  single-node-writer, not the CSI mode single-node-single-writer; the mkdir
  plugin takes uid/gid/mode parameters as quoted strings.
- Owner decision 2026-12-04: no privacy notice draft in this repository; each
  product has its own notice. FR-10 now points to the Wander notice.
- Advisor review: MINOR. Fixed: the access-log comment says the service never
  reads client addresses; the deploy test no longer depends on alignment.
- Validation: `wander fmt -check deploy/` and `wander job run -output` locally
  (the installed wander predates dynamic host volumes, so the volume block was
  only parsed). No cluster was contacted.

## 2026-12-04 - Update check PRD complete in this repository

- All 10 tasks done. PRD moved to prds/done/. The Wander agent side
  (US-001 to US-004) is built in open-wander/wander.

## 2026-12-04 - norman verify

- 10 PASS, 1 PARTIAL (rollup across a restart untested). Owner asked for the
  test: TestRollupAcrossRestart in internal/counts. Report in
  prds/verification.md.

## 2026-12-04 - Import: Ramble counting

- Owner decisions: count `ramble server` and the CLI, split by role; Ramble
  sends a random installation ID with an opt-out, same retention as Wander.
- Phase 5 added with 4 tasks. Open in planning: metric shape (product label
  recommended) and the Ramble ID opt-out name, to agree with the Ramble
  session.

## 2026-12-04 - Task 5.1: product column

- Migration 2 (append-only) rebuilds seen, agents and daily_counts inside the
  migrate transaction; STRICT kept; cluster tables untouched.
- TestOpenUpgradesV010Database builds a v0.1.0 database from migrations[0]
  with rows in all six tables and upgrades it.
- Record validates product against productfile.Components (fixed error text)
  and writes no cluster rows for non-wander checks.
- Advisor review: MINOR. Fixed: dead assignment in the upgrade test; product
  check uses the map instead of allocating Products() per call. Note for 5.2:
  set the product from the route, no new "wander" literals.

## 2026-12-04 - Tasks 5.2 and 5.3: Ramble route and metrics

- 5.2: serveCheck shared by checkLegacy and checkProduct; clusterRole table
  ({"wander": "server"}) with a drift test against productfile.Components;
  caps map per product with TestEveryProductHasCaps. Review PASS.
- 5.3: Ramble families written after updates_product_file_loaded; all
  queries run before any write, so a failure is a clean 500. Review PASS.
- PATTERN: [workflow] the two tasks ran at the same time in one checkout;
  each saw the other's half-done files. Run dependent tasks in separate
  workflow calls or confirm the script runs them in sequence.

## 2026-12-04 - Task 5.4: client and docs

- Done by the orchestrator directly (small): CheckProduct with tests written
  first (request path and body, unknown product sends nothing and is not
  echoed, reply must match the product). Check kept for /v1/check.
- Runbook: back up before a version that changes the schema; rollback across
  a schema change needs a restore, because an older version refuses a newer
  schema.

## 2026-12-04 - Phase 5 complete

- PRD moved to prds/done/. The Ramble side is built in open-wander/ramble.
