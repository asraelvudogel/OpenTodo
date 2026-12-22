#!/bin/sh
set -eu
umask 077
interval="${SYNC_INTERVAL_SECONDS:-30}"
case "$interval" in ''|*[!0-9]*) echo "Invalid sync interval" >&2; exit 2;; esac
[ "$interval" -ge 5 ] || exit 2
if [ "$#" -gt 0 ]; then
  exec flock -n /data/sync.lock ot vault webdav "$@"
fi
mkdir -p /data/bridge
trap 'exit 0' TERM INT
status=/data/bridge/health.json
out=$(mktemp)
err=$(mktemp)
trap 'rm -f "$out" "$err"' EXIT
last=0
last_real=0
failures=0
if [ -r "$status" ]; then
  last=$(jq -r '.last_success // 0' "$status" || echo 0)
  last_real=$(jq -r '.last_real_sync // 0' "$status" || echo 0)
fi
mode=sync
case "$(printf %s "${TASKNOTES_DRY_RUN:-false}" | tr "[:upper:]" "[:lower:]" | tr -d "[:space:]")" in true|TRUE|1|yes|YES|on|ON) mode=dry-run;; esac
while :; do
  started=$(date +%s)
  reason=ok
  conflicts=0
  warnings=0
  # Do not sync against an unexpected explicitly pinned server version.
  : > "$out"; : > "$err"
  version_ok=true
  if [ -n "${OPENTODO_EXPECTED_VERSION:-}" ]; then
    actual=$(curl -fsS --max-time 8 -H "Authorization: Bearer ${OPENTODO_TOKEN:-}" "${OPENTODO_URL%/}/api/v1/health" 2>/dev/null | jq -r '.version // empty' || true)
    if [ -z "$actual" ]; then
      version_ok=false; echo 'API authentication or health/version unavailable' > "$err"
    elif [ "${actual#v}" != "${OPENTODO_EXPECTED_VERSION#v}" ]; then
      version_ok=false; echo 'OpenTodo incompatible with configured expected version' > "$err"
    fi
  fi
  if [ "$version_ok" = true ] && flock -n /data/sync.lock ot --json vault webdav >"$out" 2>"$err" && jq -e 'type == "object" and has("conflicts")' "$out" >/dev/null; then
    last=$(date +%s)
    [ "$mode" != sync ] || last_real=$last
    failures=0
    conflicts=$(jq -r '.conflicts' "$out")
    warnings=$(jq -r '.warnings | length' "$out")
    [ "$conflicts" -eq 0 ] || reason=conflict
    jq -r '"TaskNotes: \(.tasks) tasks; \(.created) created, \(.updated) updated, \(.trashed) trashed, \(.written) writes, \(.conflicts) conflicts, \(.warnings|length) warnings; cursor \(.cursor)"' "$out"
  else
    failures=$((failures+1))
    reason=temporary-failure
    if grep -qi 'deletion guard\|deletion cap' "$err" "$out"; then reason=deletion-guard
    elif grep -Eqi 'HTTP (401|403)|unauthorized|forbidden|invalid token|credentials|authentication' "$err" "$out"; then reason=authentication
    elif grep -Eqi 'conflict|changed during|pending journal' "$err" "$out"; then reason=conflict
    elif grep -Eqi 'refused|unknown.field|newer ot|incompatible' "$err" "$out"; then reason=compatibility
    elif grep -Eqi 'not found|configuration|invalid WebDAV|HTTP 404' "$err" "$out"; then reason=configuration
    fi
    # Error details for the operator; never log JSON reports or credentials.
    cat "$err" >&2
    echo "Bridge sync failed ($reason); state retained. Retrying after interval." >&2
  fi
  jq -n --arg reason "$reason" --arg mode "$mode" --argjson start "$started" --argjson success "$last" --argjson real "$last_real" --argjson failures "$failures" --argjson conflicts "$conflicts" --argjson warnings "$warnings" \
    '{reason:$reason,mode:$mode,last_attempt:$start,last_success:$success,last_real_sync:$real,consecutive_failures:$failures,conflicts:$conflicts,warnings:$warnings}' > "$status.tmp"
  mv -f "$status.tmp" "$status"
  sleep "$interval" & wait $!
done
