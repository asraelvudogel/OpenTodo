# OpenTodo TaskNotes Bridge

[Deutsch](README.de.md) · **Public beta 0.3.1** · AGPL-3.0

A separate Docker container for bidirectional synchronization of individual [TaskNotes](https://tasknotes.dev/) Markdown tasks in an Obsidian vault with [OpenTodo](https://github.com/OpenTodoApp/OpenTodo). The OpenTodo server and apps do not need modifications.

- Use a local disk/bind mount **or** HTTPS WebDAV.
- Synchronize tasks, changes, status, scheduling, labels, projects and supported relations.
- Reversible archives, conditional file access, deletion guards, dry-run, compatibility checks and persistent recovery.
- Optional administration web interface, sync history, Gotify and ntfy notifications.

**Experimental:** start with a backed-up test vault and disposable OpenTodo account. Do not run multiple bridges against one account/folder. For tested builds see [Releases](https://github.com/asraelvudogel/OpenTodo/releases).

## Quick start

Requirements: Docker with Compose v2, an OpenTodo account, a vault with TaskNotes installed, and an existing folder for TaskNotes files.

1. Download these files into one directory: [docker-compose.yml](docker-compose.yml), [.env.example](.env.example). For a local vault also download [docker-compose.local.yml](docker-compose.local.yml).

   ```sh
   cp .env.example .env
   chmod 600 .env
   ```

2. If you already have OpenTodo, set `OPENTODO_URL` to an address reachable **from the bridge container**. Create a full API token in OpenTodo Settings and set `OPENTODO_TOKEN`. If installing OpenTodo alongside the bridge instead, configure `OPENTODO_BASE_URL` (public address), a random 16+ character `OPENTODO_SETUP_TOKEN` and start it:

   ```sh
   docker compose up -d opentodo
   ```

   Create your account and full API token; the default internal URL is `http://opentodo:8080`. Use a trusted HTTPS reverse proxy for external access.

3. Choose **one** storage backend (see below). Keep `BRIDGE_REPLICAS=0` and `BRIDGE_TASKNOTES_DRY_RUN=true`. Back up both systems and the bridge state. The bridge does not merge unrelated existing tasks by title.

4. Preview using the appropriate Compose command. For WebDAV:

   ```sh
   docker compose run --rm --no-deps tasknotes-bridge --dry-run
   ```

   For a local vault:

   ```sh
   docker compose -f docker-compose.yml -f docker-compose.local.yml run --rm --no-deps tasknotes-bridge --dry-run
   ```

   A preview may print sensitive task content. It does not publish task writes.

5. Review the plan. Then set `BRIDGE_REPLICAS=1` and `BRIDGE_TASKNOTES_DRY_RUN=false` in `.env`. Start the bridge (use the same `-f` arguments for local storage):

   ```sh
   docker compose up -d --no-deps tasknotes-bridge
   docker compose logs -f tasknotes-bridge
   ```

   Confirmed permanent deletions of linked archived tasks synchronize by default. Unverified active-note disappearances retain the separate legacy guard. Set `BRIDGE_DELETE_PROTECTION=true` to enable the optional permanent-deletion caps.

### Option A — Local vault (SSD, HDD or host folder)

Use the local Compose override and set these values in `.env`:

```dotenv
BRIDGE_STORAGE=local
BRIDGE_VAULT_HOST_PATH=/srv/obsidian/MyVault
BRIDGE_TASKS_PATH=TaskNotes/Tasks
BRIDGE_SETTINGS_PATH=.obsidian/plugins/tasknotes/data.json
BRIDGE_ARCHIVE_PATH=
BRIDGE_PUID=1000
BRIDGE_PGID=1000
```

The override mounts the existing vault at `/vault`. These task/settings/archive paths are relative to that root, not host paths. Set them to your actual TaskNotes configuration; all folders and the settings file must already exist. Archive discovery uses the plugin's `moveArchivedTasks` and `archiveFolder` settings; an explicit archive path overrides them. No WebDAV credentials are required.

The non-root UID/GID need access to the vault and write access to task/archive folders for real sync. Only the dedicated bridge state directory is automatically chowned; the vault is never recursively chowned. Use a Linux filesystem supporting atomic rename/no-overwrite (e.g. ext4 or Btrfs). Avoid symlinks in synced folders. Local writes use content checks and atomic replacements; concurrent edits by other apps are detected where possible, but POSIX has no atomic compare-and-swap against unrelated writers. Do not run the bridge on a disconnected or transiently mounted disk.

### Option B — WebDAV

```dotenv
BRIDGE_STORAGE=webdav
BRIDGE_WEBDAV_TASKS_URL=https://dav.example.org/Vault/TaskNotes/Tasks/
BRIDGE_WEBDAV_SETTINGS_URL=https://dav.example.org/Vault/.obsidian/plugins/tasknotes/data.json
BRIDGE_WEBDAV_ARCHIVE_URL=
BRIDGE_WEBDAV_USERNAME=your-user
BRIDGE_WEBDAV_PASSWORD=your-password
```

Use a trusted HTTPS endpoint, encode URI path segments and point to existing folders. The settings URL is optional only when intentionally using TaskNotes defaults. The archive URL is optional and must be within the same vault/origin. Use a server supporting conditional writes and MOVE for archives; the bridge does not mount or mirror the rest of the vault.

## Configuration

All public bridge settings use `BRIDGE_`, all OpenTodo settings use `OPENTODO_`. See the **[complete environment reference](CONFIGURATION.md)** for defaults, allowed values and migration of legacy names.

Use a separate writable mount or named volume for `/data` (not the vault); the supplied stack keeps state, journal, history and compatibility information there. Never delete or share this directory between bridge instances. Optional bind mount for state instead of its named volume:

```yaml
volumes:
  - /srv/tasknotes-bridge/state:/data
```

### Upgrade from 0.2.2 or earlier

Stop the bridge, back up `/data`, vault and OpenTodo, then update the image to 0.3.0. Preserve your existing mounts/volume names, account, task folder and backend. Old environment names still work; replace them with the canonical names in the reference. Non-empty canonical values win; remove both names or leave them blank to use web UI settings. Do not copy the example over your live `.env`. Permanent deletion changes are intentional: keep a backup and test dry-run. Existing title/field privacy settings are preserved; to show details set `BRIDGE_HISTORY_INCLUDE_TASK_TITLES=true` and `BRIDGE_HISTORY_INCLUDE_FIELD_CHANGES=true` or enable them in the web interface. Older history cannot recover missing titles. Switching backend is **not** an in-place migration: state binds to the account and storage identity. Use a separate state directory and review a dry-run against already-linked tasks; never discard an outstanding journal.

## Synchronization and limitations

| Area | Behavior |
|---|---|
| Title, description, completion, priority | Bidirectional; existing filenames and custom YAML retained. Extra priority levels map to OpenTodo's 1–4. |
| Scheduled / due | Scheduled maps to calendar/do-on; due maps to deadline. Date/minute precision; unsupported time formats are preserved. |
| Status, tags, contexts | Native completion and labels; reserved prefixes `status/`, `context/`, `project/`, `tag/`. |
| Projects, subtasks, dependencies | One native project and one unambiguous parent; secondary projects as labels; simple finish-to-start blockers. |
| Reminders, time tracking, recurrence | Supported native forms only; unsupported shapes and complex/repeating rules retained on their original side. |
| Archive | With configured archive, moving a linked note corresponds to native trash/restore. Without archive configuration, archive-tagged tasks pause sync. Explicit OpenTodo purge tombstones delete unchanged linked notes. Deleting a previously linked archived Markdown file purges the corresponding trashed task; simultaneous edits/restores are blocked. |
| Wikilinks | Set `BRIDGE_OBSIDIAN_VAULT_NAME` to the exact device vault name and allow `obsidian:open` in OpenTodo's app-link settings. Simple links and native URL attachments map; no binary transfers or arbitrary vault-note writes. |
| Calendar | Native OpenTodo/CalDAV integration remains unchanged. Removing a calendar event undates the task, not deletes it. |

Unsupported custom fields, unknown YAML, binary attachments and complex references are not flattened into lossy mappings. No binary upload/download; native-only fields stay in OpenTodo. The bridge handles plaintext Markdown (not a secure encrypted-vault sync). Test your plugin settings, permissions and installed server version before using production data.

## Operations

- **Health:** `docker compose ps` and logs. A compatibility failure holds sync until the authenticated API/CLI contract is approved. A configured server version pin is never bypassed.
- **Safety:** File conflicts preserve the journal instead of overwriting unexpected content. Mapped-field conflicts use OpenTodo's conflict policy with retained reports. Invalid tracked notes are quarantined; unaffected tasks continue. WebDAV 423 locks retry with backoff; pending mutations must finish before the next cycle. No distributed transaction across the two systems.
- **Web UI:** enable `BRIDGE_WEB_ENABLED=true`, set a unique password of at least 16 characters, and uncomment the optional port mapping in Compose. Default host address: `http://127.0.0.1:8083`. Use HTTPS for remote access. The UI shows health, directional counts, title/field changes, direction/action/title filters, pause, manual dry-run/sync and connection checks. Non-empty ENV values lock corresponding fields.
- **Notifications:** configure Gotify or ntfy URL/token (and ntfy topic); both are disabled by default. Independent log levels, title/field opt-in and repeat alerts. Permanently deleted titles are included at INFO and more verbose levels. Use protected topics and HTTPS. Failed pushes do not affect sync.
- **Recovery:** preserve `/data/bridge/pending.json` and associated progress/state; fix the conflict, access or storage problem before retrying. Do not reset the state to silence a warning.

## Release notes

- **0.3.1:** Dedicated project documentation and explicit separation from upstream OpenTodo.

- **0.3.0:** directional sync reports, permanent deletion in both directions, optional deletion protection, German configuration reference and floating release tags.
- **0.2.2:** local vault backend, canonical environment names with backwards compatibility, generic Compose examples, shorter documentation.
- **0.2.0–0.2.1:** optional web administration, history, Gotify/ntfy and adjustable observability.
- **0.1.x:** TaskNotes property mapping, reversible archives, privilege drop, ETag/lock recovery, compatibility checks and quarantine.

Full history and published images: [GitHub Releases](https://github.com/asraelvudogel/OpenTodo/releases). Releases are tested by CI; the workflow publishes versioned amd64/arm64 images and the `0.3` / `latest` aliases for current regular releases only after checks succeed.
