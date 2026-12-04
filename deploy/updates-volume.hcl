# The volume that holds the SQLite database of the update service.
#
# Create it with: wander volume create deploy/updates-volume.hcl
# The mkdir plugin makes <host_volumes_dir>/<volume ID> on the node. Deleting
# the volume with `wander volume delete` removes the data.

name      = "updates-data"
type      = "host"
plugin_id = "mkdir"
node_pool = "default"

# Leave node_id out so the servers choose a node, or pin one:
# node_id = "NODE_ID"

# The mkdir plugin ignores the capacity values.
capacity_min = "100MiB"
capacity_max = "1GiB"

capability {
  access_mode     = "single-node-multi-writer"
  attachment_mode = "file-system"
}

# The image runs as UID 65532. The plugin runs as the agent, so setting the
# owner needs an agent that runs as root; see docs/runbook.md for the manual
# step.
parameters {
  uid  = "65532"
  gid  = "65532"
  mode = "0700"
}
