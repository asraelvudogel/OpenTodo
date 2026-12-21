# OpenTodo TaskNotes Bridge — v0.1.1 (experimental)

AGPL-3.0; based on OpenTodo upstream. The server and mobile app remain unchanged.
This is a pre-release: use a disposable Vault and test account first.

## Setup

1. From the fork: `cd deploy/tasknotes-bridge; cp .env.example .env; chmod 600 .env`.
   Set the public HTTPS address and random setup token. If Zoraxy runs elsewhere,
   set OPENTODO_BIND to the Docker host's LAN IP and firewall the port so only
   Zoraxy can connect. Forward the URL to port 8080 with HTTPS and WebSocket support.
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

The engine reads and writes titles, status (completed/open), priority, schedule,
deadline, existing project links, labels, contexts, estimate, description,
supported recurrence rules and time entries using upstream code. Unmapped YAML
and existing paths are retained. New files use a sanitized title and an ID-derived suffix only for collisions. Project links match existing OpenTodo
project names/layout; this bridge does not create project files or synchronize
arbitrary Obsidian project notes. Notes explicitly archived in TaskNotes and unsupported recurrence
records follow upstream limitations; completed occurrence records live in the
parent note's completed instances. Arbitrary custom properties, hierarchy,
dependencies, unsupported recurrences and time zones are not fully mapped.
The native calendar has its own time window and filters.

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

## Upgrade from 0.1.0

Stop the bridge, fetch the updated tasknotes-webdav branch and rebuild
only the bridge container. Keep .env and both volumes, including any
pending journal. First run a dry-run, then start the bridge again only
after inspecting the result. No changes to the OpenTodo image or port
mapping are required.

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
Build: `docker build -f deploy/tasknotes-bridge/Dockerfile -t opentodo-tasknotes-bridge:0.1.1 .`.
Test against a disposable actual Nextcloud and official OpenTodo image before
production. No production data was used during development.
