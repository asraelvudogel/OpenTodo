## ADDED Requirements
### Requirement: TaskNotes archive lifecycle
The dedicated WebDAV bridge SHALL retain linked notes and stable identities across archive and restore, never overwrite a MOVE destination, and preserve archive files after permanent purge.
#### Scenario: Destination already exists
- **WHEN** an archive or restore destination is occupied
- **THEN** the bridge refuses the move and retains the journal or original state.
### Requirement: Bridge health
The container SHALL expose read-only health based on recent authenticated synchronization, persistent status, and blocked or conflicting operations.
#### Scenario: Deletion guard trips
- **WHEN** the deletion guard blocks a cycle
- **THEN** the status reports the guard without restarting or modifying data.
