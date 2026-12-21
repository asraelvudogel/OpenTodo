# OpenTodo TaskNotes Bridge — v0.1.2 (experimental)

AGPL-3.0; based on OpenTodo upstream. The server and mobile app remain unchanged.
This is a pre-release: use a disposable Vault and test account first.

## Setup

1. From the fork: `cd deploy/tasknotes-bridge; cp .env.example .env; chmod 600 .env`.
   Set the public HTTPS address and random setup token. If Zoraxy runs elsewhere,
   set OPENTODO_BIND to the Docker host's LAN IP and firewall the port so only
   Zoraxy can connect. Forward the URL to OPENTODO_PORT (default 8080; e.g. 8082) with HTTPS and WebSocket support.
2. Run `docker compose up -d opentodo`. Create the first account, then make a **full**
   API token in OpenTodo Settings. Connect the Android app to the same HTTPS URL.
   Set OPENTODO_TOKEN in .env. Do not share the token.
3. In Nextcloud make an app password and create/choose a dedicated TaskNotes folder.
   Enter its WebDAV URL, credentials and settings JSON URL in .env. Use HTTPS
   with a trusted certificate. Exact existing file names are preserved. Omit
   the settings URL only if you deliberately want upstream TaskNotes defaults.
4. Back up Nextcloud and OpenTodo. Start with a new OpenTodo account or manually
   link entries via opentodo-id; existing unrelated tasks with identical titles
   are **not** automatically paired (title matching could merge distinct tasks).
5. Preview: `docker compose --profile bridge run --rm tasknotes-bridge --dry-run`.
   This reads both sides and may print sensitive task content to your terminal,
   but does not publish writes or change persistent sync state.
6. Review the plan. Set TASKNOTES_DRY_RUN=false. Set TASKNOTES_MAX_DELETES=1 or
   another reviewed maximum if deletions should propagate. Zero blocks deletions.
   Run `docker compose --profile bridge up -d --build`.
   Logs: `docker compose logs -f tasknotes-bridge`.
   Do not run two independent bridge instances on the same folder/account.
7. Calendar: in OpenTodo enable Settings → Integrations → Calendars → Sync.
   Connect Nextcloud via CalDAV using an app password, select a dedicated
   calendar and optionally include tasks without a time. If the server can only
   reach Nextcloud over a private address, the owner must explicitly permit
   private network targets (see upstream docs/calendar-sync.md).

## Semantics

TaskNotes scheduled maps to OpenTodo's calendar/do-on date; TaskNotes due maps to
the deadline, which by itself does not necessarily create a calendar event.
Removing a calendar event **undates** the task in native OpenTodo calendar
sync, rather than deleting the task. This integration is not modified here.

## Property mapping (0.1.2)

The implementation is based on the TaskNotes [model](https://tasknotes.dev/developers/specification/02-model-and-mapping/),
[task management](https://tasknotes.dev/obsidian/features/task-management/) and
[reminder schema](https://tasknotes.dev/obsidian/features/reminders/); native OpenTodo
fields are verified against `internal/sync/ops.go`, the CLI and client code.
The table distinguishes native, translated, and preserved-only fields.

| TaskNotes role | OpenTodo / bridge direction | Limits |
| --- | --- | --- |
| title | Native task title, both | Filename fallback; existing paths are retained, no automatic file rename |
| Markdown body | Native description, both | Simple wiki links converted as described below; inline/fenced code and embeds retained |
| status | Native completion + `status/<value>` label, both | Default open and first completed status use native completion alone; compatible custom label wins; conflicting/unknown labels retain note status and warn |
| priority | Native 1–4, both | Upstream weight mapping is many-to-one when config has extra levels; unchanged original priority stays in YAML |
| scheduled | Native due (calendar/do-on), both | Date or floating minute precision; input timezone/sub-minute precision preserved-only rather than silently discarded |
| due | Native deadline, both | Date precision; deadline time cannot drive native calendar |
| tags | Native labels, both | Ordinary reserved-prefix tags escaped as `tag/<original>`; labels are case-insensitive slugs |
| contexts | `context/<name>` labels, both | Spaces/Unicode encoded in names, existing spelling retained; do not use reserved prefixes for unrelated OpenTodo labels |
| projects | First non-task reference is a native project, both | Creates missing project by reference target (including path); distinct names preferred; preexisting 0.1.1 basename bindings are retained. Secondary references become `project/<encoded-target>` labels; original links retained when matching. Never creates/renames/deletes arbitrary project notes outside Tasks. Native project rename is not a Vault-wide file rename |
| subtasks | Task reference in projects → native parent_id, both | Exactly one unambiguous in-folder parent; children inherit its project; cross-project or multiple parents aren't reduced |
| blockedBy | Native blocked_by, both | Only unambiguous finish-to-start records without nonzero gap; other relation types, unknown records and missing targets preserved |
| blocking | Derived inverse from native blockers | Not independently imported; TaskNotes API derives it too. Complex/unresolved existing inverses preserved |
| reminders | Native reminder, both | Absolute (RFC3339 or local seconds) and minute-precision relative to scheduled, ±365 days. Deadline-relative, repeating/urgent/location and unknown shapes preserved on their original side; description retained in YAML (no native message field) |
| timeEstimate | Native estimate_minutes, both | 1–10080 minutes |
| timeEntries | Native time_entry, both | Identity by start timestamp, author rules apply; malformed/duplicate/reversed intervals preserved, unknown flat keys kept on edits |
| recurrence | Native recurrence, both | Only exact upstream RRULE conversions; complex DTSTART, non-Monday week start, timed UNTIL, hourly and other unsupported rules stay untouched |
| recurrence_anchor | Native scheduled vs after completion | Exact upstream conversions only |
| complete_instances | Native completed occurrence records | Existing upstream rules: current occurrence on import; append completed dates on export |
| skipped_instances and materialized occurrences | Preserved-only / upstream limits | No full historical exception/materialization reconciliation |
| dateCreated | Native created_at on creation; exported for new notes | Existing dateCreated not rewritten; RFC3339 input |
| completedDate | Native completed_at, both | Date precision using existing upstream convention |
| dateModified | Updated on mapped note writes | Not a server timestamp mirror |
| archive tag | Existing TaskNotes archive handling | Archived notes stop syncing; not equivalent to deleting tasks |
| link attachments | Native URL attachment, see below | HTTP(S) and safe Obsidian open links; no binary upload/download |
| binary attachment, custom fields, unknown YAML | Preserved on original side | No arbitrary Vault file access, no arbitrary custom-field conversion |
| other native fields (e.g. location, sections, assignee, energy) | Native OpenTodo-only | Not mapped to TaskNotes |

OpenTodo uses only one native project and one parent per task; TaskNotes can
reference multiple other notes. References are resolved by exact task-folder
path (including the Vault-relative prefix when derivable from the settings URL),
or a unique filename. Cycles, inconsistent parent projects and cross-sharing
blockers stop the cycle before push. Unsupported fields are not flattened into
simpler dependency or reminder objects. The existing upstream conflict policy
for mapped fields is app-wins with the file values in a conflict report; label
changes form one field, so simultaneous independent label changes can conflict.
The native calendar has its own time window and filters; CalDAV is unchanged.

### Wikilinks and attachments

Set `OBSIDIAN_VAULT_NAME` to the exact local Vault name on each device. In
OpenTodo Settings → Integrations → Links to other apps, allow `obsidian:open`
(see [app links](../../docs/app-links.md)). Normal Markdown rendering only
permits HTTP(S)/mailto, so the bridge additionally creates native link
attachments for converted body Wikilinks on non-E2EE accounts. A link such as
`[[Spiele/Harmonies#Spielregeln|Harmonies]]` is represented by a percent-encoded
Obsidian URI and restored to a Wikilink on note-body export. An explicit alias
identical to its target may be normalized. This is a conservative simple-link
converter: code, embeds and unusual Markdown syntax are not converted.
Obsidian must be installed locally; the bridge does not validate target notes
outside the task folder. Native app-link opening is subject to client version
and user settings; tested server-side, not on physical Android hardware.

The reserved `opentodo-links` YAML list exposes supported native URL
attachments not already represented in the description, and can introduce
new link attachments. The bridge only removes derived attachments it owns
when their source link goes away; it does not delete independently created
native attachments merely because the YAML entry was removed. Remove those in
OpenTodo. A deleted native link is not recreated automatically from an unchanged
source link. No remote binary is downloaded/uploaded. Existing unknown YAML and
non-URL values are preserved. Link attachments on E2EE accounts are not handled.

The bridge directly uses WebDAV PROPFIND/GET/PUT/DELETE, without rclone or a mount.
It stages task Markdown and settings privately in /tmp each run, does not copy
the rest of the Vault, and persists the upstream state, account binding and
a pending publication journal in the bridge-data volume. Existing settings are
read each run. Weak or missing ETags are allowed for settings, directory
listings, and reading task files; settings are never written. Reads are
rechecked against the snapshot before server ops. Existing file changes
and deletions require a verified strong ETag and matching contents, and
are sent with If-Match; new files use If-None-Match: *. HTTP failures
abort the cycle. Server-side synchronization is the existing op-log protocol,
not a new API. Normal field conflicts follow upstream app-wins with the file
value kept in a local conflicts report. WebDAV ETag conflicts stop publication
without overwriting the remote file. There is no distributed transaction across
the two servers: server operations may have succeeded before a DAV conflict.

## Nextcloud / Cloudflare ETags

Version 0.1.1 requests uncompressed responses (Accept-Encoding: identity)
and asks proxies not to transform or cache stale content. Cloudflare may
still weaken or remove HTTP ETags. The settings file accepts weak/missing
ETags. For tasks, if the HTTP GET validator is weak or absent but the
WebDAV getetag is strong, the bridge confirms the same strong WebDAV
validator both before and after the content read. It never removes W/
from a weak tag or makes an unconditional overwrite. Without a verified
strong validator existing file updates and deletes will fail closed.
Use a trusted direct Nextcloud HTTPS endpoint or configure Cloudflare to
bypass caching for the WebDAV route, respect strong ETags and avoid
response transformations if needed. If a proxy sends compressed GET
content despite the identity request, the bridge rejects that response.

Diagnostics include HTTP method, escaped path and status without response
bodies, cookies or credentials. If a mutation is refused, leave the
pending journal in place; follow Recovery below.

## Upgrade from 0.1.0 / 0.1.1

Stop the bridge, fetch the updated tasknotes-webdav branch and rebuild
only the bridge container. Keep .env and both volumes, including any
pending journal. First run a dry-run, then start the bridge again only
after inspecting the result. No changes to the OpenTodo image or port
mapping are required. Add `OBSIDIAN_VAULT_NAME=Test-Vault` (or your own name)
to .env if you want Wikilinks. Do not copy .env.example over your existing .env.

0.1.1 state is migrated in place: the original device, task IDs, file hashes and
binding are retained. The first cycle replays the server log to acquire previously
untracked reminder/link attachment rows, then reconciles existing notes against
the saved task base. It can legitimately create projects, namespaced labels,
reminders and URL attachments, but should not recreate existing tasks. A dry-run
does not persist the migration. Keep a backup of bridge-data, OpenTodo and Nextcloud
before the first real cycle. Review existing labels using reserved prefixes
(`status/`, `context/`, `project/`, `tag/`) before upgrade. These are now
bridge semantics; ordinary TaskNotes tags with these prefixes are escaped.

The bridge sends native project/label rows before task rows, then graph edges
and children; entity creation batches are kept together. If the server refuses
an op, the bridge stops without publishing the Markdown or advancing persistent
state; earlier accepted server ops can remain, since the two systems are not one
transaction. Follow recovery rather than deleting state.

## Recovery

Do not delete bridge-data or pending.json to resolve a conflict. Stop the bridge,
back up its volume and both servers; inspect pending.json (includes task content)
and compare its before/after with the current remote file. For transient failures
the same journal replays automatically. A changed ETag/content fails closed;
resolve manually in a backup/test environment before resuming. If needed, restore
the exact original file from backup and retry (a changed ETag may still require
manual journal reconciliation). This release doesn't ship an automatic conflict
resolver. Never edit the journal while the container is running.
The upstream device ID is persisted before pushing, making retry IDs stable.
Deleted Markdown preimages are retained in the private deleted/ directory; review retention manually.
Protect backups of the volume as sensitive plaintext. With E2EE, the upstream
CLI must be unlocked; this bridge still stores plaintext in Nextcloud and its
private state. E2EE deployment is not tested.

## Development

From repository root: `go test ./internal/vault ./internal/cli`.
Run the upstream `make check` before proposing upstream merge.
Build: `docker build -f deploy/tasknotes-bridge/Dockerfile -t opentodo-tasknotes-bridge:0.1.2 .`.
Test against a disposable actual Nextcloud and official OpenTodo image before
production. No production data was used during development.
