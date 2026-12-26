#!/bin/sh
# Sourced by the entrypoint and independently by the read-only healthcheck.
# Only the entrypoint calls the gate and writes approval metadata.
compat_mode=${OT_COMPATIBILITY_MODE:-auto}
compat_recheck=${OT_COMPATIBILITY_RECHECK_SECONDS:-3600}
compat_file=/data/bridge/compatibility.json
compat_key=
compat_version=
compat_sha=
compat_state=blocked
compat_detail=
compat_fail() { compat_detail=$1; compat_state=blocked; return 1; }

compat_identity() {
  compat_key=; compat_version=; compat_sha=
  case "$compat_mode" in auto|strict|warn) ;; *) compat_fail "Invalid BRIDGE_COMPATIBILITY_MODE"; return 1;; esac
  case "$compat_recheck" in ''|0*|*[!0-9]*) compat_fail "Invalid BRIDGE_COMPATIBILITY_RECHECK_SECONDS"; return 1;; esac
  [ "${#compat_recheck}" -le 8 ] && [ "$compat_recheck" -ge 60 ] || { compat_fail "Compatibility recheck interval must be at least 60 seconds"; return 1; }
  [ -n "${OPENTODO_URL:-}" ] && [ -n "${OPENTODO_TOKEN:-}" ] || { compat_fail "OpenTodo URL/token missing"; return 1; }
  cli=$(command -v ot) || { compat_fail "ot CLI missing"; return 1; }
  hash=$(sha256sum "$cli") || { compat_fail "Cannot fingerprint ot CLI"; return 1; }
  compat_sha=${hash%% *}
  api=$(curl -fsS --max-time 8 -H "Authorization: Bearer $OPENTODO_TOKEN" "${OPENTODO_URL%/}/api/v1/health" 2>/dev/null) || { compat_fail "OpenTodo authenticated health unavailable"; return 1; }
  compat_version=$(printf '%s' "$api" | jq -er 'select(.status=="ok") | .version | strings | select(test("^v?[0-9][0-9A-Za-z.+_-]{0,100}$"))' 2>/dev/null) || { compat_fail "OpenTodo authenticated version unavailable"; return 1; }
  compat_version=${compat_version#v}
  if [ -n "${OPENTODO_EXPECTED_VERSION:-}" ] && [ "$compat_version" != "${OPENTODO_EXPECTED_VERSION#v}" ]; then
    compat_fail "OpenTodo incompatible with explicitly configured expected version"; return 1
  fi
  # Scope approval to credentials, endpoint, exact CLI, version, check revision
  # and policy. Do not retain tokens, URLs or the raw reply in the approval.
  hash=$(printf '%s\0' 'bridge-contract-v1' "$compat_mode" "$OPENTODO_URL" "$OPENTODO_TOKEN" "${OPENTODO_PROFILE:-}" "$compat_sha" "$compat_version" | sha256sum)
  compat_key=${hash%% *}
}

compat_strict() {
  [ "$compat_mode" != strict ] || {
    built_sha=$(cat /usr/local/share/tasknotes-bridge/ot.sha256 2>/dev/null) || built_sha=
    built_version=$(cat /usr/local/share/tasknotes-bridge/upstream-version 2>/dev/null) || built_version=
    expected=${OPENTODO_EXPECTED_VERSION:-$built_version}
    if [ "$compat_sha" != "$built_sha" ] || [ "$compat_version" != "${expected#v}" ]; then
      compat_fail "Strict mode: CLI fingerprint or server version is not approved by this image/pin"; return 1
    fi
  }
}

compat_rejected() {
  compat_detail=$1
  if [ "$compat_mode" = warn ]; then
    compat_state=warning
    echo "Bridge compatibility WARNING: $compat_detail; continuing by explicit warn policy" >&2
    return 0
  fi
  compat_state=blocked
  return 1
}

compat_gate() {
  compat_state=blocked; compat_detail=
  compat_identity || return 1
  compat_strict || return 1
  if jq -e --arg key "$compat_key" --argjson now "$(date +%s)" --argjson max "$compat_recheck" '
    .key == $key and .status == "approved" and (.checked_at|type)=="number" and
    .checked_at <= $now and ($now - .checked_at) < $max
  ' "$compat_file" >/dev/null 2>&1; then
    compat_state=approved
    compat_detail="cached"
    return 0
  fi
  echo "Bridge compatibility: checking ot SHA-256 ${compat_sha} against OpenTodo ${compat_version} ($compat_mode)" >&2
  # Check only the CLI surface actually used by the bridge. Additive changes
  # to commands outside this surface are not reasons to halt synchronization.
  if ! schema=$(timeout 15 ot schema 2>/dev/null) ||
     ! printf '%s' "$schema" | jq -e '
       .output_version == 1 and
       ([.commands[] | select(.name=="vault webdav" and .writes==true and .dry_run==true and
         .output_schema["$ref"]=="#/schemas/vault_report" and
         any(.flags[]; .name=="compatibility-check" and .type=="bool") and
         any(.flags[]; .name=="data-dir" and .type=="string") and
         any(.flags[]; .name=="max-deletes" and .type=="int"))] | length == 1) and
       any(.global_flags[]; .name=="json" and .type=="bool") and
       any(.global_flags[]; .name=="dry-run" and .type=="bool") and
       (.schemas.vault_report.properties | [.tasks.type,.written.type,.created.type,.updated.type,.trashed.type,.conflicts.type,.cursor.type] | all(.=="integer")) and
       .schemas.vault_report.properties.warnings.type=="array" and
       .schemas.vault_report.properties.compatibility.type=="integer" and
       any(.exit_codes[]; .name=="ok" and .code==0)
     ' >/dev/null 2>&1; then
    compat_rejected "ot CLI command/JSON schema incompatible"; return $?
  fi
  # A separate CLI path runs authentication, an OpenAPI read and an empty-op exchange only.
  # Never log its raw stdout/stderr (the latter may hold account details).
  if ! result=$(timeout 90 ot --json vault webdav --compatibility-check 2>/dev/null) ||
     ! printf '%s' "$result" | jq -e '.compatibility==1 and .written==0 and .created==0 and .updated==0 and .trashed==0 and .conflicts==0' >/dev/null 2>&1; then
    detail=$(printf '%s' "${result:-}" | jq -r '.error.message // empty' 2>/dev/null || true)
    # Print only our locally generated, fixed error strings. Never echo an
    # arbitrary server response or an account/task identifier.
    case "$detail" in
      "incompatible OpenTodo API schema: sync request"|"incompatible OpenTodo API schema: sync response"|"incompatible OpenTodo API schema: op value"|"incompatible OpenTodo API schema: document unavailable"|"incompatible OpenTodo API schema: invalid document") ;;
      *) detail="OpenTodo API compatibility probe failed (account/scope, encryption, schema or sync reply)";;
    esac
    compat_rejected "$detail"; return $?
  fi
  checked_key=$compat_key
  compat_identity || return 1
  [ "$compat_key" = "$checked_key" ] || { compat_fail "Server or CLI changed during compatibility check; retrying"; return 1; }
  # Atomic, independent of production state and pending journal.
  tmp=$(mktemp /data/bridge/.compatibility.XXXXXX) || { compat_fail "Cannot save compatibility approval"; return 1; }
  if ! jq -n --arg key "$compat_key" --arg server "$compat_version" --arg cli "$compat_sha" --argjson time "$(date +%s)" \
    '{key:$key,status:"approved",server_version:$server,cli_sha256:$cli,checked_at:$time}' > "$tmp" ||
    ! mv -f "$tmp" "$compat_file"; then
    rm -f "$tmp"
    compat_fail "Cannot save compatibility approval"; return 1
  fi
  compat_state=approved; compat_detail="probe passed"
  echo "Bridge compatibility: OpenTodo $compat_version approved" >&2
}
