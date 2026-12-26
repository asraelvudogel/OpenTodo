#!/bin/sh
# Read-only: never call the sync command, acquire locks, or change state.
set -eu
fail(){ echo "$*" >&2; exit 1; }
status=/data/bridge/health.json
. /compatibility.sh
[ -s "$status" ] || fail "No completed bridge cycle yet"
reason=$(jq -er '.reason' "$status") || fail "Invalid health status"
# Report locks even during first import, before a successful cycle exists.
# This is intentionally unhealthy (not a container exit or automatic restart).
if [ "$reason" = file-locked ]; then
  locked=$(jq -r '.locked_mutations // 0' "$status")
  pending=$(jq -r '.pending_mutations // 0' "$status")
  next=$(jq -r '.next_retry_at // 0' "$status")
  fail "Sync deferred: file-locked (HTTP 423), locked mutations=$locked, pending=$pending, next_retry_at=$next"
fi
if [ "$reason" = compatibility ]; then
  detail=$(jq -r '.compatibility_detail // "check failed"' "$status")
  fail "Sync blocked: compatibility ($detail)"
fi
last=$(jq -er '.last_success' "$status")
failures=$(jq -er '.consecutive_failures' "$status")
mode=$(jq -er '.mode' "$status")
age=$(($(date +%s)-last))
max="${HEALTH_MAX_AGE_SECONDS:-900}"
case "$max" in ''|*[!0-9]*) fail "Invalid HEALTH_MAX_AGE_SECONDS";; esac
[ "$last" -gt 0 ] && { [ "$age" -le "$max" ] || [ -e /data/bridge/admin-paused.json ]; } || fail "No recent successful $mode cycle (reason=$reason, age=${age}s)"
case "$reason" in ok) ;; degraded) fail "Degraded: $(jq -r ' .quarantined // 0 ' "$status") quarantined TaskNote(s); unrelated tasks continue";; temporary-failure) [ "$failures" -lt 3 ] || fail "Repeated sync failure";; *) fail "Sync blocked: $reason";; esac
if [ -d /data/bridge/conflicts ] && [ -n "$(find /data/bridge/conflicts -type f -name '*.md' -print -quit)" ]; then fail "Retained conflict report needs review"; fi
[ ! -e /data/bridge/pending.json ] || fail "Pending WebDAV publication requires recovery"
if [ "$mode" = sync ]; then
  jq -e 'type == "object"' /data/bridge/.opentodo/state.json >/dev/null || fail "Persistent sync state missing or invalid"
fi
# Detect updates even between cycles, without approving or writing anything.
compat_identity || fail "Sync blocked: compatibility ($compat_detail)"
compat_strict || fail "Sync blocked: compatibility ($compat_detail)"
checked=$(jq -er '.compatibility_key' "$status") || fail "Compatibility check pending"
[ "$checked" = "$compat_key" ] || fail "OpenTodo/CLI identity changed; compatibility check pending"
compat=$(jq -er '.compatibility' "$status") || fail "Compatibility check pending"
case "$compat" in
  approved) jq -e --arg key "$compat_key" '.key==$key and .status=="approved"' "$compat_file" >/dev/null 2>&1 || fail "Compatibility approval missing";;
  warning) [ "$compat_mode" = warn ] || fail "Compatibility warning not allowed";;
  *) fail "Compatibility check pending";;
esac
version=$compat_version
# Depth 0 only, no write, no credentials or URL printed.
password="${WEBDAV_PASSWORD:-}"
if [ -n "${WEBDAV_PASSWORD_FILE:-}" ]; then password=$(cat "$WEBDAV_PASSWORD_FILE"); fi
code=$(curl --proto =https --silent --max-time 8 -o /dev/null -w '%{http_code}' --user "${WEBDAV_USERNAME:-}:$password" -X PROPFIND -H 'Depth: 0' -H 'Content-Type: application/xml' --data '<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>' "$WEBDAV_TASKS_URL") || fail "WebDAV unreachable"
[ "$code" = 207 ] || fail "WebDAV authentication or access failed (HTTP $code)"
if [ -e /data/bridge/admin-paused.json ]; then echo "Healthy: intentionally paused; last success ${age}s ago; API and WebDAV reachable"; exit 0; fi
echo "Healthy: $mode, last success ${age}s ago, OpenTodo $version; authenticated API and WebDAV; policy=$reason; compatibility=$compat"
