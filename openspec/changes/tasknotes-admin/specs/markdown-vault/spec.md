## ADDED Requirements
### Requirement: Optional bridge administration
The bridge SHALL expose a password-protected web interface only when enabled; no task commands run from the HTTP server.
#### Scenario: Authenticated settings
- WHEN an authenticated user saves a valid non-ENV-controlled setting via the same-origin administration API
- THEN the setting is saved atomically and read by the next cycle.
#### Scenario: Unauthorized mutation
- WHEN an unauthenticated or cross-origin client requests administration data or writes
- THEN the server refuses without changing state.
#### Scenario: Manual dry run
- WHEN a dry run is requested while paused
- THEN the scheduler acquires its normal lock and runs one dry cycle without publishing task operations.
### Requirement: Bounded diagnostic history
The bridge SHALL preserve sanitized cycle reports in the data directory using a bounded retention period.
#### Scenario: History access
- WHEN an authenticated administrator opens the history
- THEN completed attempts are displayed with status, time and opted-in details; raw sync state and credentials are not exposed.
