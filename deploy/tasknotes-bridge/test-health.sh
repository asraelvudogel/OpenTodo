#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/data/bridge/.opentodo" "$tmp/bin" "$tmp/image"
# Test the deployed code, with only absolute container paths redirected.
sed -e "s@/data/bridge@$tmp/data/bridge@g" -e "s@/usr/local/share/tasknotes-bridge@$tmp/image@g" "$here/compatibility.sh" > "$tmp/compat"
sed -e "s@/data/bridge@$tmp/data/bridge@g" -e "s@/compatibility.sh@$tmp/compat@g" "$here/healthcheck.sh" > "$tmp/health"
sed -e "s@/data/bridge@$tmp/data/bridge@g" -e "s@/data/sync.lock@$tmp/data/sync.lock@g" -e "s@/compatibility.sh@$tmp/compat@g" \
  -e 's/while :; do/for cycle in 1; do/' -e '/sleep "\$interval" \& wait \$!/d' "$here/entrypoint.sh" > "$tmp/entry"
cat > "$tmp/bin/curl" <<'MOCK'
#!/bin/sh
case "$*" in
  *PROPFIND*) printf '%s' "${TEST_DAV_CODE:-207}";;
  *) [ "${TEST_HEALTH_DOWN:-0}" = 0 ] || exit 22
     printf '{"status":"ok","version":"%s"}' "${TEST_SERVER_VERSION:-1.25.2}";;
esac
MOCK
cat > "$tmp/bin/ot" <<'MOCK'
#!/bin/sh
case "$*" in
  schema) echo schema >> "$CALLS"; [ "${TEST_BAD_SCHEMA:-0}" = 0 ] && cat "$SCHEMA" || echo '{}';;
  *--compatibility-check*) echo probe >> "$CALLS"
    [ "${TEST_BAD_PROBE:-0}" = 0 ] || exit 1
    echo '{"compatibility":1,"written":0,"created":0,"updated":0,"trashed":0,"conflicts":0}';;
  *) echo sync >> "$CALLS"
    case "${TEST_SYNC:-ok}" in
      locked) echo 'ot: WebDAV file-locked: 1 mutation(s) pending; journal retained' >&2; exit 1;;
      broken) echo '{"conflicts":0}';;
      incompatible) echo '{"error":{"message":"incompatible OpenTodo sync contract"}}'; exit 1;;
      *) echo '{"tasks":1,"written":0,"created":0,"updated":0,"trashed":0,"conflicts":0,"warnings":[],"cursor":1}';;
    esac;;
esac
MOCK
chmod +x "$tmp/bin/"*
export PATH="$tmp/bin:$PATH" OPENTODO_URL=http://fixture OPENTODO_TOKEN=test WEBDAV_TASKS_URL=https://fixture/tasks WEBDAV_USERNAME=test WEBDAV_PASSWORD=test OPENTODO_EXPECTED_VERSION= OT_COMPATIBILITY_MODE=auto
export CALLS="$tmp/calls" SCHEMA="$here/../../internal/cli/testdata/schema.golden.json"
touch "$CALLS"
sha256sum "$tmp/bin/ot" | cut -d ' ' -f1 > "$tmp/image/ot.sha256"
echo 1.25.2 > "$tmp/image/upstream-version"
status="$tmp/data/bridge/health.json"
approval="$tmp/data/bridge/compatibility.json"
echo '{}' > "$tmp/data/bridge/.opentodo/state.json"
state="$tmp/data/bridge/.opentodo/state.json"
entry(){ sh "$tmp/entry"; }
check(){ sh "$tmp/health"; }
bad(){ if check; then echo "Unexpected health success" >&2; exit 1; fi; }
count(){ grep -c "^$1$" "$CALLS" || true; }
assert_reason(){ jq -e --arg reason "$1" '.reason==$reason' "$status" >/dev/null; }
record(){ jq --arg reason "$1" --argjson last "$2" --argjson fails "$3" '. + {reason:$reason,last_success:$last,consecutive_failures:$fails}' "$status" > "$status.tmp"; mv "$status.tmp" "$status"; }
entry
check
[ "$(count probe)" = 1 ] && [ "$(count sync)" = 1 ]
entry
[ "$(count probe)" = 1 ] && [ "$(count sync)" = 2 ]
before=$(cksum "$status" "$approval")
check
[ "$before" = "$(cksum "$status" "$approval")" ]
# Expired approval rechecks unchanged version (e.g. rebuilt image under same tag).
jq '.checked_at=1' "$approval" > "$approval.tmp"; mv "$approval.tmp" "$approval"
entry
[ "$(count probe)" = 2 ] && [ "$(count sync)" = 3 ]
# Upgrade detected independently by Docker health before the next cycle.
TEST_SERVER_VERSION=1.26.0; export TEST_SERVER_VERSION
bad
entry
check
[ "$(count probe)" = 3 ] && [ "$(count sync)" = 4 ]
# A broken upgrade must not even invoke the sync (including pending publish).
TEST_SERVER_VERSION=1.27.0 TEST_BAD_PROBE=1; export TEST_SERVER_VERSION TEST_BAD_PROBE
echo '{"pending":"fixture"}' > "$tmp/data/bridge/pending.json"
echo '{"entries":[{"done":true},{"attempts":2,"retry_at":123}]}' > "$tmp/data/bridge/pending-progress.json"
protected=$(cksum "$state" "$tmp/data/bridge/pending.json" "$tmp/data/bridge/pending-progress.json" "$approval")
entry
assert_reason compatibility
bad
[ "$(count sync)" = 4 ]
[ "$protected" = "$(cksum "$state" "$tmp/data/bridge/pending.json" "$tmp/data/bridge/pending-progress.json" "$approval")" ]
if sh "$tmp/entry" --dry-run; then echo "Unexpected one-shot sync success"; exit 1; fi
[ "$(count sync)" = 4 ]
unset TEST_BAD_PROBE
TEST_SERVER_VERSION=1.28.0; export TEST_SERVER_VERSION
TEST_SYNC=locked; export TEST_SYNC
entry
assert_reason file-locked
jq -e '.locked_mutations==1 and .pending_mutations==1 and .next_retry_at==123' "$status" >/dev/null
if output=$(check 2>&1); then exit 1; fi
echo "$output" | grep 'file-locked.*locked mutations=1, pending=1, next_retry_at=123'
unset TEST_SYNC
rm "$tmp/data/bridge/pending.json" "$tmp/data/bridge/pending-progress.json"
entry
check
# A different executable demands another approval even at the same server version.
echo '# modified binary' >> "$tmp/bin/ot"
bad
TEST_BAD_SCHEMA=1; export TEST_BAD_SCHEMA
before=$(count sync)
entry; assert_reason compatibility; bad
[ "$(count sync)" = "$before" ]
unset TEST_BAD_SCHEMA
entry; check
[ "$(count sync)" = "$((before+1))" ]
# Live malformed reply/report invalidates approval; recovery rechecks.
TEST_SYNC=broken; export TEST_SYNC
entry; assert_reason compatibility; bad
[ ! -e "$approval" ]
unset TEST_SYNC
entry; check
TEST_SYNC=incompatible; export TEST_SYNC
entry; assert_reason compatibility; bad
unset TEST_SYNC
entry; check
# Explicit pin is not bypassed even by warn.
OPENTODO_EXPECTED_VERSION=1.25.2 OT_COMPATIBILITY_MODE=warn; export OPENTODO_EXPECTED_VERSION OT_COMPATIBILITY_MODE
before=$(count sync)
entry; assert_reason compatibility; bad
[ "$(count sync)" = "$before" ]
OPENTODO_EXPECTED_VERSION= OT_COMPATIBILITY_MODE=strict; export OPENTODO_EXPECTED_VERSION OT_COMPATIBILITY_MODE
entry; assert_reason compatibility; bad
[ "$(count sync)" = "$before" ]
# Strict rejects changed CLI even when the server is pinned.
TEST_SERVER_VERSION=1.25.2; export TEST_SERVER_VERSION
entry; assert_reason compatibility; bad
[ "$(count sync)" = "$before" ]
sha256sum "$tmp/bin/ot" | cut -d ' ' -f1 > "$tmp/image/ot.sha256"
entry; check
OT_COMPATIBILITY_MODE=warn TEST_BAD_PROBE=1; export OT_COMPATIBILITY_MODE TEST_BAD_PROBE
entry; check
jq -e '.compatibility=="warning"' "$status" >/dev/null
unset TEST_BAD_PROBE
OT_COMPATIBILITY_MODE=auto; export OT_COMPATIBILITY_MODE
entry; check
now=$(date +%s)
record temporary-failure "$now" 2; check
record temporary-failure "$now" 3; bad
record deletion-guard "$now" 1; bad
record conflict "$now" 0; bad
record ok 1 0; bad
record ok "$now" 0
touch "$tmp/data/bridge/pending.json"; bad
rm "$tmp/data/bridge/pending.json"
TEST_DAV_CODE=401; export TEST_DAV_CODE
bad
unset TEST_DAV_CODE
TEST_HEALTH_DOWN=1; export TEST_HEALTH_DOWN
bad
unset TEST_HEALTH_DOWN
check
echo "Compatibility and health regressions passed"
