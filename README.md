# updates

Release and security information for Open Wander products, served at
`https://updates.openwander.org`.

This repository holds:

- the product file schema and the rules every client follows
  ([docs/product-file.md](docs/product-file.md))
- the generator that builds one product file per product from published
  GitHub releases and security advisories (planned)
- the update service that serves the product files and counts Wander
  checks (planned)
- a small Go client package that Open Wander products import (planned)

## Endpoints

| Endpoint | Method | Purpose |
|---|---|---|
| `/v1/{product}/latest.json` | `GET`, `HEAD` | The product file. Counts nothing and reads no request data. |
| `/v1/check` | `POST` | Wander only: answers with the `wander` product file and counts agents and clusters. |

Products: `wander`, `ramble`.

## Status

The schema is settled. The generator, the service and the client package are
not built yet. The design is in [prds/backlog/prd-update-check-v1.md](prds/backlog/prd-update-check-v1.md).

## Licence

Mozilla Public License 2.0. See [LICENSE](LICENSE).
