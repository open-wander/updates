# updates

Release and security information for Open Wander products, served at
`https://updates.openwander.org`.

This repository holds:

- the product file schema and the rules every client follows
  ([docs/product-file.md](docs/product-file.md))
- the generator that builds one product file per product from published
  GitHub releases and security advisories (`cmd/generate`)
- the update service that serves the product files and counts Wander and
  Ramble checks (`cmd/updates`)
- a small Go client package that Open Wander products import (`updatecheck`)

## Endpoints

| Endpoint | Method | Purpose |
|---|---|---|
| `/v1/{product}/latest.json` | `GET`, `HEAD` | The product file. Counts nothing and reads no request data. |
| `/v1/{product}/check` | `POST` | Answers with the product file and counts installations per product. A check without `instance_id` is answered and not counted. Only Wander servers may send a `cluster_id`. `/v1/wander/check` is the same handler as `/v1/check`. |
| `/v1/check` | `POST` | The route that predates per-product checks: the same as `/v1/wander/check`. |

Products: `wander`, `ramble`.

## Product files

`v1/<product>/latest.json` is written by the `generate` workflow every 15
minutes and on manual dispatch, and is committed so the history shows what was
advertised. Never edit one by hand.

A product whose releases or advisories cannot be fetched or built keeps its
last good file. The workflow still commits the products that did succeed and
then fails, so one broken advisory does not freeze the others.

## Container image

The release workflow publishes `ghcr.io/open-wander/updates` for `linux/amd64`
and `linux/arm64` on every `v*` tag, after `make check` passes. The image is
tagged `<version>` (the tag without the `v`) and `latest`. A prerelease tag
such as `v0.2.0-rc.1` does not move `latest`. The digest of the pushed image
is printed in the job summary of the release run, and deployments pin it by
digest.

The image holds the `updates` binary only and runs as UID 65532. It works with
a read-only root filesystem; `/data` is the only writable path and holds the
SQLite database. `updates -version` prints the version stamped at build time.

`UPDATES_COUNTING=false` (or `-counting=false`) turns counting off: the
database is never opened, `/v1/check` still answers with the Wander product
file, and `/metrics` lists the count families without samples next to
`updates_product_file_loaded`.

The metrics listener defaults to `127.0.0.1:9090`, so a container must set
`UPDATES_METRICS_LISTEN` (for example `0.0.0.0:9090`, on an internal network
only) before anything can scrape it.

Build locally with `make image`.

## Documentation

- [docs/runbook.md](docs/runbook.md): deployment, backup and operation
- [docs/metrics.md](docs/metrics.md): the metrics the service exposes

## Status

The schema, the generator, the update service and the client package are
built. Deployment is the operator's step; see the [runbook](docs/runbook.md).
The design is in [prds/done/prd-update-check-v1.md](prds/done/prd-update-check-v1.md);
counting Ramble installations is in [prds/active/prd-ramble-check.md](prds/active/prd-ramble-check.md).

The client package sends a check with `Client.CheckProduct(ctx, product, body)`
to `/v1/<product>/check`, or reads the file without counting with
`Client.Latest`.

## Licence

Mozilla Public License 2.0. See [LICENSE](LICENSE).
