#!/bin/sh
# Real container/volume regression, no API or WebDAV traffic.
set -eu
image="${1:-bridge-ci}"
tmp=$(mktemp -d)
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
vol=$(docker volume create)
cleanup() { docker volume rm "$vol" >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
cat > "$tmp/ot" <<'MOCK'
#!/bin/sh
set -eu
[ "$(id -u)" = "$PUID" ]
[ "$(id -g)" = "$PGID" ]
[ "$(id -u)" != 0 ]
[ "$(id -G)" = "$PGID" ]
grep -Eq '^CapEff:[[:space:]]+0+$' /proc/self/status
[ "$(cat /data/bridge/state.fixture)" = "existing sync state" ]
case "$*" in
  schema) cat /schema.json; exit 0;;
  *--compatibility-check*) echo '{"compatibility":1,"written":0,"created":0,"updated":0,"trashed":0,"conflicts":0}'; exit 0;;
esac
printf 'runtime %s:%s\n' "$(id -u)" "$(id -g)" > /data/bridge/run.fixture
MOCK
cat > "$tmp/curl" <<'MOCK'
#!/bin/sh
echo '{"status":"ok","version":"1.25.2"}'
MOCK
chmod 755 "$tmp/ot" "$tmp/curl"
docker run --rm --entrypoint sh -v "$vol:/data" "$image" -ec '
  mkdir -p /data/bridge
  printf "existing sync state\n" > /data/bridge/state.fixture
  chmod 600 /data/bridge/state.fixture
  chown -R 123:124 /data
  chmod 700 /data/bridge
'
run() {
  docker run --rm --read-only --tmpfs /tmp:mode=1777,size=32m \
    --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE \
    --cap-add SETUID --cap-add SETGID --security-opt no-new-privileges:true \
    -e PUID="$1" -e PGID="$2" -v "$vol:/data" \
    -e OPENTODO_URL=http://fixture -e OPENTODO_TOKEN=test \
    -v "$here/../../internal/cli/testdata/schema.golden.json:/schema.json:ro" \
    -v "$tmp/curl:/usr/bin/curl:ro" -v "$tmp/ot:/usr/local/bin/ot:ro" "$image" --dry-run
}
run 1234 2345
run 3456 4567
docker run --rm --entrypoint sh -v "$vol:/data:ro" "$image" -ec '
  [ "$(stat -c "%u:%g" /data/bridge/state.fixture)" = "3456:4567" ]
  [ "$(stat -c "%a" /data/bridge/state.fixture)" = "600" ]
  [ "$(cat /data/bridge/state.fixture)" = "existing sync state" ]
  [ "$(cat /data/bridge/run.fixture)" = "runtime 3456:4567" ]
'
if run 0 4567; then echo "Root PUID accepted" >&2; exit 1; fi
if run 3456 nope; then echo "Invalid PGID accepted" >&2; exit 1; fi
# The healthcheck must use the requested identity without initializing or
# changing the read-only volume. A mock checks isolation without networking.
cat > "$tmp/healthcheck" <<'MOCK'
#!/bin/sh
set -eu
[ "$(id -u)" = 1111 ]
[ "$(id -g)" = 2222 ]
grep -Eq '^CapEff:[[:space:]]+0+$' /proc/self/status
[ ! -r /data/bridge/state.fixture ]
MOCK
chmod 755 "$tmp/healthcheck"
docker run --rm -e PUID=1111 -e PGID=2222 -v "$vol:/data:ro" \
  -v "$tmp/healthcheck:/healthcheck.sh:ro" "$image" --healthcheck
docker run --rm --entrypoint sh -v "$vol:/data:ro" "$image" -ec '
  [ "$(stat -c "%u:%g" /data/bridge/state.fixture)" = "3456:4567" ]
'
# The existing fully rootless override remains possible for prepared volumes.
docker run --rm --read-only --tmpfs /tmp:mode=1777,size=32m --cap-drop ALL --user 3456:4567 --security-opt no-new-privileges:true \
  -e PUID=3456 -e PGID=4567 -v "$vol:/data" -e OPENTODO_URL=http://fixture -e OPENTODO_TOKEN=test \
    -v "$here/../../internal/cli/testdata/schema.golden.json:/schema.json:ro" \
    -v "$tmp/curl:/usr/bin/curl:ro" -v "$tmp/ot:/usr/local/bin/ot:ro" "$image" --dry-run
echo "Container identity and ownership migration regressions passed"
mkdir -p "$tmp/vault/TaskNotes/Tasks" "$tmp/vault/.obsidian/plugins/tasknotes"
printf '{}' > "$tmp/vault/.obsidian/plugins/tasknotes/data.json"
chmod -R a+rX "$tmp/vault"
chmod o+x "$tmp"
docker run --rm --user 1000:1000 --entrypoint ot -e BRIDGE_STORAGE=local \
  -v "$tmp/vault:/vault:ro" "$image" vault webdav --storage-check
if docker run --rm --user 1000:1000 --entrypoint ot -e BRIDGE_STORAGE=local "$image" vault webdav --storage-check; then
  echo "Missing bind mount accepted" >&2; exit 1
fi
echo "Local vault mount probe passed"
