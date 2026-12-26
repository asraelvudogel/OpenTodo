#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
# Run in a clean environment (credentials are never printed).
env -i PATH="$PATH" HERE="$here" BRIDGE_PUID=42 PUID=43 BRIDGE_WEBDAV_PASSWORD='test $(exit 11) " #; password' WEBDAV_PASSWORD=old BRIDGE_SYNC_INTERVAL_SECONDS=90 BRIDGE_TASKNOTES_DRY_RUN=false BRIDGE_STORAGE=local sh -ec '
  . "$HERE/config.sh"
  [ "$PUID" = 42 ] && [ "$WEBDAV_PASSWORD" = '\''test $(exit 11) " #; password'\'' ] && [ "$SYNC_INTERVAL_SECONDS" = 90 ] && [ "$TASKNOTES_DRY_RUN" = false ] && [ "$BRIDGE_STORAGE" = local ]
  [ "${BRIDGE_PUID+x}" != x ]
'
env -i PATH="$PATH" HERE="$here" PGID=42 GOTIFY_LOG_LEVEL=DEBUG WEBDAV_USERNAME=legacy sh -ec '
  . "$HERE/config.sh"
  [ "$PGID" = 42 ] && [ "$GOTIFY_LOG_LEVEL" = DEBUG ] && [ "$WEBDAV_USERNAME" = legacy ] && [ "$BRIDGE_STORAGE" = webdav ]
'
if env -i PATH="$PATH" HERE="$here" BRIDGE_STORAGE=invalid sh -ec '. "$HERE/config.sh"'; then exit 1; fi
echo "Canonical and legacy configuration checks passed"
