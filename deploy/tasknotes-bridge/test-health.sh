#!/bin/sh
set -eu
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/data/bridge/.opentodo" "$tmp/bin"
sed "s@/data/bridge@$tmp/data/bridge@g" "$(dirname "$0")/healthcheck.sh" > "$tmp/health"
cat > "$tmp/bin/curl" <<'MOCK'
#!/bin/sh
case "$*" in
  *PROPFIND*) printf '%s' "${TEST_DAV_CODE:-207}";;
  *) printf '{"status":"ok","version":"%s"}' "${TEST_SERVER_VERSION:-1.25.2}";;
esac
MOCK
chmod +x "$tmp/bin/curl"
export PATH="$tmp/bin:$PATH" OPENTODO_URL=http://fixture OPENTODO_TOKEN=test WEBDAV_TASKS_URL=https://fixture/tasks WEBDAV_USERNAME=test WEBDAV_PASSWORD=test OPENTODO_EXPECTED_VERSION=1.25.2
status="$tmp/data/bridge/health.json"
echo '{}' > "$tmp/data/bridge/.opentodo/state.json"
record(){ jq -n --arg reason "$1" --argjson last "$2" --argjson fails "$3" '{reason:$reason,mode:"sync",last_success:$last,consecutive_failures:$fails}' > "$status"; }
check(){ sh "$tmp/health"; }
bad(){ if check; then echo "Unexpected health success" >&2; exit 1; fi; }
now=$(date +%s)
record ok "$now" 0
before=$(cksum "$status")
check
[ "$before" = "$(cksum "$status")" ]
record temporary-failure "$now" 2
check
record temporary-failure "$now" 3
bad
record deletion-guard "$now" 1
bad
record conflict "$now" 0
bad
record ok 1 0
bad
record ok "$now" 0
touch "$tmp/data/bridge/pending.json"
bad
rm "$tmp/data/bridge/pending.json"
TEST_DAV_CODE=401; export TEST_DAV_CODE
bad
unset TEST_DAV_CODE
TEST_SERVER_VERSION=9.9.9; export TEST_SERVER_VERSION
bad
unset TEST_SERVER_VERSION
check
echo "Health regressions passed"
