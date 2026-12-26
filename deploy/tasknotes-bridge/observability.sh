#!/bin/sh
# Only a small structured report crosses the log/notification boundary.
level_number() {
  case "$1" in ERROR) echo 0;; WARNING) echo 1;; INFO) echo 2;; DEBUG) echo 3;; TRACE) echo 4;; *) return 1;; esac
}
enabled_level() { [ "$(level_number "$1")" -le "$(level_number "$2")" ]; }
truthy() { case "$1" in true|TRUE|1|yes|YES|on|ON) return 0;; *) return 1;; esac; }
observability_config() {
  LOG_LEVEL=$(printf %s "${LOG_LEVEL:-INFO}" | tr '[:lower:]' '[:upper:]')
  GOTIFY_LOG_LEVEL=$(printf %s "${GOTIFY_LOG_LEVEL:-WARNING}" | tr '[:lower:]' '[:upper:]')
  level_number "$LOG_LEVEL" >/dev/null && level_number "$GOTIFY_LOG_LEVEL" >/dev/null
}
# The event includes no raw CLI stderr, warnings, IDs, files, op payloads,
# credentials or arbitrary text. Titles and field names are held only in the
# private event tempfile; further sinks must opt in.
cycle_event() {
  if [ "$report_ok" = true ]; then
    jq -c --arg reason "$reason" --arg mode "$mode" --arg compatibility "$compat_state" --argjson start "$started" --argjson end "$(date +%s)" --argjson locked "$locked" --argjson pending "$pending" --argjson retry "$next_retry" '
    {started:$start,finished:$end,duration_seconds:($end-$start),reason:$reason,mode:$mode,compatibility:$compatibility,success:true,
     tasks:(.bridge.active // .tasks),tracked:.tasks,created:.created,updated:.updated,trashed:.trashed,written:.written,conflicts:.conflicts,warnings:(.warnings|length),quarantined:(.quarantined//0),cursor:.cursor,
     archived:(.bridge.archived//0),removed:(.bridge.removed//0),archive_warning:(.bridge.archive_warning//false),
     locked:$locked,pending:$pending,next_retry_at:$retry,
     changes:[(.bridge.changes//[])[] | select(type=="object") | {kind:(.kind//""),direction:(.direction//""),title:((.title//"")|tostring|.[0:300]),fields:[(.fields//[])[]|tostring|.[0:100]],details:[(.details//[])[]|{field:(.field|tostring|.[0:100]),before:(.before|tostring|.[0:100]),after:(.after|tostring|.[0:100])}]}]}' "$out" > "$event"
  else
    jq -nc --arg reason "$reason" --arg mode "$mode" --arg compatibility "$compat_state" --argjson start "$started" --argjson end "$(date +%s)" --argjson failures "$failures" --argjson locked "$locked" --argjson pending "$pending" --argjson retry "$next_retry" '
    {started:$start,finished:$end,duration_seconds:($end-$start),reason:$reason,mode:$mode,compatibility:$compatibility,success:false,failures:$failures,locked:$locked,pending:$pending,next_retry_at:$retry,changes:[]}' > "$event"
  fi
}
event_level() {
  jq -r 'if .success==false then "ERROR" elif .reason!="ok" or .compatibility=="warning" or .warnings>0 or .archive_warning then "WARNING" elif ([.created,.updated,.trashed,.written,.archived,.removed,(.changes|length)]|any(.>0)) then "INFO" else "DEBUG" end' "$event"
}
event_message() {
  # $1 include titles, $2 include changed field names, $3 trace
  jq -r --arg titles "$1" --arg fields "$2" --arg trace "$3" '
  (if .success then "Tasks: \(.tasks) active; \(.created) created, \(.updated) updated, \(.archived) archived, \(.removed) unverified/destructive removals, \(.written) file writes; \(.conflicts) conflicts, \(.warnings) warnings, \(.quarantined) quarantined."
   else "Sync failed: \(.reason); \(.failures) consecutive failure(s)." end)
  + "\nMode: \(.mode) | Status: \(.reason) | Duration: \(.duration_seconds)s"
  + (if .archive_warning then "\nArchive warning: configured count or percentage reached." else "" end)
  + (if $trace=="true" then "\nCursor: \(.cursor // "n/a") | Compatibility: \(.compatibility) | Pending: \(.pending) | Locked: \(.locked) | Next retry: \(.next_retry_at)" else "" end)
  + (if $titles=="true" or $fields=="true" then
     (([.changes[] | select(.kind=="archived" or .kind=="removed")]+[.changes[]|select(.kind!="archived" and .kind!="removed")]) as $changes |
      ([ $changes[:120][] | "\n• \(.kind) (\(.direction))" + (if $titles=="true" and .title!="" then ": "+.title else "" end) + (if $fields=="true" and (.fields|length)>0 then " ["+(.fields|join(", "))+"]" + ([.details[]? | "\n  "+.field+": "+.before+" → "+.after]|join("")) else "" end)]|join("")) +
      (if ($changes|length)>120 then "\n… \(($changes|length)-120) further changes (see local history)." else "" end))
    else "" end)' "$event"
}
log_cycle() {
  severity=$(event_level) || return 1
  enabled_level "$severity" "$LOG_LEVEL" || return 0
  lt=false lf=false trace=false
  if enabled_level DEBUG "$LOG_LEVEL"; then
    truthy "${LOG_INCLUDE_TASK_TITLES:-false}" && lt=true
    truthy "${LOG_INCLUDE_FIELD_CHANGES:-false}" && lf=true
  fi
  [ "$LOG_LEVEL" != TRACE ] || trace=true
  # The existing error summaries remain deduplicated; DEBUG/TRACE still
  # reports every attempted cycle and any change.
  if [ "$severity" = ERROR ] && ! enabled_level DEBUG "$LOG_LEVEL"; then return 0; fi
  printf '%s: %s\n' "$severity" "$(event_message "$lt" "$lf" "$trace")"
}
gotify_cycle_summary() {
  [ -n "${GOTIFY_URL:-}" ] && [ "${gt_sent:-false}" = false ] || return 0
  severity=$(event_level) || return 1
  # Critical incident/recovery notifications remain under persistent dedup.
  if [ "$reason" != ok ] || [ "$compat_state" = warning ]; then
    # DEBUG/TRACE explicitly opted into every cycle can see deduplicated
    # incidents as quiet summaries; normal notification levels stay quiet.
    if ! enabled_level DEBUG "$GOTIFY_LOG_LEVEL" || ! truthy "${GOTIFY_NOTIFY_UNCHANGED:-false}"; then return 0; fi
    severity=DEBUG
  fi
  enabled_level "$severity" "$GOTIFY_LOG_LEVEL" || return 0
  if [ "$severity" = DEBUG ]; then truthy "${GOTIFY_NOTIFY_UNCHANGED:-false}" || return 0; fi
  gt_titles=false gt_fields=false gt_trace=false
  truthy "${GOTIFY_INCLUDE_TASK_TITLES:-false}" && gt_titles=true
  if enabled_level DEBUG "$GOTIFY_LOG_LEVEL" && truthy "${GOTIFY_INCLUDE_FIELD_CHANGES:-false}"; then gt_fields=true; fi
  [ "$GOTIFY_LOG_LEVEL" != TRACE ] || gt_trace=true
  gt_pr=2
  case "$severity" in WARNING) gt_pr=5;; DEBUG|TRACE) gt_pr=0;; esac
  gotify_send "TaskNotes Bridge: $severity ($mode)" "$(event_message "$gt_titles" "$gt_fields" "$gt_trace")" "$gt_pr" || return 1
}
