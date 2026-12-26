#!/bin/sh
# The API only writes validated settings and request files. This loop is the
# sole consumer; the original flock still protects every CLI invocation.
admin_dir=/data/bridge
admin_setting_names='SYNC_INTERVAL_SECONDS TASKNOTES_DRY_RUN TASKNOTES_MAX_DELETES ARCHIVE_WARN_COUNT ARCHIVE_WARN_PERCENT ARCHIVE_MAX_COUNT ARCHIVE_MAX_PERCENT LOG_LEVEL LOG_INCLUDE_TASK_TITLES LOG_INCLUDE_FIELD_CHANGES GOTIFY_LOG_LEVEL GOTIFY_NOTIFY_UNCHANGED GOTIFY_INCLUDE_TASK_TITLES GOTIFY_INCLUDE_FIELD_CHANGES GOTIFY_ERROR_AFTER GOTIFY_REMINDER_SECONDS NTFY_LOG_LEVEL NTFY_NOTIFY_UNCHANGED NTFY_INCLUDE_TASK_TITLES NTFY_INCLUDE_FIELD_CHANGES NTFY_ERROR_AFTER NTFY_REMINDER_SECONDS HISTORY_RETENTION_DAYS HISTORY_INCLUDE_TASK_TITLES HISTORY_INCLUDE_FIELD_CHANGES'
admin_init() {
  # Only these non-secret values are copied. ENV retains precedence.
  admin_fixed=$(jq -nc --arg keys "$admin_setting_names" 'env|with_entries(select(.value!="" and (.key as $k|($keys|split(" ")|index($k))!=null)))') || return 1
  rm -f "$admin_dir/admin-running.json"
  admin_pid=
  if truthy "${BRIDGE_WEB_ENABLED:-false}"; then
    bridge-admin &
    admin_pid=$!
  fi
}
admin_stop() { if [ -n "${admin_pid:-}" ]; then kill "$admin_pid" 2>/dev/null || true; fi; rm -f "$admin_dir/admin-running.json"; }
admin_default() {
  case "$1" in
    SYNC_INTERVAL_SECONDS|HISTORY_RETENTION_DAYS) echo 30;;
    TASKNOTES_DRY_RUN) echo true;;
    TASKNOTES_MAX_DELETES) echo 0;;
    ARCHIVE_WARN_COUNT) echo 10;;
    ARCHIVE_WARN_PERCENT) echo 20;;
    ARCHIVE_MAX_COUNT) echo 100;;
    ARCHIVE_MAX_PERCENT) echo 80;;
    LOG_LEVEL) echo INFO;;
    GOTIFY_LOG_LEVEL|NTFY_LOG_LEVEL) echo WARNING;;
    GOTIFY_ERROR_AFTER|NTFY_ERROR_AFTER) echo 3;;
    GOTIFY_REMINDER_SECONDS|NTFY_REMINDER_SECONDS) echo 3600;;
    *) echo false;;
  esac
}
admin_read_settings() {
  admin_saved='{}'
  if [ -e "$admin_dir/admin-settings.json" ]; then
    admin_saved=$(jq -ce 'select(type=="object" and all(.[];type=="string"))' "$admin_dir/admin-settings.json") || return 1
  fi
  # Read all effective values in one jq invocation; values are never executed.
  admin_values=$(jq -nr --arg keys "$admin_setting_names" --argjson fixed "$admin_fixed" --argjson saved "$admin_saved" '$keys|split(" ")[] as $k | [$k,($fixed[$k]//$saved[$k]//"")] | @tsv') || return 1
  # TAB preserves empty last values; validate all before exporting each.
  while IFS="$(printf '\t')" read -r name value; do
    [ -n "$value" ] || value=$(admin_default "$name")
    case "$name" in
      LOG_LEVEL|GOTIFY_LOG_LEVEL|NTFY_LOG_LEVEL) value=$(printf %s "$value"|tr '[:lower:]' '[:upper:]'); level_number "$value" >/dev/null || return 1;;
      *INCLUDE*|GOTIFY_NOTIFY_UNCHANGED|NTFY_NOTIFY_UNCHANGED|TASKNOTES_DRY_RUN)
        case "$(printf %s "$value"|tr '[:upper:]' '[:lower:]')" in true|yes|1|on) value=true;; false|no|0|off) value=false;; *) return 1;; esac;;
      *)
        case "$value" in ''|*[!0-9]*) return 1;; esac
        [ "${#value}" -le 8 ] || return 1
        # Reject leading zero to avoid jq / shell arithmetic ambiguity.
        case "$value" in 0[0-9]*) return 1;; esac
        case "$name" in
          SYNC_INTERVAL_SECONDS) [ "$value" -ge 5 ] && [ "$value" -le 86400 ] || return 1;;
          HISTORY_RETENTION_DAYS) [ "$value" -ge 1 ] && [ "$value" -le 365 ] || return 1;;
          ARCHIVE_*_PERCENT) [ "$value" -le 100 ] || return 1;;
          GOTIFY_ERROR_AFTER|NTFY_ERROR_AFTER) [ "$value" -ge 1 ] && [ "$value" -le 999999 ] || return 1;;
          GOTIFY_REMINDER_SECONDS|NTFY_REMINDER_SECONDS) [ "$value" -le 8640000 ] || return 1;;
          *) [ "$value" -le 20000 ] || return 1;;
        esac;;
    esac
    export "$name=$value"
  done <<VALUES
$admin_values
VALUES
  interval=$SYNC_INTERVAL_SECONDS
  observability_config
}
admin_wait() {
  # A manual request is consumed within a second (even when paused).
  admin_deadline=$(($(date +%s)+$1))
  while [ "$(date +%s)" -lt "$admin_deadline" ]; do
    [ ! -e "$admin_dir/admin-request.json" ] || break
    sleep 1 & wait $!
  done
}
admin_take_request() {
  admin_action=
  if [ -e "$admin_dir/admin-request.json" ]; then
    admin_action=$(jq -er '.action | select(.=="sync" or .=="dry-run" or .=="test")' "$admin_dir/admin-request.json" 2>/dev/null) || admin_action=
    rm -f "$admin_dir/admin-request.json"
  fi
}
admin_running() {
  jq -nc --arg action "$1" --argjson started "$(date +%s)" '{action:$action,started:$started}' > "$admin_dir/admin-running.tmp" &&
  mv -f "$admin_dir/admin-running.tmp" "$admin_dir/admin-running.json"
}
admin_test() {
  # No mutation or compatibility approval is recorded here.
  ot_result=failed dav_result=failed gotify_result=disabled ntfy_result=disabled
  if compat_identity && compat_strict && result=$(timeout 90 ot --json vault webdav --compatibility-check 2>/dev/null) &&
    printf %s "$result" | jq -e '.compatibility==1 and .created==0 and .updated==0 and .trashed==0' >/dev/null; then ot_result=ok; fi
  pass="${WEBDAV_PASSWORD:-}"
  if [ -n "${WEBDAV_PASSWORD_FILE:-}" ]; then pass=$(cat "$WEBDAV_PASSWORD_FILE" 2>/dev/null) || pass=; fi
  # Read-only PROPFIND to the configured collection. Never print URL/response.
  code=$(curl --proto =https --silent --max-time 8 -o /dev/null -w '%{http_code}' --user "${WEBDAV_USERNAME:-}:$pass" -X PROPFIND -H 'Depth: 0' -H 'Content-Type: application/xml' --data '<d:propfind xmlns:d="DAV:"><d:prop><d:resourcetype/></d:prop></d:propfind>' "${WEBDAV_TASKS_URL:-}" 2>/dev/null) || code=
  [ "$code" != 207 ] || dav_result=ok
  if [ -n "${GOTIFY_URL:-}" ]; then
    gotify_result=failed
    if gotify_send "TaskNotes Bridge: test" "Connection test requested in the administration interface." 0; then gotify_result=ok; fi
  fi
  if [ -n "${NTFY_URL:-}" ]; then
    ntfy_result=failed
    if ntfy_send "TaskNotes Bridge: test" "Connection test requested in the administration interface." 0; then ntfy_result=ok; fi
  fi
  jq -nc --argjson time "$(date +%s)" --arg opentodo "$ot_result" --arg webdav "$dav_result" --arg gotify "$gotify_result" --arg ntfy "$ntfy_result" '{time:$time,opentodo:$opentodo,webdav:$webdav,gotify:$gotify,ntfy:$ntfy}' > "$admin_dir/admin-test.tmp" &&
    mv -f "$admin_dir/admin-test.tmp" "$admin_dir/admin-test.json"
}
admin_record() {
  mkdir -p "$admin_dir/history" || return 1
  # Bound retained changes per event; titles and field names require separate
  # opt-in. Preserve all archival titles under the default cap.
  level=$(event_level) || return 1
  jq -c --arg titles "$HISTORY_INCLUDE_TASK_TITLES" --arg fields "$HISTORY_INCLUDE_FIELD_CHANGES" --arg level "$level" '
    .level=$level | .change_count=(.changes|length) |
    .changes=([.changes[]|select(.kind=="archived" or .kind=="removed")]+[.changes[]|select(.kind!="archived" and .kind!="removed")])[:250] |
    .changes |= map(if $titles=="true" then . else del(.title) end | if $fields=="true" then . else del(.fields,.details) end)' "$event" > "$admin_dir/last-cycle.tmp" || return 1
  mv -f "$admin_dir/last-cycle.tmp" "$admin_dir/last-cycle.json" || return 1
  day=$(date -u +%F)
  history="$admin_dir/history/$day.jsonl"
  # Per-day size cap protects unattended containers from unbounded trace data.
  bytes=0; if [ -f "$history" ]; then bytes=$(wc -c < "$history") || return 1; fi
  size=$(wc -c < "$admin_dir/last-cycle.json") || return 1
  if [ "$size" -le 524288 ] && [ "$((bytes+size))" -le 16777216 ]; then cat "$admin_dir/last-cycle.json" >> "$history" || return 1; fi
  # Prune only our own date-named files; never touch sync state.
  find "$admin_dir/history" -maxdepth 1 -type f -name '????-??-??.jsonl' -mtime "+$((HISTORY_RETENTION_DAYS-1))" -delete
}
