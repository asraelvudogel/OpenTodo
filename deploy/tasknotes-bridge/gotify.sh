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
