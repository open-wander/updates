# Metrics

The update service exposes aggregate counts in the Prometheus text format on a
second listener, for an internal scraper.

## Access

- Flag `-metrics-listen`, environment variable `UPDATES_METRICS_LISTEN`,
  default `127.0.0.1:9090`. The service refuses to start if it equals
  `-listen`.
- The endpoint is internal only and must not be routed publicly. The default
  address is reachable only from the same network namespace; a deployment that
  scrapes from outside it sets `UPDATES_METRICS_LISTEN` to an address on a port
  the public proxy does not route.
- Only `GET /metrics` (and `HEAD`) is served. Any other path returns 404 and
  any other method returns 405. The handler reads the method and path only and
  accepts no parameters.
- The output holds no instance IDs, no cluster IDs and no request data. No
  request can supply an ID or learn whether an ID has reported.
- There is no minimum group size: a single agent appears as 1.
- A database read error returns 500 with a fixed body.

## Metrics

All metrics are gauges with integer values. Labelled series are ordered by
version, OS, architecture and role.

| Metric | Labels | Meaning |
| --- | --- | --- |
| `updates_agents_seen_yesterday` | `version`, `os`, `arch`, `role` | Agents seen on the last completed UTC day. |
| `updates_agents_new_yesterday` | `version`, `os`, `arch`, `role` | Agents first seen on that day. |
| `updates_agents_active_30d` | `version`, `os`, `arch`, `role` | Agents seen on or after the day 30 days before today (31 calendar days including today), by their latest attributes. |
| `updates_clusters_seen_yesterday` | `version` | Clusters seen on the last completed UTC day. |
| `updates_clusters_new_yesterday` | `version` | Clusters first seen on that day. |
| `updates_clusters_active_30d` | `version` | Clusters seen on or after the day 30 days before today (31 calendar days including today), by latest version. |
| `updates_agents_seen_yesterday_all` | none | Sum of `updates_agents_seen_yesterday`. |
| `updates_agents_new_yesterday_all` | none | Sum of `updates_agents_new_yesterday`. |
| `updates_agents_active_30d_all` | none | Sum of `updates_agents_active_30d`. |
| `updates_clusters_seen_yesterday_all` | none | Sum of `updates_clusters_seen_yesterday`. |
| `updates_clusters_new_yesterday_all` | none | Sum of `updates_clusters_new_yesterday`. |
| `updates_clusters_active_30d_all` | none | Sum of `updates_clusters_active_30d`. |
| `updates_product_file_loaded` | `product` | 1 when the service holds a good copy of the product file, otherwise 0. |

The daily figures are kept per version. An agent that upgrades during a day,
or a cluster whose leader reports two versions in one day, is counted once
under each version, so the `*_yesterday_all` totals can be higher than the
number of distinct agents or clusters. The `*_active_30d` figures use each
agent's and cluster's latest version and count each one once.

The totals are separate families so that an alert needs no sum. For example,
`updates_clusters_new_yesterday_all > 0` fires when any new cluster was seen
yesterday.

No metric has a date label. Only yesterday is exposed; the scraper keeps the
history.

## Ramble

Ramble agents are counted in parallel families named `updates_ramble_*`. They
mirror the Wander agent families, with the same labels, and are written after
`updates_product_file_loaded`.

| Metric | Labels | Meaning |
| --- | --- | --- |
| `updates_ramble_agents_seen_yesterday` | `version`, `os`, `arch`, `role` | Ramble agents seen on the last completed UTC day. |
| `updates_ramble_agents_new_yesterday` | `version`, `os`, `arch`, `role` | Ramble agents first seen on that day. |
| `updates_ramble_agents_active_30d` | `version`, `os`, `arch`, `role` | Ramble agents seen on or after the day 30 days before today, by their latest attributes. |
| `updates_ramble_agents_seen_yesterday_all` | none | Sum of `updates_ramble_agents_seen_yesterday`. |
| `updates_ramble_agents_new_yesterday_all` | none | Sum of `updates_ramble_agents_new_yesterday`. |
| `updates_ramble_agents_active_30d_all` | none | Sum of `updates_ramble_agents_active_30d`. |

- The `role` values are `cli` and `server`.
- Ramble has no cluster families.
- There is no minimum group size for Ramble either: a single agent appears as 1.
- With counting off, the labelled families have no samples and the totals
  read 0, as for Wander.

### Why Wander has no product label

The Wander series keep the names and labels they had before products were
counted, so existing alerts and dashboards keep working. Adding a `product`
label would change the identity of every series. Each further product gets its
own parallel `updates_<product>_*` families instead.

## Timing

- "Yesterday" is the last completed UTC day. Its figures are filled in by the
  hourly rollup, so for up to an hour after 00:00 UTC they can read 0.
- Checks that arrive late can raise the figure of a past day slightly.
- The 30-day figures include today and are read live.
