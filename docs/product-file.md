# Product file, v1

Each Open Wander product has one product file at
`https://updates.openwander.org/v1/<product>/latest.json`. The JSON Schema is
[schema/product-file.schema.json](../schema/product-file.schema.json).

## Example

```json
{
  "product": "wander",
  "latest": "0.1.5",
  "release_notes_url": "https://github.com/open-wander/wander/releases/tag/wander-v0.1.5",
  "min_supported": "0.1.0",
  "advisories": [
    {
      "id": "GHSA-4gq7-wp5h-hv75",
      "introduced": "0.1.0",
      "fixed": "0.1.4",
      "severity": "high",
      "components": ["server"],
      "url": "https://github.com/open-wander/wander/security/advisories/GHSA-4gq7-wp5h-hv75"
    }
  ]
}
```

## Fields

| Field | Required | Meaning |
|---|---|---|
| `product` | yes | `wander` or `ramble`. |
| `latest` | yes | The latest published release. Drafts and pre-releases are not counted, so `latest` moves only once the GitHub release exists, not when the tag is pushed. |
| `release_notes_url` | yes | The GitHub release page of `latest`. |
| `min_supported` | no | The oldest release that still gets fixes. |
| `advisories` | yes | Published security advisories, newest first, at most 64. May be empty. |
| `advisories[].id` | yes | The GitHub advisory ID. |
| `advisories[].introduced` | yes | The first affected release. |
| `advisories[].fixed` | no | The first release with the fix. Absent while no fixed release exists. |
| `advisories[].severity` | yes | The advisory's GitHub severity: `low`, `medium`, `high` or `critical`. |
| `advisories[].components` | no | The affected parts of the product. Without it the advisory covers the whole product. |
| `advisories[].url` | yes | The advisory page. |

- Versions are strict semantic versions with no leading `v` and no tag prefix.
  Wander tags `wander-v0.1.5` and Ramble tags `v0.6.2` both become `0.1.5` and
  `0.6.2`.
- URLs are `https` on `github.com/open-wander`.

## Products

| Product | Components | Opt-out environment variable |
|---|---|---|
| `wander` | `server` (agent with a server), `client` (client-only agent) | `WANDER_DISABLE_UPDATE_CHECK` |
| `ramble` | `server` (`ramble server`), `cli` (every other command) | `RAMBLE_NO_UPDATE_CHECK` |

## Rules for clients

- A client ignores an advisory entry that does not validate, and ignores the
  whole file when it does not parse.
- A running version is affected by an advisory when
  `introduced <= version < fixed` by semantic-version precedence, or
  `introduced <= version` when `fixed` is absent, and the advisory has no
  `components` or lists the running component.
- When `latest` is newer than the running version, the client logs
  `update.available` at info level, with the running version, `latest` and
  `release_notes_url`.
- For each advisory that affects the running version, the client logs
  `update.security` at warn level, with the advisory ID, the fixed version and
  the advisory URL, or saying that no fixed release exists yet. A client
  several releases behind gets one line per advisory it is affected by.
- A client checks at most once a day, with a random delay, and stays silent on
  any error.
- A client makes no request when its product's opt-out variable is set, or
  when the `CI` environment variable is set.
- A client never downloads, installs or runs anything because of a product
  file.

## How the files are built

A workflow in this repository builds every product file every 15 minutes and
on manual dispatch, from the product repository's published GitHub releases
and published security advisories. It commits the files, so their history
shows what was advertised and when. Nobody edits a product file by hand.

Advisory content is reviewed when the product's maintainers publish the
GitHub advisory. The generator copies published fields only.

### From advisory ranges to `introduced` and `fixed`

The generator reads each entry of the advisory's `vulnerabilities` list for the
product's package:

- `introduced` is the lower bound of `vulnerable_version_range` when it is
  `>= X`, and `0.0.0` when the range has no lower bound (for example
  `<= 0.6.0` or `< 0.6.1`).
- `fixed` is the entry's patched version (`patched_versions`), never the
  upper bound of the range. Without a patched version, `fixed` is left out. A
  list of several patched versions fails the run with a message naming the
  advisory.
- Supported range forms are `< X`, `<= X`, `>= X`, `= X`, and a lower and an
  upper bound joined by a comma (`>= X, < Y` or `>= X, <= Y`). Any other form,
  such as a lower bound with `>`, fails the run with a message naming the
  advisory.
- A published advisory with no entry for the product's package fails the run,
  unless it carries `Components: none`.
- An advisory with several `vulnerabilities` entries for the product becomes
  one product file entry per vulnerability entry, with the same `id`.
- Versions in ranges are normalised like release tags: a leading `v` or a tag
  prefix is removed.

### Components marker

A GitHub advisory has no field for the affected component. The generator reads
it from a line in the advisory description:

- The line is exactly `Components: ` followed by a comma-separated list, for
  example `Components: server` or `Components: cli, server`, on its own line.
- Values must be in the product's component list above.
- `Components: none`, alone on the line, marks an advisory that affects no
  installed software, for example one about a repository's release workflow.
  The generator leaves it out of the product file.
- Without the line, the advisory covers the whole product.
- A line with an unknown value is ignored, the advisory covers the whole
  product, and the generator run fails with a message naming the advisory.

`vulnerable_functions` is not used. It names functions for vulnerability
scanners.
