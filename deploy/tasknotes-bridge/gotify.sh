#!/bin/sh
# Sourced by the sync loop only; notification state is separate from task state.
# No raw CLI output, task contents, URLs or secrets ever enter push messages.
gotify_send() {
  gt_title=$1 gt_message=$2 gt_priority=$3
  gt_token=${GOTIFY_TOKEN:-}
  if [ -n "${GOTIFY_TOKEN_FILE:-}" ]; then
    gt_token=$(cat "$GOTIFY_TOKEN_FILE" 2>/dev/null) || return 1
  fi
  # The configured endpoint is operator-controlled, never derived from tasks.
  case "${GOTIFY_URL:-}" in http://*|https://*) ;; *) return 1;; esac
  case "$GOTIFY_URL" in *\?*|*\#*|*@*|*[[:space:]]*) return 1;; esac
  [ -n "$gt_token" ] || return 1
  case "$gt_token" in *[!A-Za-z0-9._~-]*) return 1;; esac
  gt_payload=$(jq -nc --arg title "$gt_title" --arg message "$gt_message" --argjson priority "$gt_priority" '{title:$title,message:$message,priority:$priority}') || return 1
  # Pass the header on stdin, not via argv/query string. No redirects, no
  # server response body, no retries inside curl (ambiguous POST delivery).
  gt_code=$(printf 'X-Gotify-Key: %s\n' "$gt_token" | curl --proto =http,https --silent --max-time 8 --connect-timeout 4 --max-redirs 0 -o /dev/null -w '%{http_code}' -H @- -H 'Content-Type: application/json' --data-binary "$gt_payload" "${GOTIFY_URL%/}/message" 2>/dev/null) || return 1
  case "$gt_code" in 2[0-9][0-9]) return 0;; *) return 1;; esac
}
gotify_update() {
  [ -n "${GOTIFY_URL:-}" ] || return 0
  gt_threshold=${GOTIFY_ERROR_AFTER:-3}
  gt_cooldown=${GOTIFY_REMINDER_SECONDS:-3600}
  case "$gt_threshold" in ''|0*|*[!0-9]*) return 1;; esac
  case "$gt_cooldown" in ''|*[!0-9]*) return 1;; esac
  [ "${#gt_threshold}" -le 6 ] && [ "${#gt_cooldown}" -le 8 ] || return 1
  gt_path=/data/bridge/gotify.json
  gt_now=$(date +%s)
  gt_active= gt_last=0 gt_retry=0 gt_target=
  # Bind delivery history to the endpoint and configured credential (without
  # storing the secret); changing targets starts a fresh incident history.
  gt_credential=${GOTIFY_TOKEN:-}
  if [ -n "${GOTIFY_TOKEN_FILE:-}" ]; then
    gt_credential=$(cat "$GOTIFY_TOKEN_FILE" 2>/dev/null) || gt_credential=
  fi
  gt_hash=$(printf '%s\0' "$GOTIFY_URL" "$gt_credential" | sha256sum) || return 1
  gt_target=${gt_hash%% *}
  if [ -r "$gt_path" ] && jq -e --arg target "$gt_target" '.target==$target and (.active|type=="string") and ([.last,.retry]|all(type=="number" and .>=0 and floor==.))' "$gt_path" >/dev/null 2>&1; then
    gt_active=$(jq -r '.active' "$gt_path") || return 1
    gt_last=$(jq -r '.last' "$gt_path") || return 1
    gt_retry=$(jq -r '.retry' "$gt_path") || return 1
  fi
  gt_sent=false
  gt_incident=$reason
  if [ "$reason" = ok ] && [ "$compat_state" = warning ]; then gt_incident=compatibility-warning; fi
  gt_severity=ERROR
  case "$gt_incident" in degraded|conflict|compatibility-warning) gt_severity=WARNING;; ok) gt_severity=ERROR;; esac
  enabled_level "$gt_severity" "$GOTIFY_LOG_LEVEL" || return 0
  # A single transient network failure need not wake the operator. Once an
  # incident has been reported, only an actually healthy cycle clears it.
  if [ "$gt_incident" = temporary-failure ] && [ "$failures" -lt "$gt_threshold" ]; then return 0; fi
  if [ "$gt_incident" = ok ] && [ -z "$gt_active" ]; then return 0; fi
  if [ "$gt_incident" = "$gt_active" ]; then
    [ "$gt_cooldown" -gt 0 ] && [ "$((gt_now-gt_last))" -ge "$gt_cooldown" ] || return 0
  fi
  [ "$gt_now" -ge "$gt_retry" ] || return 0
  gt_priority=8
  case "$gt_incident" in
    ok) gt_title="TaskNotes Bridge: recovered"; gt_message="Synchronization is healthy again (mode: $mode). Previous incident: $gt_active."; gt_priority=3;;
    degraded) gt_title="TaskNotes Bridge: partial sync"; gt_message="$quarantined tracked TaskNote(s) held safely because their identity is invalid. Other tasks continue to sync. See bridge logs."; gt_priority=6;;
    file-locked) gt_title="TaskNotes Bridge: WebDAV file locked"; gt_message="Pending journal retained; $locked locked, $pending pending mutation(s). Automatic retry is scheduled.";;
    *) gt_title="TaskNotes Bridge: $gt_incident"; gt_message="Bridge incident: $gt_incident (mode: $mode, consecutive failures: $failures, conflicts: $conflicts). See bridge logs and health.json.";;
  esac
  gt_sent=true
  if [ "$report_ok" = true ] && [ "$gt_incident" != ok ] && truthy "${GOTIFY_INCLUDE_TASK_TITLES:-false}"; then
    gt_message="$gt_message
$(event_message true false false)"
  fi
  if gotify_send "$gt_title" "$gt_message" "$gt_priority"; then
    if [ "$gt_incident" = ok ]; then gt_active=; else gt_active=$gt_incident; fi
    gt_last=$gt_now; gt_retry=0
    echo "Bridge Gotify: notification delivered ($gt_incident)" >&2
  else
    gt_retry=$((gt_now+60))
    echo "Bridge Gotify: delivery failed; will retry (sync unaffected)" >&2
  fi
  gt_tmp=$(mktemp /data/bridge/.gotify.XXXXXX) || return 1
  if ! jq -n --arg active "$gt_active" --arg target "$gt_target" --argjson last "$gt_last" --argjson retry "$gt_retry" '{active:$active,target:$target,last:$last,retry:$retry}' > "$gt_tmp" || ! mv -f "$gt_tmp" "$gt_path"; then
    rm -f "$gt_tmp"; return 1
  fi
}
