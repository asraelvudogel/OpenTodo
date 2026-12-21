#!/bin/sh
set -eu
umask 077
interval="${SYNC_INTERVAL_SECONDS:-30}"
case "$interval" in ''|*[!0-9]*) echo "Invalid sync interval" >&2; exit 2;; esac
[ "$interval" -ge 5 ] || exit 2
if [ "$#" -gt 0 ]; then
  exec flock -n /data/sync.lock ot vault webdav "$@"
fi
trap 'exit 0' TERM INT
while :; do
  flock -n /data/sync.lock ot vault webdav || echo "Bridge sync failed; state retained. Retrying after interval." >&2
  sleep "$interval" & wait $!
done
