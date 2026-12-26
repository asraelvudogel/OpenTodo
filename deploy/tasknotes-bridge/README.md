# OpenTodo TaskNotes Bridge — v0.2.1 (experimental)

AGPL-3.0; based on OpenTodo upstream. The server and mobile app remain unchanged.
This is a pre-release: use a disposable Vault and test account first.

## Quick navigation

- [Installation in Dockhand](#docker--dockhand-no-ssh-no-local-build)
- [SSD bind mount](#prepared-ssd-bind-mount)
- [Automatic compatibility checks and upgrade](#upgrading-to-017)
- [Locked files](#upgrading-to-016)
- [Migration](#upgrading-to-015)
- [All supported properties and limitations](#property-mapping-012)
- [Wikilinks and attachments](#wikilinks-and-attachments)
- [Health and troubleshooting](#health--operations)
- [Native calendar semantics](#semantics)

## Local build (developer setup)

1. From the fork: `cd deploy/tasknotes-bridge; cp .env.example .env; chmod 600 .env`.
   Set the public HTTPS address and random setup token. If Zoraxy runs elsewhere,
   set OPENTODO_BIND to the Docker host's LAN IP and firewall the port so only
   Zoraxy can connect. Forward the URL to OPENTODO_PORT (default 8082) with HTTPS and WebSocket support.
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
| archive tag | 0.1.3: native trash/restore when archive mode configured | Otherwise prior behavior (archive tag pauses sync); see lifecycle below |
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

Do not delete bridge-data, pending.json or pending-progress.json to resolve a conflict. Stop the bridge,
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


## Archive and restore (0.1.3)

TaskNotes [Task storage](https://tasknotes.dev/obsidian/settings/general/) uses
`moveArchivedTasks` and the vault-relative `archiveFolder` in its data.json.
When enabled, the bridge resolves this static path relative to the configured
settings URL. An existing folder is required. `WEBDAV_ARCHIVE_URL` optionally
overrides both settings (the complete HTTPS URL, same Nextcloud account and
vault; spaces encoded as %20). If disabled and no override is present, the
0.1.2 non-archive behavior remains. For a state already bound to an archive,
changing/removing that URL is deliberately refused; back up and review before
any migration. Archive may be a child of Tasks, but cannot be Tasks or an
ancestor. Templates and dynamic destinations are not supported.

| Action | Result |
| --- | --- |
| TaskNotes archives a linked note (tag or file move) | Native OpenTodo trash, keeping ID and unknown YAML |
| OpenTodo deletes a linked task | DAV MOVE to archive, add configured archive tag |
| TaskNotes restores a linked note into active folder | Native restore using deleted_at=null |
| OpenTodo restores from Trash | MOVE to original path and remove archive tag |
| OpenTodo permanently purges a trashed task | Archive file retained, no automatic recreation |
| Existing unlinked archive files | Not imported, edited or deleted |
| Permanently delete a file outside the archive | Existing v0.1.2 delete semantics; a vanished file cannot be recovered by the bridge |

First migration from 0.1.2 keeps the existing device, cursor, mappings and
journal. A v0.1.2 pending journal is recovered with the old semantics first.
Back up both persistent volumes and archived notes; do not remove the state.
Previously purged/unlinked notes cannot be automatically paired by title.
A linked file moved before upgrade can still be located by its opentodo-id.
If an archived file is missing, the bridge stops rather than inventing one.
An archive filename collision or occupied original path stops processing;
rename the conflicting file deliberately and retry. Never delete pending.json
to resolve an error. Parent directories must already exist for MOVE; there is
no automatically created remote directory. Archive names use the existing
basename. The tag is the configured archiveTag mapping within tags, not an
extra custom status. Archive-side property edits are held while trashed;
normal reconciliation resumes on restoration using the pre-archive task row
for three-way comparisons. Archive-only changes to secondary entities (e.g.
reminders/time entries) use the existing field-specific reconciliation rules. Obsidian's automatic rewrite of
links when files move is not performed by WebDAV; vault-wide links may need
manual review. No permanent purge endpoint is ever called by the bridge.

The source validator is checked using a strong ETag and original bytes; MOVE
sends If-Match, Destination and Overwrite: F. If a response was lost, replay
checks both endpoints and matches the exact expected bytes before completing
the tag change by conditional PUT. This is not a distributed transaction:
native OpenTodo changes can precede WebDAV publication. Pending mutations are
journaled and retried; a conflicting destination must be resolved by a human.
The delete cap applies to archival, as well as ordinary deletions; restoration
does not consume the cap. Retain the local deletion backup and conflict files.

## Docker / Dockhand (no SSH, no local build)

Use **dockhand-compose.yml**, not the developer docker-compose.yml. Copy its
raw contents from the fork into Dockhand's Compose editor. Set variables in
the stack's environment UI using .env.example as reference; do not commit
secrets. The image pin is `ghcr.io/asraelvudogel/opentodo-tasknotes-bridge:0.2.1`
(only available after the GitHub Actions publisher succeeds; private packages
require registry credentials configured in Dockhand). OpenTodo defaults to
the official image `ghcr.io/opentodoapp/opentodo:1.25.2`, internal port 8080,
external port 8082. Use the Docker host's LAN IP as OPENTODO_BIND if Zoraxy
runs on a different host, with a firewall; otherwise keep loopback.

1. For a new installation set BRIDGE_REPLICAS=0 and deploy the stack. Set
   OPENTODO_BASE_URL, OPENTODO_SETUP_TOKEN, bind and port as needed.
2. Open the public HTTPS address, create the owner and a full API token.
3. Enter OPENTODO_TOKEN and the Nextcloud app-password and URLs. Enable the
   TaskNotes archive setting and create the archive directory in Obsidian.
4. Set BRIDGE_REPLICAS=1, TASKNOTES_DRY_RUN=true, TASKNOTES_MAX_DELETES=0;
   redeploy. Inspect logs/health. For detailed plan use Dockhand's container
   console (the executable `ot --json vault webdav --dry-run` with the bridge
   stopped or via a separate one-shot container using the same volume; never
   run a second sync concurrently). The background JSON plan is private.
5. After reviewing a disposable test, set TASKNOTES_DRY_RUN=false and the
   reviewed deletion cap (e.g. 1), then redeploy. Do not configure auto-heal.
   OpenTodo can be updated independently using the compatibility gate below;
   keep versioned bridge images and regular server/database backups.
6. Existing installations: in Dockhand inspect the actual names of the
   mounted data volumes first. Set OPENTODO_DATA_VOLUME and BRIDGE_DATA_VOLUME
   to these exact names. Defaults assume the original tasknotes-bridge compose
   project, not every Dockhand stack name. Stop the old stack (do **not** remove
   volumes), make backups, then use the new compose with those same names.
   For a different account/vault, create a separate bridge volume, never reuse
   the binding. Keep a single bridge instance.
7. Update: stop bridge, back up both volumes, change the Bridge image tag in
   Dockhand only after the release and matrix show a compatible server.
   Pull/redeploy with DRY_RUN=true first. OpenTodo upgrades may migrate its DB;
   rollback requires the matching backup, not merely an older image tag.
   Do not roll back archive-aware bridge state into 0.1.2 without restoring
   a matching pre-upgrade state and file backup.

## Container user and volume permissions (0.1.4)

Set the numeric Linux user and group in Dockhand's stack environment:

```dotenv
PUID=1000
PGID=1000
BRIDGE_IMAGE=ghcr.io/asraelvudogel/opentodo-tasknotes-bridge:0.2.1
```

The defaults are 1000:1000. Use the actual numeric UID/GID of your intended
host user if a bind mount is used. Neither zero nor negative IDs are allowed.
The bootstrap starts briefly as root to initialize the dedicated bridge
volume, changes only mismatching owners (including files created by older
versions), then uses su-exec to drop privileges and supplementary groups.
Sync and health checks always run as the configured non-root identity. The
read-only root filesystem and no-new-privileges remain enabled; the Compose
files grant only CHOWN, DAC_OVERRIDE, SETUID and SETGID for bootstrap.
The Docker healthcheck never repairs ownership or modifies the volume.

**Upgrade from 0.1.3:** stop the old bridge, back up both volumes, replace the
Compose file with the 0.1.4 version (including its cap_add section), preserve
the exact volume names, set PUID/PGID and the new BRIDGE_IMAGE tag, and
redeploy. Remove any temporary bridge-permissions service. The bridge
migrates only ownership of /data (the dedicated bridge-data volume); it
does not modify the OpenTodo volume or sync-state contents. Run with
TASKNOTES_DRY_RUN=true first. Do not mount the server's data or arbitrary
host directories at the bridge's /data. Only one bridge may use this volume.

For already provisioned volumes a numeric Docker `user: "1000:1000"` matching
PUID/PGID is supported; such a rootless start cannot repair permissions.
NFS root squash, read-only bind mounts and filesystems that forbid chown
require administrator-side ownership repair. The bootstrap fails instead
of running synchronization as root or opening permissions to everyone.

### Prepared SSD bind mount

For a dedicated directory on a Linux host, use a bind mount instead of the
named bridge volume. Stop the bridge and back up the existing state first.
Create the directory and make it and its existing **bridge-only** contents
writable by the matching numeric user/group (example 1000:1000). Do this on
the host, not from a root-squashed container. Never change ownership of the
server volume or the SSD as a whole. Example for a new empty directory:

```sh
sudo install -d -m 0750 -o 1000 -g 1000 /mnt/docker/opentodo-tasknote-bridge
```

In Dockhand, edit only the bridge service in the supplied Compose stack:
replace its volume mapping, add the numeric user, and remove its cap_add
section entirely. Keep the existing environment, healthcheck, read_only,
tmpfs and security_opt settings. Relevant excerpt (not a complete stack):

```yaml
    user: "${PUID:-1000}:${PGID:-1000}"
    volumes:
      - /mnt/docker/opentodo-tasknote-bridge:/data
    cap_drop: [ALL]
```

An existing installation must copy its complete bridge state, including
hidden files, /data/bridge, pending journal and lock file, while stopped,
preserving contents and granting the configured UID/GID access. Do not copy
state between different accounts or vaults. Permissions of the parent alone
are insufficient: /data/bridge, health.json, existing state and sync.lock
must also be writable by that identity. Use UID 1000 in the Dockhand console
if the bridge runs as UID 1000. Do not run ot as root.
If the mount rejects chown, the explicit non-root user avoids the bootstrap
ownership migration; do not make the directory world-writable.

## Upgrading to 0.1.7

Stop only the bridge, back up its complete existing /data (including all pending
journal and progress files), Nextcloud and the OpenTodo database. After release
CI succeeds, set the bridge image to the current release (0.1.8 or later). Preserve the SSD mount, PUID/PGID,
credentials and existing dry-run/deletion settings. If no journal is pending,
preview the plan before enabling writes; a pending approved journal cannot be
resumed in dry-run.

For independent OpenTodo image updates, set these in Dockhand's **bridge
service environment** (or replace the relevant lines of its Compose file):

```yaml
OT_COMPATIBILITY_MODE: ${OT_COMPATIBILITY_MODE:-auto}
OPENTODO_EXPECTED_VERSION: ${OPENTODO_EXPECTED_VERSION:-}
OT_COMPATIBILITY_RECHECK_SECONDS: ${OT_COMPATIBILITY_RECHECK_SECONDS:-3600}
```

Remove the old 1.25.2 value from the stack's OPENTODO_EXPECTED_VERSION
variable, including any old Compose fallback. An explicit nonempty expected
version remains a hard pin in every mode. Keep the official server image as
it is for the bridge upgrade; afterwards choose your OpenTodo update policy
independently. Do not change data directories or delete pending journals.

### Compatibility policy

The bridge runs its own forked `ot` binary, not a CLI in the OpenTodo server
container. A hash of the remote server's CLI is not exposed by the API and
would not establish compatibility of the bridge's actual client.

- Before each cycle (also the container's one-shot entrypoint), hash the
  actual local CLI binary with SHA-256 and read the authenticated server
  version. The Docker healthcheck independently checks these identities.
- A new combination, expired approval (hourly by default, minimum 60 s),
  changed credentials or mode triggers the local `ot schema` check, the
  server's OpenAPI request/response contract check and an authenticated
  empty-op sync exchange through the actual bridge CLI. The probe never
  publishes WebDAV changes or sends task operations, and uses a separate
  device without acknowledgements. Server-internal request/device bookkeeping
  is possible. Its only persistent bridge output is private approval metadata
  in `/data/bridge/compatibility.json`; no sync cursor or task state changes.
- Compatible: persist the last successful tuple atomically, continue normal
  sync, including existing pending journal recovery. Incompatible: stop
  before invoking synchronization, report `reason=compatibility` /
  `compatibility=blocked` in health.json, retain state and retry each interval.
  Health separately reports a changed identity before its next sync cycle.
- A malformed real sync response also fails closed before it can be treated
  as a valid empty inventory. The current approval is invalidated and the
  next cycle rechecks. Ordinary conflict, 423 retry and deletion safeguards
  are unchanged.

| Mode | Behavior |
| --- | --- |
| auto (default) | Automatically approve a new combination after passing the checks. Block on failure. |
| strict | Require the CLI checksum baked into this image and its tested official server version (or explicit operator pin), plus the checks. |
| warn | Warn on failed CLI/API compatibility checks and allow the normal sync to try. Explicit pins, unavailable authenticated identity and defensive live reply validation are never bypassed. Not recommended for unattended updates. |

The probe tests structure and read/empty-op behavior, not every possible real
write or semantic change. CI separately exercises a disposable server with
real create/update/archive/restore operations, without production data.
CI reports failures on GitHub; its results are not a runtime remote allowlist.
The runtime does not contact GitHub. Same-version rebuilds are rechecked
periodically, not detected immediately by version alone. An upgrade in the
middle of a sync and server/database migrations are not transactional.
Maintain backups; if a regression is reported, stop the bridge and investigate.
Direct console commands invoking `ot` intentionally bypass the container
gate; use the entrypoint for normal one-shot previews.

## Upgrading to 0.1.6

Stop the bridge, back up the entire existing data directory, Nextcloud and
OpenTodo, then update only BRIDGE_IMAGE to 0.1.6 after successful release CI.
The configured 1.25.2 server stays unchanged. If a valid pending journal exists
from 0.1.5, the new bridge resumes it automatically when run in real sync mode.
Do not reset state or delete a journal. With a pending journal a dry-run is
intentionally refused; review the existing already approved plan first.
Without a pending journal, use dry-run before enabling writes as usual.

### HTTP 423 Locked

When a conditional PUT, DELETE or MOVE (including its final archive-tag PUT)
returns HTTP 423, that mutation is deferred. Other disjoint paths in the same
already approved journal can publish. Retry delays start at 30 seconds, double
up to a maximum of 600 seconds and survive a bridge restart. The worker polls
at SYNC_INTERVAL_SECONDS; an actual retry occurs at or after its deadline.
The bridge never sends UNLOCK or bypasses ETags, and only HTTP 423 is deferrable.
Other errors (including HTTP 412, HTTP 401/403 and conflicting new bytes) stop
the journal for review or retry as before. If a locked file changes before its
retry, conditional checks refuse to overwrite those changes.

The private `pending-progress.json` sidecar is bound to the exact
`pending.json` and records successful mutations, attempts and retry deadlines.
Both files must be kept together with the existing state and backed up while the
bridge is stopped. A completed mutation is not replayed after its checkpoint;
interruption before a checkpoint uses the existing idempotent conditional replay.
The committed sync state and cursor advance only when the whole approved plan
is published. No new sync plan is generated while any mutation remains pending:
related tasks may refer to a still-pending file until the batch finishes.
Locks during inventory or settings reads cannot safely be skipped; an incomplete
inventory is never interpreted as deletion. The prior approved deletion cap
still applies to the journal; changing the cap does not cancel already approved
mutations. Do not downgrade with a pending journal, since older versions do
not understand its progress sidecar.

The normal health file now includes `locked_mutations`, `pending_mutations`
and `next_retry_at` (Unix seconds, 0 when none). `file-locked` is an explicit
unhealthy state even on the first import. A lock during inventory may show zero
known pending mutations because no complete plan exists. Docker health status
does not itself restart the container; do not configure external autoheal to
restart it for this condition. Check Nextcloud's logs and wait for the lock to
expire or resolve it through Nextcloud. Do not remove pending files or clear
Redis/database locks blindly.

## Upgrading to 0.1.5

Keep the existing server image and both data locations. Stop only the bridge,
back up its complete /data plus Nextcloud and the OpenTodo database, change
BRIDGE_IMAGE to the 0.1.5 tag once the release workflow succeeds, and start with
TASKNOTES_DRY_RUN=true and TASKNOTES_IMPORT_ORPHANS=false. Verify the plan,
then turn off dry-run. No state reset or removal of existing IDs is required
for a healthy v0.1.4 installation. Keep the deletion cap at zero until reviewed.

### Optional one-time orphan ID migration

If the notes are from an old account, their opentodo-id values may not exist
in the new account. By default these notes are skipped, as in previous versions.
To import into a deliberately empty account without hand editing YAML:

1. Back up the Vault and old account/state. Stop any previous bridge.
2. Use a copy of the Vault, a new empty OpenTodo account, and a **new separate
   bridge data directory**. Do not reset a working bridge's state.
3. Set TASKNOTES_IMPORT_ORPHANS=true, TASKNOTES_DRY_RUN=true and
   TASKNOTES_MAX_DELETES=0. Inspect the detailed JSON plan from the console
   using the bridge's numeric user:
   `flock -n /data/sync.lock ot --json vault webdav --dry-run`.
   Every replacement is an orphan-migration event; no writes are performed.
   A dry run on a brand-new state may generate different IDs from the real run.
4. Only after approving the plan, set TASKNOTES_DRY_RUN=false and redeploy.
   The original note paths and unknown YAML stay in place, the old ID is
   replaced by the freshly created task's actual ID. The normal journal
   resumes incomplete WebDAV publishes. A failed/interrupted initial API phase
   uses the same deterministic device/path IDs, not title matching.
5. Check the task count and the next successful cycle, then set
   TASKNOTES_IMPORT_ORPHANS=false and redeploy.

Migration refuses initialized state, duplicate IDs and unrelated or trashed
destination tasks. It accepts known deterministic IDs from the same
interrupted initial import. Archived notes are not imported by this mode.
Do not enable it to repair normal sync or to resurrect a permanently deleted
task. Renaming notes during a failed initial import can invalidate recovery;
stop and review instead of resetting state. Existing native project/label
mappings follow the ordinary bridge rules.

### ETag conflicts

Nextcloud can return stale directory metadata, especially after bulk edits;
a proxy may also transform representations. The bridge requests identity
encoding and no-cache/no-transform. If a strong listing disagrees with a
file read, v0.1.5 retries only that file at most twice, accepting the new
validator only when Depth:0, GET and a second Depth:0 all return the same
strong ETag. If they cannot agree (including transformed weak GET during
revalidation), it stops with the observed validators in the error. A
persistent disagreement is a real unresolved conflict, not a reason to
disable ETag protection. Settings reads still permit weak or missing ETags.
Conditional PUT, MOVE and DELETE and pre-push settlement are unchanged.
Check direct Nextcloud vs Cloudflare with identity encoding, let other
clients finish saving and retry. Never bypass conditional writes.

## Health / operations

OpenTodo uses its own native `/opentodo healthcheck`. The bridge image
healthcheck reads /data/bridge/health.json, validates state and pending journal,
checks authenticated GET /api/v1/health and WebDAV PROPFIND Depth:0. It uses
last successful cycle and last real successful sync separately, never invokes
sync or writes to either remote system. The background sync writes the status
atomically. In dry-run a successful plan means connectivity, not a real sync.
A full successful sync verifies both configured task/archival inventories and
API operation exchange. The health probe is lightweight and only checks Tasks
directly, not the entire archive/settings inventory. See Docker health output
in Dockhand or read health.json from the mounted volume.

See the [compatibility policy](#compatibility-policy) for automatic checks and optional explicit version pinning. A temporary
sync failure is tolerated for up to two cycles if the last success is recent
(default HEALTH_MAX_AGE_SECONDS=900); Docker additionally retries three times.
Authentication, configuration, conflicts and deletion guard show unhealthy.
A retained conflict report also keeps health unhealthy; review and copy it to
an operator backup before acknowledging/removing it from the conflict directory.
No restart is triggered by Docker health itself; do not add an autoheal service.
The process continues to retry safely. Health has a five-minute start period.

## Upstream compatibility and GHCR

The fork includes two workflows. Test/publish runs on the bridge branch,
builds the Go CLI, runs unit and real HTTP regression tests, then tests
against the pinned official server image in an isolated Docker container.
Only after those checks can the branch publish multi-architecture images
(amd64/arm64) and a bridge-vX.Y.Z prerelease. This workflow does not deploy.
If GitHub Actions or Packages permissions are disabled, enable them for
the fork and run the test/publish workflow. For an existing release, use a
new bridge version rather than overwriting the old release. The GHCR
package may need to be made public in its package settings.

The scheduled upstream workflow detects GitHub's latest non-prerelease and
tests the **existing** bridge against that official image in a disposable
server. Successful tests require no source merge or manual PR approval.
Failures create deduplicated issues; there is no production deployment.
Manually dispatch the workflow with integrate_upstream=true only when a source
integration is desired: it merges into an isolated bridge-integration/<version>
branch, runs tests, and opens a review PR without merging it. The schedule
requires the workflow on the default branch (currently tasknotes-webdav).
GitHub Actions needs permission to create issues and pull requests for these
operations. The runtime compatibility gate does not require GitHub access.

| Bridge | OpenTodo upstream basis | Local Go/real API suite | Published image compatibility |
| --- | --- | --- | --- |
| 0.1.2 | 1.25.2 source | previously tested | developer/local build |
| 0.1.3 | 1.25.2 source | archive lifecycle + prior regression suite | official 1.25.2 image validated by release workflow |
| 0.1.4 | 1.25.2 source | unchanged sync engine; container identity and ownership regression added | official 1.25.2 image and permission tests in release workflow |
| 0.1.5 | 1.25.2 source | bounded ETag revalidation, explicit orphan migration | release workflow verifies official server and container |
| 0.1.6 | 1.26.0 upstream merged into branch | durable 423 deferral, conditional publication and recovery | official server pin remains 1.25.2; confirm release CI before deployment |
| 0.1.7 | unchanged source basis | CLI/API gate, incompatible-response guard, persistent approval/health regressions | official 1.25.2 release CI plus scheduled checks of latest official release; auto mode gates new versions at runtime |
| 0.1.8 | unchanged source basis | quarantine, read retry, optional Gotify notifications | same CI gate; local Go and shell regressions |

TaskNotes is not pinned to a single plugin release: static configuration and
the documented tags schema are supported. Live Nextcloud/Cloudflare and the
Dockhand UI are not exercised by local tests. No production data was used.

## Incident containment and Gotify (0.1.8)

A tracked note with incomplete YAML, a non-matching TaskNotes identification
tag/property or missing/unreadable ID is quarantined. Its file and server task
are left untouched; its ID, hash and previous merge base remain in the bridge
state. Other safe tasks are synchronized normally. The persisted hold prevents
accidental deletion even if the damaged file later disappears. A uniquely
recognized note with the original ID is automatically reconciled. Conflicting
IDs, ambiguous renames, incomplete inventories, deletion caps and unfinished
publication journals still stop synchronization rather than guessing.
The original file-level cause can be found in the local diagnostic log.
The CLI retries GET/PROPFIND transport failures and HTTP 502/503/504 up to
twice per request; it never blindly retries writes.

Health reports `reason=degraded` and `quarantined` in health.json. Docker
has no native degraded state, so this is unhealthy for operator visibility
even while unaffected tasks continue. The HTTP 423 journal policy is
unchanged: independent mutations in the approved journal can publish, but
a new sync waits for that journal to complete.

Optional Gotify: create an **application** in Gotify and set these variables
in the tasknotes-bridge service (not the OpenTodo service):

```yaml
GOTIFY_URL: https://gotify.example.org
GOTIFY_TOKEN: ${GOTIFY_TOKEN:-}
GOTIFY_ERROR_AFTER: "3"
GOTIFY_REMINDER_SECONDS: "3600"
```

Use the server base URL (not /message), preferably HTTPS; HTTP is supported
for trusted internal Docker networks. Set the token in Dockhand's protected
environment or mount a secret file read by GOTIFY_TOKEN_FILE (file takes
precedence). Never commit the token. Empty GOTIFY_URL disables pushes.
Critical sync errors, compatibility warnings, conflicts and quarantine are
notified immediately; generic transient errors after three consecutive
failures. Identical incident categories send at most once per reminder
interval (0 disables reminders); a successful cycle after a delivered
incident sends a recovery. Gotify delivery is bounded to 8 seconds, retries
failed delivery after at least 60 seconds, and never blocks sync or affects
its health. Alert state is persisted in /data/bridge/gotify.json across
restarts. Raw CLI errors, task titles, URLs and credentials are not sent.
Messages contain the incident category and counts, while the logs provide
the detailed causes. The Docker healthcheck itself does not send pushes;
a stopped container cannot notify about its own outage.

Upgrade: stop the bridge, back up the entire persistent data directory and
use image 0.1.8 only after CI publishes it. Keep the same UID/GID, mount,
settings and tokens. Do not remove pending.json or reset state to clear an
incident. No server update is required.

## 0.1.9 — Archive safety and observability

The strict `TASKNOTES_MAX_DELETES` cap still applies to unexplained file loss
and physical deletion. Explicit, linked archive transitions have separate
`ARCHIVE_MAX_COUNT=100`, `ARCHIVE_MAX_PERCENT=80` caps and warning
thresholds `ARCHIVE_WARN_COUNT=10`, `ARCHIVE_WARN_PERCENT=20`. Percentage
thresholds apply to a previous population of at least ten active tasks.
Caps block when exceeded, warnings notify at the threshold. Existing
ETag, quarantine, binding and journal protection remains.

Set `LOG_LEVEL` and `GOTIFY_LOG_LEVEL` independently to ERROR, WARNING, INFO,
DEBUG or TRACE. INFO reports changed cycles, WARNING reports warnings and
archive batches; DEBUG plus `GOTIFY_NOTIFY_UNCHANGED=true` also reports idle
cycles. Titles/field names require `GOTIFY_INCLUDE_TASK_TITLES` /
`GOTIFY_INCLUDE_FIELD_CHANGES` (or corresponding LOG_ options).
TRACE adds cursor, duration, pending/locked and compatibility info, never
raw HTTP headers or descriptions. Values of changed fields are intentionally
not forwarded. Incident deduplication and recovery are preserved.

## 0.2.0 — Optional administration

Set `BRIDGE_WEB_ENABLED=true` and a unique random `BRIDGE_WEB_PASSWORD` of
at least 16 characters, or mount a secret and set `BRIDGE_WEB_PASSWORD_FILE`.
Default username: admin. Container port 8081; uncomment the optional compose host mapping
127.0.0.1:8083 if needed; keep OpenTodo's 8082 mapping unchanged. Use HTTPS through
your trusted reverse proxy for remote access (HTTP Basic Auth); do not
publish this management endpoint directly to the Internet. Disabled by
default. No additional image/service or database is required.

The dashboard is backed by the real scheduler and its health data. It offers
filterable live history (last 250 cycles, maximum 4 MiB per API response),
pause/resume, queued manual sync/dry-run and read-only connection checks
(Gotify sends an explicit test message). A single request slot prevents
concurrent manual runs; all task operations still use the existing lock
and compatibility gate. Pausing never interrupts an existing sync. A global
dry-run cannot be turned into a real sync by clicking Sync now.
Manual requests are acknowledged as queued, not as completed.

Non-empty ENV values take precedence and are disabled in the form. Remove
or blank editable variables to use the persistent web settings. Connection
credentials and URLs remain ENV/secret-only. History is private per-day
JSONL in /data/bridge/history, max 16 MiB per day, default retention 30 days.
Opt-in title/field recording is independent of Gotify. Turning it off
does not retroactively redact old entries. Paused health checks still
verify connectivity/compatibility and require a prior completed cycle.
Keep the existing host mount and back it up before updating; no migration
of the merge base or pending journal is required.
Archive/conflict/quarantine management remains planned for a subsequent
release; 0.2.1 is focused on adding ntfy without changing task mutations.

With field change recording enabled, 0.2.0 includes bounded before/after
values for recognized scheduling, priority, estimate and status fields
where available. Descriptions, free text, IDs and credentials are excluded.

If a push-triggered release run is absent, dispatch “TaskNotes Bridge test
and publish” on tasknotes-webdav. The optional release_commit input accepts
the full SHA of an older ancestor commit, tests that exact source and builds
the version it declares. No release is published before tests succeed.

## 0.2.1 — ntfy notifications

Use ntfy instead of, or alongside, Gotify. Set the server base URL (not the
topic URL) and subscribe to the configured topic in the ntfy client:

```yaml
environment:
  GOTIFY_URL: ""
  NTFY_URL: https://ntfy.example.org
  NTFY_TOPIC: tasknotes-bridge-private
  NTFY_TOKEN: ${NTFY_TOKEN:-}
  NTFY_LOG_LEVEL: WARNING
  NTFY_NOTIFY_UNCHANGED: "false"
  NTFY_INCLUDE_TASK_TITLES: "false"
  NTFY_INCLUDE_FIELD_CHANGES: "false"
  NTFY_ERROR_AFTER: "3"
  NTFY_REMINDER_SECONDS: "3600"
```

- Leave `NTFY_URL` empty to disable ntfy. If both URLs are set, both services
  receive independently filtered notifications. Set only one for a single
  notification destination. Existing Gotify configurations and incident state
  remain unchanged.
- Create a protected topic and a publish-capable ntfy access token. A mounted
  `NTFY_TOKEN_FILE` takes precedence; an unauthenticated topic can omit the
  token, but is not recommended for task data. Use HTTPS in production.
- Levels `ERROR`, `WARNING`, `INFO`, `DEBUG`, `TRACE` behave like Gotify.
  Set `NTFY_LOG_LEVEL=DEBUG` and `NTFY_NOTIFY_UNCHANGED=true` to see idle cycles.
  Titles and field changes are opt-in per service. Long messages are truncated
  at ntfy's default message size with a note to consult local history.
- Incident suppression, reminders, retry and recovery persist independently in
  `/data/bridge/ntfy.json` (target fingerprint, no token). Push failures do not
  change sync health. Connection tests in the web interface send a test
  notification to each enabled service. The UI can adjust non-secret ntfy
  policy settings when their ENV values are blank; URLs, topics and tokens
  remain Docker-only.
- When upgrading an existing Compose file rather than replacing it, add the
  relevant NTFY variables to the bridge service's environment. Keep the existing
  volume/bind mount, state and other settings.
