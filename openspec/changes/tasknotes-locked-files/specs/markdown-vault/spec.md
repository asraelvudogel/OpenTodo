## ADDED Requirements
### Requirement: Deferred locked resource publication
The bridge SHALL persist completed mutations and retry deadlines tied to the exact journal. It SHALL defer only HTTP 423 errors during publication and continue disjoint paths in that journal while maintaining conditional mutation safeguards.
#### Scenario: Locked individual file
- **WHEN** a conditional mutation returns HTTP 423
- **THEN** the bridge records a bounded retry delay, publishes other disjoint mutations and retains the journal and prior committed state until all succeed.
#### Scenario: Recovery
- **WHEN** the bridge restarts with a pending journal
- **THEN** completed mutations are not replayed; pending mutations are revalidated when due and conflicts stop publication.
#### Scenario: Locked inventory
- **WHEN** a settings or inventory read is locked
- **THEN** the bridge fails without planning from an incomplete snapshot.
