#!/bin/sh
# Read-only: never call the sync command, acquire locks, or change state.
set -eu
fail(){ echo "$*" >&2; exit 1; }
status=/data/bridge/health.json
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
last=$(jq -er '.last_success' "$status")
failures=$(jq -er '.consecutive_failures' "$status")
mode=$(jq -er '.mode' "$status")
age=$(($(date +%s)-last))
max="${HEALTH_MAX_AGE_SECONDS:-900}"
case "$max" in ''|*[!0-9]*) fail "Invalid HEALTH_MAX_AGE_SECONDS";; esac
[ "$last" -gt 0 ] && [ "$age" -le "$max" ] || fail "No recent successful $mode cycle (reason=$reason, age=${age}s)"
case "$reason" in ok) ;; temporary-failure) [ "$failures" -lt 3 ] || fail "Repeated sync failure";; *) fail "Sync blocked: $reason";; esac
if [ -d /data/bridge/conflicts ] && [ -n "$(find /data/bridge/conflicts -type f -name '*.md' -print -quit)" ]; then fail "Retained conflict report needs review"; fi
[ ! -e /data/bridge/pending.json ] || fail "Pending WebDAV publication requires recovery"
if [ "$mode" = sync ]; then
  jq -e 'type == "object"' /data/bridge/.opentodo/state.json >/dev/null || fail "Persistent sync state missing or invalid"
fi
# Authenticated health reveals the version (anonymous health hides it).
api=$(curl --silent --show-error --fail --max-time 8 -H "Authorization: Bearer ${OPENTODO_TOKEN:-}" "${OPENTODO_URL%/}/api/v1/health") || fail "OpenTodo API unreachable"
version=$(printf '%s' "$api" | jq -er 'select(.status=="ok") | .version | select(length>0)') || fail "OpenTodo API authentication or health failed"
if [ -n "${OPENTODO_EXPECTED_VERSION:-}" ]; then
  [ "${version#v}" = "${OPENTODO_EXPECTED_VERSION#v}" ] || fail "Unverified OpenTodo version: $version; expected $OPENTODO_EXPECTED_VERSION"
fi
# Depth 0 only, no write, no credentials or URL printed.
password="${WEBDAV_PASSWORD:-}"
if [ -n "${WEBDAV_PASSWORD_FILE:-}" ]; then password=$(cat "$WEBDAV_PASSWORD_FILE"); fi
code=$(curl --proto =https --silent --max-time 8 -o /dev/null -w '%{http_code}' --user "${WEBDAV_USERNAME:-}:$password" -X PROPFIND -H 'Depth: 0' -H 'Content-Type: application/xml' --data '<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>' "$WEBDAV_TASKS_URL") || fail "WebDAV unreachable"
[ "$code" = 207 ] || fail "WebDAV authentication or access failed (HTTP $code)"
echo "Healthy: $mode, last success ${age}s ago, OpenTodo $version; authenticated API and WebDAV; policy=$reason"
