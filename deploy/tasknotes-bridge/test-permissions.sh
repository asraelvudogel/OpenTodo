#!/bin/sh
# Real container/volume regression, no API or WebDAV traffic.
set -eu
image="${1:-bridge-ci}"
tmp=$(mktemp -d)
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
printf 'runtime %s:%s\n' "$(id -u)" "$(id -g)" > /data/bridge/run.fixture
MOCK
chmod 755 "$tmp/ot"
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
    -v "$tmp/ot:/usr/local/bin/ot:ro" "$image" --dry-run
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
docker run --rm --read-only --cap-drop ALL --user 3456:4567 --security-opt no-new-privileges:true \
  -e PUID=3456 -e PGID=4567 -v "$vol:/data" -v "$tmp/ot:/usr/local/bin/ot:ro" "$image" --dry-run
echo "Container identity and ownership migration regressions passed"
