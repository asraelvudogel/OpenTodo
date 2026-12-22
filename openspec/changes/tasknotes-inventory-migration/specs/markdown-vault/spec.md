## ADDED Requirements
### Requirement: Bounded WebDAV inventory revalidation
The bridge SHALL recover a stale listing only when individual strong validators agree and SHALL keep conditional mutation safeguards unchanged.
#### Scenario: Stale Depth:1 listing
- **WHEN** a listed strong validator disagrees with the file read
- **THEN** the bridge retries only that file with bounded probes and fails closed if they disagree.
### Requirement: Explicit orphan migration
The bridge SHALL leave unknown IDs untouched by default. Explicit migration SHALL require fresh state and a destination free of unrelated task records, reject duplicate IDs and preserve archived notes.
#### Scenario: Dry-run migration
- **WHEN** migration is explicitly enabled on fresh state
- **THEN** the plan reports identity replacements without remote writes.
