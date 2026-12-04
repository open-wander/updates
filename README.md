# updates

Release and security information for Open Wander products, served at
`https://updates.openwander.org`.

This repository holds:

- the product file schema and the rules every client follows
  ([docs/product-file.md](docs/product-file.md))
- the generator that builds one product file per product from published
  GitHub releases and security advisories (`cmd/generate`)
- the update service that serves the product files and counts Wander
  checks (planned)
- a small Go client package that Open Wander products import (planned)

## Endpoints

| Endpoint | Method | Purpose |
|---|---|---|
| `/v1/{product}/latest.json` | `GET`, `HEAD` | The product file. Counts nothing and reads no request data. |
| `/v1/check` | `POST` | Wander only: answers with the `wander` product file and counts agents and clusters. |

Products: `wander`, `ramble`.

## Product files

`v1/<product>/latest.json` is written by the `generate` workflow every 15
minutes and on manual dispatch, and is committed so the history shows what was
advertised. Never edit one by hand.

A product whose releases or advisories cannot be fetched or built keeps its
last good file. The workflow still commits the products that did succeed and
then fails, so one broken advisory does not freeze the others.

## Status

The schema and the generator are built. The service and the client package are
not built yet. The design is in [prds/active/prd-update-check-v1.md](prds/active/prd-update-check-v1.md).

## Licence

Mozilla Public License 2.0. See [LICENSE](LICENSE).
