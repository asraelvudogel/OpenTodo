## ADDED Requirements
### Requirement: TaskNotes-only WebDAV
The CLI SHALL represent live tasks as individual TaskNotes files, without project files, using configured TaskNotes identity and field mappings.
#### Scenario: New task on server
- WHEN a live task has no associated TaskNote
- THEN the bridge writes a unique Markdown file with its ID and mapped fields.
#### Scenario: Concurrent remote edit
- WHEN a remote ETag changes during publication
- THEN the bridge refuses to overwrite the file and keeps the pending journal.
#### Scenario: Dry run
- WHEN dry run is requested
- THEN neither remote files nor account tasks nor persistent sync state are changed.
