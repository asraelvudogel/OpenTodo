## ADDED Requirements
### Requirement: Directional sync history
The bridge SHALL distinguish created, updated, archived, restored and permanently deleted tasks per direction, and shall distinguish dry-run plans from successful cycles.
#### Scenario: An incoming task is created
- WHEN OpenTodo creates a linked Markdown task
- THEN the cycle shows one creation in OpenTodo → TaskNotes, independently of outgoing task counts.

### Requirement: Permanent deletion
The bridge SHALL mirror permanent deletion of tracked archived tasks and explicit server purge tombstones, only after complete validated inventories and identity checks, and support optional configurable count and percentage limits.
#### Scenario: Trash emptied while bridge is offline
- WHEN a successfully linked archived note is absent in both complete, stable inventories and the server task is still trashed
- THEN the bridge purges that individual task and does not recreate it on subsequent cycles.
#### Scenario: Incomplete scan or concurrent restore
- WHEN the storage scan fails or OpenTodo restores the task concurrently
- THEN the bridge refuses the purge and preserves its prior state.
#### Scenario: OpenTodo purges a linked task
- WHEN an authenticated sync tombstone identifies the task
- THEN the bridge conditionally deletes the corresponding unchanged linked file, preserving conflicting edits for review.
