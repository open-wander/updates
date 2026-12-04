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
