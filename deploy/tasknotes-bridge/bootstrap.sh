#!/bin/sh
# Root is only used to initialize the dedicated bridge volume. No sync or
# network probe runs as root. The root filesystem may be read-only.
set -eu
umask 077
. /config.sh
die() { echo "Bridge permissions: $*" >&2; exit 2; }
validate_id() {
  case "$2" in ''|0*|*[!0-9]*) die "$1 must be an integer from 1 to 2147483647";; esac
  [ "${#2}" -le 10 ] && [ "$2" -le 2147483647 ] || die "$1 must be an integer from 1 to 2147483647"
}
uid="${PUID:-1000}"
gid="${PGID:-1000}"
validate_id BRIDGE_PUID "$uid"
validate_id BRIDGE_PGID "$gid"
export HOME=/data PUID="$uid" PGID="$gid"
if [ "$BRIDGE_STORAGE" = local ]; then
  mount_path="${BRIDGE_VAULT_PATH:-/vault}"
  case "$mount_path" in /*) ;; *) die "BRIDGE_VAULT_PATH must be absolute";; esac
  resolved=$(realpath "$mount_path") || die "local vault mount missing"
  case "$resolved" in /|/data|/data/*) die "Vault must be mounted separately from /data";; esac
fi
as_bridge() {
  if [ "$(id -u)" = 0 ]; then
    exec su-exec "$uid:$gid" "$@"
  fi
  [ "$(id -u)" = "$uid" ] && [ "$(id -g)" = "$gid" ] ||
    die "non-root container user does not match BRIDGE_PUID=$uid BRIDGE_PGID=$gid"
  exec "$@"
}
# The Docker healthcheck runs independently of PID 1; never repair or create
# a volume here. It must see the exact same access rights as the sync process.
if [ "${1:-}" = "--healthcheck" ]; then
  shift
  as_bridge /healthcheck.sh "$@"
fi
[ -d /data ] && [ ! -L /data ] || die "/data must be a dedicated writable volume"
[ ! -L /data/bridge ] || die "/data/bridge must not be a symbolic link"
if [ "$(id -u)" = 0 ]; then
  mkdir -p /data/bridge || die "cannot create /data/bridge; check the mounted bridge volume"
  # Physical traversal, same filesystem, no target dereference. Preserve
  # all bytes, permissions and names; only change mismatching ownership.
  find /data -xdev \( ! -user "$uid" -o ! -group "$gid" \) -exec chown -h "$uid:$gid" {} + ||
    die "could not prepare /data for $uid:$gid; check volume filesystem and container capabilities"
  remaining=$(find /data -xdev \( ! -user "$uid" -o ! -group "$gid" \) -print -quit) ||
    die "could not verify volume ownership"
  [ -z "$remaining" ] || die "some bridge volume ownership could not be migrated"
  su-exec "$uid:$gid" sh -ec '[ -w /data ] && [ -w /data/bridge ]' ||
    die "/data or /data/bridge is not writable by $uid:$gid"
fi
echo "Bridge running with BRIDGE_PUID=$uid BRIDGE_PGID=$gid" >&2
as_bridge /entrypoint.sh "$@"
