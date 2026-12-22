## ADDED Requirements
### Requirement: Configurable bridge container identity
The bridge container SHALL accept positive numeric PUID and PGID and run its synchronization and health checks as that identity. Initialization SHALL preserve existing bridge data and adjust ownership only inside its dedicated mounted data volume, failing closed when the permissions cannot be fixed.
#### Scenario: An existing state volume has an older owner
- **WHEN** the bridge is started with a different supported numeric identity
- **THEN** the state remains intact and its owner is adjusted before the non-root sync process starts.
#### Scenario: A healthcheck runs
- **WHEN** the health probe runs
- **THEN** it drops privileges without changing ownership or writing to the volume.
