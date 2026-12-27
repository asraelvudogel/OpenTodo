#!/bin/sh
set -eu
here=$(CDPATH= cd -- "$(dirname "$0")" && pwd)
. "$here/observability.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
out="$tmp/report" event="$tmp/event"
report_ok=true reason=ok mode=sync compat_state=approved started="$(date +%s)" locked=0 pending=0 next_retry=0
cat > "$out" <<'JSON'
{"tasks":2,"created":0,"updated":0,"trashed":0,"written":1,"conflicts":0,"warnings":[],"cursor":1,"bridge":{"changes":[{"kind":"created","direction":"OpenTodo → TaskNotes","title":"Incoming task"},{"kind":"deleted","direction":"TaskNotes → OpenTodo","title":"Deleted task"},{"kind":"updated","direction":"TaskNotes → OpenTodo","title":"Updated task","fields":["priority"],"details":[{"field":"priority","before":"1","after":"2"}]}]}}
JSON
cycle_event
jq -e '.directions.opentodo_to_tasknotes.created==1 and .directions.tasknotes_to_opentodo.created==0 and .directions.tasknotes_to_opentodo.updated==1 and .directions.tasknotes_to_opentodo.deleted==1' "$event" >/dev/null
[ "$(event_level)" = INFO ]
event_message false false false true > "$tmp/message"
grep -q 'Deleted task' "$tmp/message"
! grep -q 'Incoming task\|Updated task' "$tmp/message"
event_message true true false > "$tmp/message"
grep -q 'Incoming task' "$tmp/message"
grep -q 'priority: 1 → 2' "$tmp/message"
echo "Directional reporting and permanent deletion notifications passed"
