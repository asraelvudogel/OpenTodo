## ADDED Requirements
### Requirement: TaskNotes-only properties
The WebDAV bridge SHALL retain unsupported TaskNotes data and map supported property changes through native operations or reserved labels.
#### Scenario: Upgrade of a synchronized account
- **WHEN** an existing bridge resumes with its saved device and cursor
- **THEN** it SHALL reconcile newly supported properties without recreating linked tasks.
#### Scenario: Unsupported relationship
- **WHEN** a relationship is ambiguous or cannot match native semantics
- **THEN** the bridge SHALL preserve the source value and report the limitation.
