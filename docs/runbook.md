# Runbook

How the operator runs the update service at `https://updates.openwander.org`.
The job is [deploy/updates.nomad.hcl](../deploy/updates.nomad.hcl) and the
volume is [deploy/updates-volume.hcl](../deploy/updates-volume.hcl). Nothing in
this repository contacts a cluster; every step below is run by the operator.

The scheduler is Wander. The volume steps use the syntax in the Wander
document on dynamic host volumes.

## First deployment

1. Check that the client node runs Wander 0.1.2 or later and that its
   configuration sets `host_volumes_dir`.
2. Create the volume:

   ```shell
   wander volume create deploy/updates-volume.hcl
   ```

3. Check that the volume is ready:

   ```shell
   wander volume status -type host
   ```

   The directory is `<host_volumes_dir>/<volume ID>`. The specification asks
   the `mkdir` plugin for owner 65532:65532 and mode 0700. When the agent does
   not run as root, the plugin cannot set the owner. Set it on the node:

   ```shell
   sudo chown 65532:65532 <host_volumes_dir>/<volume ID>
   sudo chmod 0700 <host_volumes_dir>/<volume ID>
   ```

4. Push the first release tag (`vX.Y.Z`). The release workflow publishes
   `ghcr.io/open-wander/updates`. Then make the `ghcr.io` package public, so
   the nodes can pull it without credentials.
5. Copy the image digest from the job summary of the release workflow run.
6. Run the job with the image pinned by digest:

   ```shell
   wander job run -var image=ghcr.io/open-wander/updates:<version>@sha256:<digest> deploy/updates.nomad.hcl
   ```

7. Verify the service:

   ```shell
   curl -fsS https://updates.openwander.org/healthz
   curl -fsS https://updates.openwander.org/v1/wander/latest.json
   ```

8. The first time the router appears, the proxy requests a certificate. Check
   that the HTTPS requests above succeed with a valid certificate. When they
   do not, check that DNS for `updates.openwander.org` points at the cluster
   and that the `letsencrypt` resolver is configured on the proxy.

## Wander and Ramble releases

A release needs no step on the service. The generate workflow runs every 15
minutes and commits `v1/<product>/latest.json`. The service reloads its
product files every 10 minutes, so a release shows within about 25 minutes.

To check that the generator ran, open the generate workflow runs on GitHub and
look at the history of `v1/<product>/latest.json` in the repository. A
failed run is covered under "The generator fails" below.

## Releasing a new service version

1. Tag `vX.Y.Z`. The release workflow runs `make check`, then publishes the
   image.
2. Take the digest from the job summary of the release run.
3. Run the job with the new reference, as in step 6 of the first deployment.

The job has one instance and the volume has one writer, so the old allocation
stops before the new one starts. Expect a short outage. Agents stay silent on
an error and check again the next day.

A new version may upgrade the database schema when it starts. The upgrade
runs in one transaction and keeps every row. An older version refuses to
start on a newer schema, so a rollback across a schema change also needs the
database restored from the backup taken before the upgrade. Take an online
backup (see Backup) before running a version that changes the schema. The
first such version is the one after 0.1.0, which adds the product column for
Ramble counts.

To roll back, run the job again with the previous digest-pinned reference.

## Backup

The database holds per-ID rows for at most 30 days, per-day rows for at most
about 48 hours, and daily counts without IDs for 13 months.

A nightly backup covers this volume. It mounts the volume read-only, takes an
online copy with `sqlite3 .backup`, and checks the copy with
`PRAGMA integrity_check` before keeping it. Backup copies are kept for at most
30 days, so they hold per-ID rows no longer than the database does. Losing the
volume loses the counts only: the product files come from GitHub, and the
service starts again with an empty database.

The volume's access mode is `single-node-multi-writer` so that the backup task
can mount it while the service runs. The job's `count = 1` keeps a single
writer. The image is distroless, with no shell and no `sqlite3`, so a manual
backup runs from the operator's shell on the node.

The database runs in WAL mode, so do not copy `updates.db` with `cp` while the
service runs. The copy can miss data held in the `-wal` file.

Online backup, which is safe while the service runs:

```shell
sudo sqlite3 <host_volumes_dir>/<volume ID>/updates.db ".backup '/path/updates-YYYYMMDD.db'"
```

or:

```shell
sudo sqlite3 <host_volumes_dir>/<volume ID>/updates.db "VACUUM INTO '/path/updates-YYYYMMDD.db'"
```

Offline backup: stop the job, copy `updates.db` together with
`updates.db-wal` and `updates.db-shm` when they exist, then run the job again.

Keep the backup readable by the operator only. It holds instance and cluster
identifiers.

## Restore

1. Stop the job: `wander job stop updates`.
2. On the node, remove `updates.db`, `updates.db-wal` and `updates.db-shm` from
   `<host_volumes_dir>/<volume ID>`.
3. Copy the backup in as `updates.db`.
4. Set the owner and mode:

   ```shell
   sudo chown 65532:65532 <host_volumes_dir>/<volume ID>/updates.db
   sudo chmod 0600 <host_volumes_dir>/<volume ID>/updates.db
   ```

5. Run the job, as in step 6 of the first deployment.

## Turning counting off

Set `UPDATES_COUNTING=false` (`UPDATES_COUNTING = "false"` in the `env` block
of the task) and run the job again. The database is never opened.
`GET /v1/{product}/latest.json`, `POST /v1/{product}/check` and
`POST /v1/check` still answer with the product file. `/metrics` lists the
count families for every product without samples, next to
`updates_product_file_loaded`.

## Deleting all counting data

1. Stop the job: `wander job stop updates`.
2. Delete `updates.db`, `updates.db-wal` and `updates.db-shm` in
   `<host_volumes_dir>/<volume ID>`, or delete and recreate the volume.
   `wander volume delete` removes the data with the volume.
3. Run the job again. The service creates an empty database.

Backups made earlier hold the data too; delete them as well.

## The generator fails

A product whose releases or advisories cannot be built keeps its last good
product file, and the service keeps serving it. The other products are still
committed.

1. Open the failed run of the generate workflow on GitHub and find the
   advisory named in the run log.
2. Fix the advisory's affected range or its `Components` line on GitHub.
3. Run the generate workflow again with `workflow_dispatch`, or wait for the
   next scheduled run.

## Rate limit and access log

The proxy limits requests per connecting address to an average of 30 a minute
with a burst of 60. An agent checks once a day, and many agents can share one
NAT address, so the limit leaves room for them and caps a single flooder.

The rate-limit settings are tags on the service in the job, so they travel
with it.

The proxy's access log records update checks like any other request: the connecting IP address, the time, the method, the path, the status and the user agent. It does not record request bodies, so no instance or cluster ID reaches it.

The service's operational logs contain no IP addresses, request headers or instance identifiers.

Rate limiting is applied per IP address in memory and is not recorded.

## Scraping metrics

The metrics port is registered as a second Wander service, `updates-metrics`,
with the tag `traefik.enable=false`. The proxy has no route to it.

The port is published on the node's address, on a dynamic port. The node
firewall must keep the dynamic port range closed to the internet. The job
does not provide network isolation by itself.

A scraper inside the cluster finds the address and port with the service
lookup for the `nomad` provider (`wander service info updates-metrics`) and
requests `GET /metrics`. The metrics are listed in [docs/metrics.md](metrics.md).
