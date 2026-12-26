#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/data/bridge/.opentodo" "$tmp/bin" "$tmp/image"
# Test the deployed code, with only absolute container paths redirected.
sed -e "s@/data/bridge@$tmp/data/bridge@g" -e "s@/usr/local/share/tasknotes-bridge@$tmp/image@g" "$here/compatibility.sh" > "$tmp/compat"
sed -e "s@/data/bridge@$tmp/data/bridge@g" -e "s@/compatibility.sh@$tmp/compat@g" -e "s@/storage.sh@$tmp/storage@g" "$here/healthcheck.sh" > "$tmp/health"
sed -e "s@/data/bridge@$tmp/data/bridge@g" "$here/gotify.sh" > "$tmp/gotify"
sed -e "s@/data/bridge@$tmp/data/bridge@g" "$here/notifications.sh" > "$tmp/notifications"
cp "$here/observability.sh" "$tmp/observability"
cp "$here/storage.sh" "$tmp/storage"
sed -e "s@/data/bridge@$tmp/data/bridge@g" "$here/admin.sh" > "$tmp/admin"
printf "\nadmin_wait() { :; }\n" >> "$tmp/admin"
sed -e "s@/admin.sh@$tmp/admin@g" -e "s@/observability.sh@$tmp/observability@g" -e "s@/gotify.sh@$tmp/gotify@g" -e "s@/notifications.sh@$tmp/notifications@g" -e "s@/data/bridge@$tmp/data/bridge@g" -e "s@/data/sync.lock@$tmp/data/sync.lock@g" -e "s@/compatibility.sh@$tmp/compat@g" -e "s@/storage.sh@$tmp/storage@g" \
  -e 's/while :; do/for cycle in 1; do/' -e '/admin_wait "\$interval"/d' "$here/entrypoint.sh" > "$tmp/entry"
cat > "$tmp/bin/curl" <<'MOCK'
#!/bin/sh
case "$*" in
  *https://ntfy.fixture/*)
    [ "$(cat)" = "${TEST_NTFY_HEADER:-}" ] || exit 1
    # Assert tokens never travel in argv or payload; expect the root JSON URL.
    case "$*" in *fixture-ntfy-token*|*wrong-token*) exit 1;; esac
    while [ "$#" -gt 0 ]; do
      if [ "$1" = --data-binary ]; then shift; printf '%s\n' "$1" >> "$NTFY_PUSHES"; fi
      if [ "$#" = 1 ]; then [ "$1" = "https://ntfy.fixture/" ] || exit 1; fi
      shift
    done
    printf '%s' "${TEST_NTFY_CODE:-200}";;
  */message*) 
    [ "$(cat)" = "X-Gotify-Key: fixture-app-token" ] || exit 1
    while [ "$#" -gt 0 ]; do
      if [ "$1" = --data-binary ]; then shift; printf '%s\n' "$1" >> "$PUSHES"; fi
      shift
    done
    printf '%s' "${TEST_GOTIFY_CODE:-200}";;
  *PROPFIND*) printf '%s' "${TEST_DAV_CODE:-207}";;
  *) [ "${TEST_HEALTH_DOWN:-0}" = 0 ] || exit 22
     printf '{"status":"ok","version":"%s"}' "${TEST_SERVER_VERSION:-1.25.2}";;
esac
MOCK
cat > "$tmp/bin/ot" <<'MOCK'
#!/bin/sh
case "$*" in
  schema) echo schema >> "$CALLS"; [ "${TEST_BAD_SCHEMA:-0}" = 0 ] && cat "$SCHEMA" || echo '{}';;
  *--storage-check*) [ "${TEST_LOCAL_DOWN:-0}" = 0 ];;
  *--compatibility-check*) echo probe >> "$CALLS"
    [ "${TEST_BAD_PROBE:-0}" = 0 ] || exit 1
    echo '{"compatibility":1,"written":0,"created":0,"updated":0,"trashed":0,"conflicts":0}';;
  *) echo sync >> "$CALLS"
    printf "%s\n" "${TASKNOTES_DRY_RUN:-false}" > "$CALLS.mode"
    case "${TEST_SYNC:-ok}" in
      archive) echo '{"tasks":20,"written":5,"created":0,"updated":0,"trashed":5,"conflicts":0,"warnings":[],"cursor":3,"bridge":{"active":15,"archived":5,"removed":0,"archive_warning":true,"changes":[{"kind":"archived","direction":"TaskNotes → OpenTodo","title":"Archive title","fields":["deleted_at","priority"],"details":[{"field":"priority","before":"2","after":"1"}]}]}}';;
      degraded) echo '{"tasks":2,"written":1,"created":0,"updated":0,"trashed":0,"conflicts":0,"quarantined":1,"warnings":["TaskNote quarantined: \"private filename.md\" (missing YAML)"],"cursor":2}';;
      transient) echo 'ot: connection reset by peer' >&2; exit 1;;
      locked) echo 'ot: WebDAV file-locked: 1 mutation(s) pending; journal retained' >&2; exit 1;;
      broken) echo '{"conflicts":0}';;
      incompatible) echo '{"error":{"message":"incompatible OpenTodo sync contract"}}'; exit 1;;
      *) echo '{"tasks":1,"written":0,"created":0,"updated":0,"trashed":0,"conflicts":0,"warnings":[],"cursor":1}';;
    esac;;
esac
MOCK
chmod +x "$tmp/bin/"*
export PATH="$tmp/bin:$PATH" OPENTODO_URL=http://fixture OPENTODO_TOKEN=test WEBDAV_TASKS_URL=https://fixture/tasks WEBDAV_USERNAME=test WEBDAV_PASSWORD=test OPENTODO_EXPECTED_VERSION= OT_COMPATIBILITY_MODE=auto
export TASKNOTES_DRY_RUN=false
export PUSHES="$tmp/pushes"
export NTFY_PUSHES="$tmp/ntfy-pushes"
touch "$PUSHES" "$NTFY_PUSHES"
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
BRIDGE_STORAGE=local TEST_DAV_CODE=401 sh "$tmp/health"
if BRIDGE_STORAGE=local TEST_LOCAL_DOWN=1 sh "$tmp/health"; then
  echo "Missing local vault reported healthy" >&2; exit 1
fi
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

# Optional Gotify, real entrypoint with stub endpoint. Count only successful
# alert attempts; health remains independent of the notification transport.
export GOTIFY_URL=https://gotify.fixture GOTIFY_TOKEN=fixture-app-token GOTIFY_REMINDER_SECONDS=0
push_count(){ wc -l < "$PUSHES" | tr -d ' '; }
[ "$(push_count)" = 0 ]
export TEST_SYNC=degraded
entry; assert_reason degraded; bad
[ "$(push_count)" = 1 ]
jq -e '.quarantined==1 and .last_success>0' "$status" >/dev/null
jq -e '.priority==6 and (.message|contains("1 tracked"))' "$PUSHES" >/dev/null
! grep -q 'private filename\|fixture-app-token' "$PUSHES"
entry; [ "$(push_count)" = 1 ] # restart / persistent dedup
unset TEST_SYNC
entry; check; [ "$(push_count)" = 2 ]
tail -1 "$PUSHES" | jq -e '.priority==3' >/dev/null
export TEST_SYNC=transient
entry; entry; [ "$(push_count)" = 2 ]
entry; [ "$(push_count)" = 3 ]
unset TEST_SYNC
entry; [ "$(push_count)" = 4 ]
export TEST_SYNC=degraded TEST_GOTIFY_CODE=503
entry; assert_reason degraded; [ "$(push_count)" = 5 ]
entry; [ "$(push_count)" = 5 ] # retry backoff
jq -e '.active=="" and .retry>0' "$tmp/data/bridge/gotify.json" >/dev/null
jq '.retry=0' "$tmp/data/bridge/gotify.json" > "$tmp/alert.tmp"; mv "$tmp/alert.tmp" "$tmp/data/bridge/gotify.json"
unset TEST_GOTIFY_CODE
entry; [ "$(push_count)" = 6 ]
unset TEST_SYNC
entry; check; [ "$(push_count)" = 7 ]
echo "Gotify incident, recovery, deduplication and failure isolation regressions passed"

export TEST_SYNC=archive GOTIFY_LOG_LEVEL=WARNING GOTIFY_INCLUDE_TASK_TITLES=true
entry; [ "$(push_count)" = 8 ]
tail -1 "$PUSHES" | jq -e '.priority==5 and (.message|contains("Archive title"))' >/dev/null
export GOTIFY_INCLUDE_TASK_TITLES=false
entry; ! tail -1 "$PUSHES" | grep -q 'Archive title'
unset TEST_SYNC
export GOTIFY_LOG_LEVEL=DEBUG GOTIFY_NOTIFY_UNCHANGED=true
entry; tail -1 "$PUSHES" | jq -e '.priority==0 and (.message|contains("Tasks: 1"))' >/dev/null
echo "Archive warning, title opt-in and DEBUG no-change tests passed"

# Persistence, ENV precedence, pause and single requested Dry-Run.
export HISTORY_INCLUDE_TASK_TITLES=true
printf '%s
' '{"SYNC_INTERVAL_SECONDS":"45","ARCHIVE_MAX_COUNT":"77","LOG_LEVEL":"TRACE"}' > "$tmp/data/bridge/admin-settings.json"
export TEST_SYNC=archive
entry
jq -e '.level=="WARNING" and .archived==5 and .changes[0].title=="Archive title"' "$tmp/data/bridge/last-cycle.json" >/dev/null
test -s "$tmp/data/bridge/history/$(date -u +%F).jsonl"
unset TEST_SYNC
touch "$tmp/data/bridge/admin-paused.json"
before=$(count sync); entry; [ "$(count sync)" = "$before" ]
echo '{"action":"dry-run"}' > "$tmp/data/bridge/admin-request.json"
entry; jq -e '.mode=="dry-run"' "$status" >/dev/null
[ "$(cat "$CALLS.mode")" = true ]
[ "$(count sync)" = "$((before+1))" ]
echo '{"action":"test"}' > "$tmp/data/bridge/admin-request.json"
entry; jq -e '.opentodo=="ok" and .webdav=="ok"' "$tmp/data/bridge/admin-test.json" >/dev/null
[ "$(count sync)" = "$((before+1))" ]
rm "$tmp/data/bridge/admin-paused.json"
printf '%s
' '{"ARCHIVE_MAX_COUNT":"not-a-number"}' > "$tmp/data/bridge/admin-settings.json"
before=$(count sync); entry; [ "$(count sync)" = "$before" ]
assert_reason configuration
echo "Administration scheduler, history, pause, dry-run and connection test regressions passed"
export LOG_LEVEL= GOTIFY_LOG_LEVEL= HISTORY_INCLUDE_TASK_TITLES=
printf '%s\n' '{"LOG_LEVEL":"DEBUG","GOTIFY_LOG_LEVEL":"ERROR","HISTORY_INCLUDE_TASK_TITLES":"true"}' > "$tmp/data/bridge/admin-settings.json"
export TEST_SYNC=archive
entry
jq -e '.changes[0].title=="Archive title"' "$tmp/data/bridge/last-cycle.json" >/dev/null
# Pausing doesn't bypass actual connection health.
record ok 1 0; touch "$tmp/data/bridge/admin-paused.json"; check
TEST_DAV_CODE=401; export TEST_DAV_CODE; bad; unset TEST_DAV_CODE
rm "$tmp/data/bridge/admin-paused.json"
echo "Blank ENV precedence and paused health passed"

export TEST_SYNC=archive GOTIFY_LOG_LEVEL=DEBUG GOTIFY_INCLUDE_TASK_TITLES=false GOTIFY_INCLUDE_FIELD_CHANGES=true HISTORY_INCLUDE_FIELD_CHANGES=false
entry
tail -1 "$PUSHES" | jq -e '(.message|contains("priority: 2 → 1")) and (.message|contains("Archive title")|not)' >/dev/null
jq -e '.changes[0]|has("details")|not' "$tmp/data/bridge/last-cycle.json" >/dev/null
echo "Bounded before/after details and independent sink privacy passed"

# ntfy-only, with persistent deduplication and recovery. No push by default.
ntfy_count(){ wc -l < "$NTFY_PUSHES" | tr -d ' '; }
[ "$(ntfy_count)" = 0 ]
export GOTIFY_URL= NTFY_URL=https://ntfy.fixture NTFY_TOPIC=bridge-private NTFY_REMINDER_SECONDS=0
export NTFY_TOKEN=wrong-token NTFY_TOKEN_FILE="$tmp/ntfy-token" TEST_NTFY_HEADER='Authorization: Bearer fixture-ntfy-token'
printf '%s\n' fixture-ntfy-token > "$NTFY_TOKEN_FILE"
export NTFY_LOG_LEVEL=WARNING TEST_SYNC=degraded
gotify_before=$(push_count)
entry; [ "$(ntfy_count)" = 1 ]; [ "$(push_count)" = "$gotify_before" ]
tail -1 "$NTFY_PUSHES" | jq -e '.topic=="bridge-private" and .priority==4 and (.message|contains("private filename")|not)' >/dev/null
entry; [ "$(ntfy_count)" = 1 ]
unset TEST_SYNC
entry; check; [ "$(ntfy_count)" = 2 ]
tail -1 "$NTFY_PUSHES" | jq -e '.priority==2 and (.title|contains("recovered"))' >/dev/null
# Count threshold, critical priority and reminders independent from Gotify.
export NTFY_ERROR_AFTER=2 TEST_SYNC=transient
entry; [ "$(ntfy_count)" = 2 ]
entry; [ "$(ntfy_count)" = 3 ]
tail -1 "$NTFY_PUSHES" | jq -e '.priority==5' >/dev/null
unset TEST_SYNC
entry; check; [ "$(ntfy_count)" = 4 ]
# Both transports enabled; a failed ntfy delivery cannot suppress Gotify.
export GOTIFY_URL=https://gotify.fixture GOTIFY_LOG_LEVEL=WARNING TEST_SYNC=degraded TEST_NTFY_CODE=503
entry; assert_reason degraded; [ "$(ntfy_count)" = 5 ]; [ "$(push_count)" = "$((gotify_before+1))" ]
jq -e '.active=="" and .retry>0' "$tmp/data/bridge/ntfy.json" >/dev/null
jq -e '.active=="degraded"' "$tmp/data/bridge/gotify.json" >/dev/null
entry; [ "$(ntfy_count)" = 5 ]; [ "$(push_count)" = "$((gotify_before+1))" ]
jq '.retry=0' "$tmp/data/bridge/ntfy.json" > "$tmp/alert.tmp"; mv "$tmp/alert.tmp" "$tmp/data/bridge/ntfy.json"
unset TEST_NTFY_CODE
entry; [ "$(ntfy_count)" = 6 ]
unset TEST_SYNC
entry; check; [ "$(ntfy_count)" = 7 ]
# Independent privacy and quiet summary controls; include fields only when opted in.
export NTFY_LOG_LEVEL=DEBUG NTFY_NOTIFY_UNCHANGED=true NTFY_INCLUDE_TASK_TITLES=true NTFY_INCLUDE_FIELD_CHANGES=true TEST_SYNC=archive
entry
tail -1 "$NTFY_PUSHES" | jq -e '.priority==4 and (.message|contains("Archive title")) and (.message|contains("priority: 2 → 1"))' >/dev/null
export NTFY_INCLUDE_TASK_TITLES=false NTFY_INCLUDE_FIELD_CHANGES=false
entry
tail -1 "$NTFY_PUSHES" | jq -e '(.message|contains("Archive title")|not) and (.message|contains("priority: 2 → 1")|not)' >/dev/null
unset TEST_SYNC
entry; tail -1 "$NTFY_PUSHES" | jq -e '.priority==1 and (.message|contains("Tasks: 1"))' >/dev/null
# Test command runs without syncing and sends to both configured providers.
before=$(count sync); echo '{"action":"test"}' > "$tmp/data/bridge/admin-request.json"
entry; [ "$(count sync)" = "$before" ]
jq -e '.gotify=="ok" and .ntfy=="ok"' "$tmp/data/bridge/admin-test.json" >/dev/null
# No secrets in persisted incident state or test results; target/topic change resets dedup.
! grep -q 'fixture-ntfy-token\|bridge-private\|wrong-token' "$tmp/data/bridge/ntfy.json" "$tmp/data/bridge/admin-test.json"
export GOTIFY_URL= NTFY_LOG_LEVEL=WARNING TEST_SYNC=degraded
entry; n=$(ntfy_count); entry; [ "$(ntfy_count)" = "$n" ]
export NTFY_TOPIC=bridge-other
entry; [ "$(ntfy_count)" = "$((n+1))" ]
tail -1 "$NTFY_PUSHES" | jq -e '.topic=="bridge-other"' >/dev/null
# Open topics: no credential header. Size cap preserves UTF-8 and clearly truncates.
unset NTFY_TOKEN NTFY_TOKEN_FILE TEST_NTFY_HEADER
. "$tmp/notifications"
long=$(jq -nr '"🌱" * 2000')
ntfy_send "Test" "$long" 0
tail -1 "$NTFY_PUSHES" | jq -e '.priority==1 and (.message|utf8bytelength<=4096) and (.message|contains("truncated"))' >/dev/null
n=$(ntfy_count)
# Unsafe destination/topic or a configured but unreadable token file is rejected.
if NTFY_TOPIC='bad/topic' ntfy_send Test Test 0; then exit 1; fi
if NTFY_URL='https://ntfy.fixture/?token=oops' ntfy_send Test Test 0; then exit 1; fi
if NTFY_TOKEN_FILE="$tmp/missing-token" ntfy_send Test Test 0; then exit 1; fi
[ "$(ntfy_count)" = "$n" ]
echo "ntfy transport, title/field opt-in, independent incident/recovery, retry, token file and connection tests passed"
