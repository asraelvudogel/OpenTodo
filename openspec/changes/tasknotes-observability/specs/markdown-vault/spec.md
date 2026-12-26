## ADDED Requirements
### Requirement: Reversible archive policy
The WebDAV bridge SHALL limit reversible archives independently from disappearance or destructive removal and SHALL warn on configured archive thresholds.
#### Scenario: Explicit archive versus missing note
- WHEN a tracked task is moved to the configured archive or a soft-deleted OpenTodo task has a linked note to archive
- THEN the archive threshold applies; an unexplained missing file remains subject to the strict deletion limit.
### Requirement: Safe cycle notifications
The bridge SHALL expose independent ERROR, WARNING, INFO, DEBUG and TRACE thresholds for logs and Gotify and SHALL exclude descriptions and credentials.
#### Scenario: No-change cycle
- WHEN a completed cycle has no changes
- THEN DEBUG/TRACE can notify if explicitly enabled; WARNING does not.
