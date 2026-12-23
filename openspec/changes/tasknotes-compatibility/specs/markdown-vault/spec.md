## ADDED Requirements
### Requirement: Bridge compatibility gate
Before a scheduled or one-shot synchronization, the bridge SHALL check its actual CLI identity and authenticated server version. In auto mode, a changed identity SHALL pass the CLI schema and read-only task API contract checks before synchronization proceeds. An incompatible identity SHALL block synchronization, preserve existing state and journals, and report unhealthy. Explicit pins SHALL remain binding in every mode.
#### Scenario: Compatible upgrade
- **WHEN** a new official server version passes the compatibility checks
- **THEN** the bridge records the successful tuple and resumes automatically without changing existing sync state.
#### Scenario: Incompatible upgrade
- **WHEN** the server or CLI fails a compatibility check in auto or strict mode
- **THEN** no normal sync or journal publication is invoked and health reports the incompatibility.
#### Scenario: Recovery
- **WHEN** a later version passes the gate
- **THEN** the next cycle resumes existing work without resetting the sync state.
