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
record file-locked 0 1
jq '. + {locked_mutations:1,pending_mutations:1,next_retry_at:123}' "$status" > "$status.tmp"
mv "$status.tmp" "$status"
before=$(cksum "$status")
if output=$(check 2>&1); then echo "Unexpected lock health success" >&2; exit 1; fi
echo "$output" | grep 'file-locked.*locked mutations=1, pending=1, next_retry_at=123'
[ "$before" = "$(cksum "$status")" ]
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
# One isolated entrypoint cycle: the real shell classifies the CLI failure
# and reports the persisted queue, without altering last_success.
sed -e "s@/data/bridge@$tmp/data/bridge@g" -e "s@/data/sync.lock@$tmp/data/sync.lock@g" \
  -e 's/while :; do/for cycle in 1; do/' -e '/sleep "\$interval" \& wait \$!/d' \
  "$(dirname "$0")/entrypoint.sh" > "$tmp/entry"
cat > "$tmp/bin/ot" <<'MOCK'
#!/bin/sh
echo 'ot: WebDAV file-locked: 1 mutation(s) pending; journal retained' >&2
exit 1
MOCK
chmod +x "$tmp/bin/ot"
record ok "$now" 0
echo '{}' > "$tmp/data/bridge/pending.json"
echo '{"entries":[{"done":true},{"attempts":2,"retry_at":123}]}' > "$tmp/data/bridge/pending-progress.json"
OPENTODO_EXPECTED_VERSION= sh "$tmp/entry"
jq -e --argjson last "$now" '.reason=="file-locked" and .last_success==$last and .locked_mutations==1 and .pending_mutations==1 and .next_retry_at==123' "$status" >/dev/null
rm "$tmp/data/bridge/pending.json" "$tmp/data/bridge/pending-progress.json"
echo "Health regressions passed"
