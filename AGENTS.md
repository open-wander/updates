# AGENTS.md

Instructions for coding agents working in this repository. Read them before
changing anything.

## What this is

Release and security information for every Open Wander product, served at
`https://updates.openwander.org`. The repository holds:

- the product file format: [schema/product-file.schema.json](schema/product-file.schema.json)
  and the rules every client follows, [docs/product-file.md](docs/product-file.md)
- `productfile/`: Go types and a strict validator for product files
- the generator that builds `v1/<product>/latest.json` from published GitHub
  releases and security advisories (planned)
- the update service that serves the product files and counts Wander checks
  (planned)
- a Go client package that Wander and Ramble import (planned)

Products today: `wander` and `ramble`. The design is in
`prds/active/prd-update-check-v1.md` (or `prds/done/` once built).

## Sources of truth

- The schema and `docs/product-file.md` are a contract with other
  repositories. Change them only on purpose, in their own pull request, and
  keep `productfile` and its conformance test in step with them.
- Product files under `v1/` are written only by the generator, from published
  releases and published advisories. Never edit one by hand.

## Rules that must not break

- The service never reads the connecting address or any request header except
  `Content-Type` and `Content-Length`, and never stores either. Error responses
  never echo submitted data. Its logs never contain an IP address, a request
  header, an instance ID or a cluster ID.
- Public text (docs, privacy notice, runbooks) never names or describes where
  operational logs are stored, or how long they are kept.
- Validation errors name the field and never echo the untrusted value.
- A client never downloads, installs or runs anything because of a product
  file, and stays silent on any error.
- Tests never fetch anything from the network. Advisory and release fixtures
  are saved copies.
- Nothing in this repository contacts a production cluster. Deployment is the
  operator's step.

## Commands

- Build: `make build`
- Test: `make test`
- Lint: `make lint` (`go vet` and gosec at the version pinned in the Makefile
  and in CI; HIGH and MEDIUM findings fail)
- All of them: `make check`

## Conventions

- Go, standard library first. New dependencies need a licence compatible with
  MPL-2.0; name it in the pull request.
- Table-driven tests alongside the code. Never skip or delete a failing test.
- Code comments explain why, not what. No task, phase or requirement numbers
  in code comments. British English, no emojis.
- GitHub Actions are pinned to a full commit SHA with the version in a trailing
  comment, and workflows default to `permissions: contents: read`.
- Conventional commits with one `Signed-off-by` line (`git commit -s`).
- Stage files by name.

## Planning files

`prds/TASKS.md` is the task list for the norman workflow. Worker agents never
edit anything under `prds/`; the orchestrating session does.
