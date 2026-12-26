## ADDED Requirements
### Requirement: Selectable TaskNotes bridge storage
The bridge SHALL sync through either HTTPS WebDAV or an explicitly configured Linux vault bind mount using the same state and journal rules.
#### Scenario: Local folder selected
- WHEN a local vault and existing task and settings paths are configured
- THEN the bridge inventories and conditionally publishes only task files, with no WebDAV network request.
#### Scenario: Wrong or inaccessible mount
- WHEN local storage is unavailable or its identity differs from persisted state
- THEN synchronization SHALL fail without treating the absent collection as deleted tasks.
### Requirement: Portable environment configuration
The bridge SHALL accept BRIDGE_ names and retain the prior names as aliases.
#### Scenario: Both names supplied
- WHEN a non-empty canonical variable and legacy alias are both configured
- THEN the canonical value wins and sensitive values are not logged.
