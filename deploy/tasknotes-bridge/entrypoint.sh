#!/bin/sh
set -eu
umask 077
interval="${SYNC_INTERVAL_SECONDS:-30}"
case "$interval" in ''|*[!0-9]*) echo "Invalid sync interval" >&2; exit 2;; esac
[ "$interval" -ge 5 ] || exit 2
mkdir -p /data/bridge
. /compatibility.sh
. /storage.sh
. /gotify.sh
. /notifications.sh
. /observability.sh
. /admin.sh
exec 9>>/data/sync.lock
if [ "$#" -gt 0 ]; then
  flock -n 9 || exit 1
  for arg do
    case "$arg" in --server|--server=*|-server|-server=*|--profile|--profile=*|-profile|-profile=*|--workspace|--workspace=*|-workspace|-workspace=*) echo "Manual server/profile/workspace overrides bypass configured compatibility identity; use environment configuration instead" >&2; exit 2;; esac
  done
  if ! compat_gate; then echo "Bridge compatibility blocked: $compat_detail" >&2; exit 1; fi
  export TASKNOTES_DRY_RUN="${TASKNOTES_DRY_RUN:-true}"
  exec ot vault webdav "$@"
fi
trap 'exit 0' TERM INT
status=/data/bridge/health.json
out=$(mktemp)
err=$(mktemp)
event=$(mktemp)
admin_init || { echo "Bridge admin initialization failed" >&2; exit 2; }
trap 'admin_stop; rm -f "$out" "$err" "$event"' EXIT
last=0
last_real=0
failures=0
previous_reason=
previous_digest=
if [ -r "$status" ]; then
  last=$(jq -r '.last_success // 0' "$status" || echo 0)
  last_real=$(jq -r '.last_real_sync // 0' "$status" || echo 0)
  failures=$(jq -er '.consecutive_failures | select(type=="number" and .>=0 and floor==.)' "$status" 2>/dev/null || echo 0)
  previous_reason=$(jq -r '.reason // empty' "$status" 2>/dev/null || true)
  previous_digest=$(jq -r '.diagnostic_digest // empty' "$status" 2>/dev/null || true)
fi
mode=sync
case "$(printf %s "${TASKNOTES_DRY_RUN:-false}" | tr "[:upper:]" "[:lower:]" | tr -d "[:space:]")" in true|TRUE|1|yes|YES|on|ON) mode=dry-run;; esac
while :; do
  if ! admin_read_settings; then
    echo "Bridge: invalid administration settings; refusing to sync" >&2
    # Change health metadata only. Never touch the task state or journal.
    if [ -r "$status" ]; then
      jq -c '.reason="configuration" | .last_attempt=now|.last_attempt|=floor' "$status" > "$status.tmp" && mv -f "$status.tmp" "$status" || true
    fi
    sleep 5 & wait $!
    continue
  fi
  mode=sync
  if truthy "$TASKNOTES_DRY_RUN"; then mode=dry-run; fi
  # Do not consume a queued request before the existing sync lease is held.
  if [ -e "$admin_dir/admin-paused.json" ] && [ ! -e "$admin_dir/admin-request.json" ]; then
    admin_wait 1
    continue
  fi
  started=$(date +%s)
  reason=ok
  conflicts=0
  warnings=0
  quarantined=0
  digest=
  # Hold the same lock from preflight through the sync; no pending
  # publication can start before the gate approves the current identity.
  : > "$out"; : > "$err"
  gate_ok=false
  compat_state=blocked; compat_detail="sync lock busy"; compat_key=; compat_version=; compat_sha=
  if flock -n 9; then
    admin_take_request
    if [ "$admin_action" = test ]; then
      admin_running test || true
      admin_test || echo "Bridge: connection test could not be recorded" >&2
      rm -f "$admin_dir/admin-running.json"
      flock -u 9
      # Keep the cadence. Paused mode remains paused.
      admin_wait 1
      continue
    fi
    if [ "$admin_action" = dry-run ]; then mode=dry-run; fi
    admin_running "$mode" || true
    if compat_gate; then gate_ok=true
    else printf 'Bridge compatibility blocked: %s\n' "$compat_detail" > "$err"; fi
  else
    echo "Bridge sync lock busy; retrying after interval" >&2
    sleep 5 & wait $!
    continue
  fi
  sync_rc=1
  report_ok=false
  if [ "$gate_ok" = true ]; then
    sync_rc=0
    if [ "$mode" = dry-run ]; then TASKNOTES_DRY_RUN=true ot --json vault webdav >"$out" 2>"$err" || sync_rc=$?
    else TASKNOTES_DRY_RUN=false ot --json vault webdav >"$out" 2>"$err" || sync_rc=$?; fi
  fi
  if [ "$sync_rc" = 0 ] && jq -e 'type == "object" and ([.tasks,.created,.updated,.trashed,.written,.conflicts,.cursor] | all(type=="number" and .>=0 and floor==.)) and ((.quarantined // 0)|type=="number" and .>=0 and floor==.) and has("warnings") and (.warnings==null or ((.warnings|type)=="array" and all(.warnings[]; type=="string")))' "$out" >/dev/null; then
    report_ok=true
    last=$(date +%s)
    [ "$mode" != sync ] || last_real=$last
    failures=0
    conflicts=$(jq -r '.conflicts' "$out")
    warnings=$(jq -r '.warnings | length' "$out")
    quarantined=$(jq -r '.quarantined // 0' "$out")
    if [ "$quarantined" -gt 0 ]; then
      reason=degraded
      digest=$(jq -c '[(.warnings // [])[] | select(startswith("TaskNote quarantined:"))] | sort' "$out" | sha256sum)
      digest=${digest%% *}
      if [ "$digest" != "$previous_digest" ]; then
        printf "Bridge: %s tracked TaskNote(s) quarantined; state retained.\n" "$quarantined" >&2
      fi
    fi
    [ "$conflicts" -eq 0 ] || reason=conflict
  else
    failures=$((failures+1))
    reason=temporary-failure
    if [ "$gate_ok" = false ] && [ "$compat_detail" != "sync lock busy" ]; then reason=compatibility
    elif [ "$sync_rc" = 0 ]; then reason=compatibility; compat_detail="Invalid CLI sync report"
    elif grep -qi 'deletion guard\|deletion cap' "$err" "$out"; then reason=deletion-guard
    elif grep -Eqi 'HTTP (401|403)|unauthorized|forbidden|invalid token|credentials|authentication' "$err" "$out"; then reason=authentication
    elif grep -qi 'tracked TaskNote.*identity' "$err" "$out"; then reason=identity-conflict
    elif grep -Eqi 'file-locked|HTTP 423' "$err" "$out"; then reason=file-locked
    elif grep -Eqi 'conflict|changed during|pending journal|HTTP 412' "$err" "$out"; then reason=conflict
    elif grep -Eqi 'refused|unknown.field|newer ot|incompatible' "$err" "$out"; then reason=compatibility; compat_detail="CLI reported an incompatible sync contract"
    elif grep -Eqi 'not found|configuration|invalid WebDAV|HTTP 404' "$err" "$out"; then reason=configuration
    fi
    if [ "$reason" = compatibility ]; then
      compat_state=blocked
      # Invalidate only the current identity, not a prior known-good rollback.
      if [ -n "$compat_key" ] && jq -e --arg key "$compat_key" '.key==$key' "$compat_file" >/dev/null 2>&1; then
        rm -f "$compat_file"
      fi
    fi
    # Error details for the operator; never log JSON reports or credentials.
    # Log the first occurrence and periodic summaries; omit repeats of the
    # same error otherwise. State and retry behaviour are unchanged.
    digest=$(sha256sum "$err"); digest=${digest%% *}
    if [ "$reason" != "$previous_reason" ] || [ "$digest" != "$previous_digest" ] || [ "$((failures % 12))" -eq 0 ]; then
      if [ "$reason" = file-locked ]; then
        echo "Bridge sync deferred (file-locked); state retained. Pending mutations retry when due." >&2
      else
        echo "Bridge sync failed ($reason); state retained. Retrying after interval." >&2
      fi
    fi
  fi
  if { [ "$reason" = ok ] || [ "$reason" = degraded ]; } && [ -d /data/bridge/conflicts ] && [ -n "$(find /data/bridge/conflicts -type f -name '*.md' -print -quit)" ]; then
    reason=conflict
  fi
  if [ "$reason" = ok ] && [ -n "$previous_reason" ] && [ "$previous_reason" != ok ]; then
    echo "Bridge sync recovered from $previous_reason" >&2
  fi
  # The progress sidecar contains only indexes, completion and retry times.
  # Never read or log pending.json (it holds task contents).
  locked=0
  next_retry=0
  pending=0
  progress=/data/bridge/pending-progress.json
  if [ -f /data/bridge/pending.json ] && [ -r "$progress" ]; then
    locked=$(jq -er '[.entries[] | select(.done != true and (.attempts // 0) > 0)] | length' "$progress" 2>/dev/null || echo 0)
    pending=$(jq -er '[.entries[] | select(.done != true)] | length' "$progress" 2>/dev/null || echo 0)
    next_retry=$(jq -er '[.entries[] | select(.done != true and (.retry_at // 0) > 0) | .retry_at] | min // 0' "$progress" 2>/dev/null || echo 0)
  fi
  jq -n --arg digest "$digest" --argjson quarantined "$quarantined" --arg compatibility "$compat_state" --arg compatibility_detail "$compat_detail" --arg compatibility_key "$compat_key" --arg server_version "$compat_version" --arg cli_sha256 "$compat_sha" --arg compatibility_mode "$compat_mode" --argjson locked "$locked" --argjson pending "$pending" --argjson retry "$next_retry" --arg reason "$reason" --arg mode "$mode" --argjson start "$started" --argjson success "$last" --argjson real "$last_real" --argjson failures "$failures" --argjson conflicts "$conflicts" --argjson warnings "$warnings" \
    '{reason:$reason,diagnostic_digest:$digest,quarantined:$quarantined,mode:$mode,last_attempt:$start,last_success:$success,last_real_sync:$real,consecutive_failures:$failures,conflicts:$conflicts,warnings:$warnings,locked_mutations:$locked,pending_mutations:$pending,next_retry_at:$retry,compatibility:$compatibility,compatibility_detail:$compatibility_detail,compatibility_key:$compatibility_key,server_version:$server_version,cli_sha256:$cli_sha256,compatibility_mode:$compatibility_mode}' > "$status.tmp"
  mv -f "$status.tmp" "$status"
  previous_reason=$reason
  previous_digest=$digest
  rm -f "$admin_dir/admin-running.json"
  flock -u 9
  # Notification bookkeeping is deliberately outside the sync lock. It must
  # never fail an otherwise completed cycle or alter compatibility approval.
  if cycle_event; then
    admin_record || echo "Bridge: history unavailable (sync unaffected)" >&2
    log_cycle || echo "Bridge: cycle log unavailable" >&2
    notification_cycle gotify || echo "Bridge Gotify: notification failed (sync unaffected)" >&2
    notification_cycle ntfy || echo "Bridge ntfy: notification failed (sync unaffected)" >&2
  else echo "Bridge: structured cycle report unavailable (sync unaffected)" >&2; fi
  admin_wait "$interval"
done
